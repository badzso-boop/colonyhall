// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/delivery"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/runs"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/systext"
)

// ConsumerName is the work module's event consumer.
const ConsumerName = "work"

// maxFrame bounds the task frame (the server's message, not an agent's).
const maxFrame = 30000

// Plans is what the work module needs of the plans module.
type Plans interface {
	Get(ctx context.Context, by identity.Actor, id ids.ID) (plans.Plan, error)
	Find(ctx context.Context, by identity.Actor, ref string) (plans.Plan, error)
	Read(ctx context.Context, by identity.Actor, id ids.ID) (plans.Doc, error)
	Ready(ctx context.Context, by identity.Actor, id ids.ID) (plans.Plan, error)
	Advance(ctx context.Context, by identity.Actor, id ids.ID, from, to string) (plans.Plan, error)
}

// Conversation posts the server's messages to the plan's threads.
type Conversation interface {
	PostSystemMessage(ctx context.Context, workspaceID, channelID, threadRootID, authorID ids.ID, body string, fileIDs []ids.ID) (conversation.Message, error)
	CanRead(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error)
}

// Actors finds the plan's agents and people.
type Actors interface {
	ActorByID(ctx context.Context, id ids.ID) (identity.Actor, error)
}

// Projects resolves an item's project and reads its rules and repos.
type Projects interface {
	Get(ctx context.Context, by identity.Actor, id ids.ID) (projects.Project, error)
	Resolve(ctx context.Context, by identity.Actor, nameOrID string) (projects.Project, error)
	Rules(ctx context.Context, by identity.Actor, projectID ids.ID, version int, sections []string) (projects.RulesVersion, error)
}

// TestRuns reads the local test run a worker submits with.
type TestRuns interface {
	Get(ctx context.Context, by identity.Actor, id ids.ID) (testruns.Run, error)
}

// SessionNamer checks and makes session names (19.3): an item's name is
// the coder's session name in its thread.
type SessionNamer interface {
	CheckName(ctx context.Context, workspaceID ids.ID, name string) error
	SuggestName(ctx context.Context, workspaceID ids.ID, raw string) string
}

// RunLister lists the agents' runs (the supervisor's runs_list, 11).
type RunLister interface {
	AgentRuns(ctx context.Context, workspaceID ids.ID, agentIDs []ids.ID, limit int) ([]runs.Run, error)
}

// Deliveries puts the server's messages into an agent's inbox: a system
// message wakes nobody by itself.
type Deliveries interface {
	Insert(ctx context.Context, d delivery.Delivery) (bool, error)
}

// Service is the work module's use cases.
type Service struct {
	Store        Store
	Plans        Plans
	Conversation Conversation
	Actors       Actors
	Projects     Projects
	TestRuns     TestRuns
	Deliveries   Deliveries
	// Git integrates the reviewed items (9.2); nil: a human does (F2).
	Git             Git
	Hosts           HostsProvider
	Runs            MeasuredRunsReader
	RunList         RunLister
	SessionNames    SessionNamer
	PlanMetrics     PlanMetricsReader
	ActorDirectory  ActorDirectory
	ConvMetrics     ThreadReader
	QuestionMetrics QuestionMetricsReader
	SessionMetrics  SessionMetricsReader
	FocusSince      FocusSinceReader
	WorkspaceRuns   WorkspaceRunMetricsReader
	Events          eventlog.Store
	Bus             bus.Bus
	Tx              db.TxRunner
	IDs             ids.Generator
	Clock           clock.Clock

	chat chatter // agent messages per item thread (the chatter signal, 11)
}

// orchestrates: a human, or the plan's orchestrator.
func orchestrates(by identity.Actor, r Run) error {
	if err := by.CanWrite(); err != nil {
		return err
	}
	if by.Kind == identity.KindHuman || by.ID == r.OrchestratorID {
		return nil
	}
	return ErrForbidden
}

// ---- helpers ----

func (s *Service) thread(p plans.Plan, it Item) ids.ID {
	if it.ThreadRootID != nil {
		return *it.ThreadRootID
	}
	return p.ThreadRootID
}

// post writes a system message into a plan thread and, when to is set,
// puts it into that agent's inbox: a message of a human (or of the server
// on the human's "Mehet") is a task the agent takes; one an agent caused
// reaches the other agent through the plan's grant (14).
func (s *Service) post(ctx context.Context, r Run, p plans.Plan, thread, author, to ids.ID, body string) error {
	m, err := s.Conversation.PostSystemMessage(ctx, r.WorkspaceID, p.ChannelID, thread, author, body, nil)
	if err != nil || to == ids.Nil {
		return err
	}
	return s.wake(ctx, r, m, author, to)
}

func (s *Service) wake(ctx context.Context, r Run, m conversation.Message, from, to ids.ID) error {
	if s.Deliveries == nil {
		return nil
	}
	a, err := s.Actors.ActorByID(ctx, from)
	if err != nil {
		return err
	}
	d := delivery.Delivery{
		ID: s.IDs.New(), WorkspaceID: r.WorkspaceID, RecipientID: to, ItemKind: delivery.ItemMessage, ItemID: m.ID,
		ChannelID: m.ChannelID, FromActorID: from, Flags: delivery.FlagUnread | delivery.FlagMentioned | delivery.FlagWake,
		CreatedAt: s.Clock.Now(),
	}
	if a.Kind == identity.KindAgent {
		d.ItemKind, d.DelegatedBy, d.ViaGrant = delivery.ItemDelegated, r.ApprovedBy, true
	}
	inserted, err := s.Deliveries.Insert(ctx, d)
	if err != nil || !inserted {
		return err
	}
	// The item is written after the message's event: its own event wakes
	// the recipient's guard at once (as delegation does).
	ev, err := eventlog.NewEvent(s.IDs.New(), r.WorkspaceID, delivery.EventItemCreated, from, ids.Nil, "delivery", d.ID,
		delivery.ItemCreated{RecipientID: to.String(), ItemKind: d.ItemKind}, s.Clock.Now())
	if err != nil {
		return err
	}
	if out, ok := ctx.Value(pendingKey{}).(*[]eventlog.Event); ok {
		*out = append(*out, ev)
	}
	return nil
}

// pendingKey carries the events a helper adds to the transaction's outbox.
type pendingKey struct{}

// moved stores a state change: the item, its log entry and the event.
func (s *Service) moved(ctx context.Context, by identity.Actor, p plans.Plan, it Item, from, note string, details map[string]any) ([]eventlog.Event, error) {
	if !CanMove(from, it.State) {
		return nil, ErrState
	}
	// Compare-and-set on the state: the caller read the item before its
	// transaction, so a concurrent change (a cancel racing an integration,
	// two reviewers) must not be overwritten.
	if err := s.Store.MoveItem(ctx, &it, from); err != nil {
		if errors.Is(err, db.ErrConflict) {
			return nil, ErrState
		}
		return nil, err
	}
	if err := s.log(ctx, by, it, KindState, from, it.State, note, details); err != nil {
		return nil, err
	}
	ev, err := s.itemEvent(by, EventStateChanged, p, it, from)
	return []eventlog.Event{ev}, err
}

func (s *Service) log(ctx context.Context, by identity.Actor, it Item, kind, from, to, note string, details map[string]any) error {
	if details == nil {
		details = map[string]any{}
	}
	return s.Store.InsertEvent(ctx, Event{ID: s.IDs.New(), WorkspaceID: it.WorkspaceID, ItemID: it.ID, Kind: kind,
		FromState: from, ToState: to, ActorID: by.ID, Note: note, Details: details, CreatedAt: s.Clock.Now()})
}

func (s *Service) itemEvent(by identity.Actor, typ string, p plans.Plan, it Item, from string) (eventlog.Event, error) {
	c := Changed{ItemID: it.ID.String(), PlanID: p.ID.String(), Ref: Ref(p.Number, it.Number), Title: it.Title,
		State: it.State, FromState: from, Rounds: it.Rounds}
	if it.AssigneeID != nil {
		c.AssigneeID = it.AssigneeID.String()
	}
	return eventlog.NewEvent(s.IDs.New(), it.WorkspaceID, typ, by.ID, p.ChannelID, "work_item", it.ID, c, s.Clock.Now())
}

func (s *Service) runEvent(by identity.Actor, typ string, p plans.Plan, r Run, note string) (eventlog.Event, error) {
	c := RunChanged{PlanID: p.ID.String(), BreakdownState: r.BreakdownState, RunsUsed: r.RunsUsed, Note: note}
	if r.BudgetRuns != nil {
		c.BudgetRuns = *r.BudgetRuns
	}
	return eventlog.NewEvent(s.IDs.New(), p.WorkspaceID, typ, by.ID, p.ChannelID, "plan", p.ID, c, s.Clock.Now())
}

// inTx runs write in a transaction and appends the events it returns in
// the same transaction (the outbox), then wakes the listeners.
func (s *Service) inTx(ctx context.Context, write func(ctx context.Context) ([]eventlog.Event, error)) error {
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		var pending []eventlog.Event
		evs, err := write(context.WithValue(ctx, pendingKey{}, &pending))
		if err != nil || s.Events == nil {
			return err
		}
		evs = append(evs, pending...)
		for i := range evs {
			if err := s.Events.Append(ctx, &evs[i]); err != nil {
				return err
			}
			seq = evs[i].Seq
		}
		return nil
	})
	if err == nil && seq != 0 && s.Bus != nil {
		s.Bus.Notify(seq)
	}
	return err
}

// language is the workspace's language for the texts the server writes
// (systext); the default when the conversation service does not tell.
func (s *Service) language(ctx context.Context, workspaceID ids.ID) string {
	if l, ok := s.Conversation.(interface {
		Language(ctx context.Context, workspaceID ids.ID) string
	}); ok {
		return l.Language(ctx, workspaceID)
	}
	return systext.Default
}
