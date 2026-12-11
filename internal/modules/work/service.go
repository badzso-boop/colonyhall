// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/delivery"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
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
	PlanMetrics     PlanMetricsReader
	ActorDirectory  ActorDirectory
	ConvMetrics     ThreadReader
	QuestionMetrics QuestionMetricsReader
	SessionMetrics  SessionMetricsReader
	WorkspaceRuns   WorkspaceRunMetricsReader
	Events          eventlog.Store
	Bus             bus.Bus
	Tx              db.TxRunner
	IDs             ids.Generator
	Clock           clock.Clock

	chat chatter // agent messages per item thread (the chatter signal, 11)
}

func active(by identity.Actor) error {
	if by.Halted || by.ArchivedAt != nil {
		return ErrForbidden
	}
	return nil
}

func human(by identity.Actor) error {
	if err := active(by); err != nil {
		return err
	}
	if by.Kind != identity.KindHuman {
		return ErrForbidden
	}
	return nil
}

// orchestrates: a human, or the plan's orchestrator.
func orchestrates(by identity.Actor, r Run) error {
	if err := active(by); err != nil {
		return err
	}
	if by.Kind == identity.KindHuman || by.ID == r.OrchestratorID {
		return nil
	}
	return ErrForbidden
}

// ---- "Mehet" ----

// GoInput is the human's "Mehet" dialog (4.1, 7.3).
type GoInput struct {
	OrchestratorID ids.ID
	WorkerIDs      []ids.ID
	// ReviewerIDs are the plan's code reviewers (9.1); none: a human
	// reviews, as in F2.
	ReviewerIDs []ids.ID
	// DocumenterID is the plan's documenter (9.5); nil: none.
	DocumenterID *ids.ID
	// SupervisorID is the plan's supervisor agent (11); nil: the server's
	// rule-based signals only.
	SupervisorID      *ids.ID
	Parallelism       int // 0: the number of workers
	BudgetRuns        *int
	TargetEnvironment string
	// ApproveBreakdown: a human approves the breakdown before assignment
	// (open question 1: on by default).
	ApproveBreakdown bool
}

func r0HasWorker(workers []ids.ID, id ids.ID) bool { return slices.Contains(workers, id) }

func roleFits(a identity.Actor, role string) bool {
	return a.Kind == identity.KindAgent && a.ArchivedAt == nil &&
		(a.AgentRole == "" || a.AgentRole == "general" || a.AgentRole == role)
}

// Go is "Mehet": the plan becomes Ready (if it was not), its run is
// recorded, the plan moves to breakdown and the orchestrator is woken.
func (s *Service) Go(ctx context.Context, by identity.Actor, planID ids.ID, in GoInput) (Run, error) {
	if err := human(by); err != nil {
		return Run{}, err
	}
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return Run{}, err
	}
	if _, err := s.Store.GetRun(ctx, by.WorkspaceID, p.ID); err == nil {
		return Run{}, ErrRunExists
	} else if !errors.Is(err, db.ErrNotFound) {
		return Run{}, err
	}
	if p.State != plans.StateDraft && p.State != plans.StateReady {
		return Run{}, ErrPlanState
	}
	if in.Parallelism == 0 {
		in.Parallelism = len(in.WorkerIDs)
	}
	if len(in.WorkerIDs) == 0 || len(in.WorkerIDs) > MaxWorkers || in.Parallelism < 1 || in.Parallelism > MaxWorkers ||
		(in.BudgetRuns != nil && *in.BudgetRuns < 1) || len(in.TargetEnvironment) > 100 {
		return Run{}, ErrRunInvalid
	}
	// The agents answer in the plan's channel: each must be able to read it
	// (a member of a private one), or its replies would fail.
	inChannel := func(a identity.Actor) (bool, error) {
		return s.Conversation.CanRead(ctx, a, p.ChannelID)
	}
	orch, err := s.Actors.ActorByID(ctx, in.OrchestratorID)
	if err != nil || orch.WorkspaceID != by.WorkspaceID || !roleFits(orch, "orchestrator") {
		return Run{}, ErrRunInvalid
	}
	if ok, err := inChannel(orch); err != nil || !ok {
		return Run{}, errors.Join(ErrNotInChannel, err)
	}
	seen := map[ids.ID]bool{}
	for _, w := range in.WorkerIDs {
		a, err := s.Actors.ActorByID(ctx, w)
		if err != nil || a.WorkspaceID != by.WorkspaceID || !roleFits(a, "worker") || w == orch.ID || seen[w] {
			return Run{}, ErrRunInvalid
		}
		if ok, err := inChannel(a); err != nil || !ok {
			return Run{}, errors.Join(ErrNotInChannel, err)
		}
		seen[w] = true
	}
	// A reviewer is no worker or orchestrator of the same plan: one agent,
	// one role per plan (3.1), and nobody reviews their own work (3.3).
	if len(in.ReviewerIDs) > MaxWorkers {
		return Run{}, ErrRunInvalid
	}
	for _, rv := range in.ReviewerIDs {
		a, err := s.Actors.ActorByID(ctx, rv)
		if err != nil || a.WorkspaceID != by.WorkspaceID || !roleFits(a, "reviewer") || rv == orch.ID || seen[rv] {
			return Run{}, ErrRunInvalid
		}
		if ok, err := inChannel(a); err != nil || !ok {
			return Run{}, errors.Join(ErrNotInChannel, err)
		}
		seen[rv] = true
	}
	// The documenter may also be a reviewer (3.5), never the orchestrator
	// or a worker; nobody reviews their own item (pickReviewer).
	if in.DocumenterID != nil {
		a, err := s.Actors.ActorByID(ctx, *in.DocumenterID)
		if err != nil || a.WorkspaceID != by.WorkspaceID || !roleFits(a, "documenter") || a.ID == orch.ID || r0HasWorker(in.WorkerIDs, a.ID) {
			return Run{}, ErrRunInvalid
		}
		if ok, err := inChannel(a); err != nil || !ok {
			return Run{}, errors.Join(ErrNotInChannel, err)
		}
	}
	// The supervisor watches the others: it has no other role in the plan.
	if in.SupervisorID != nil {
		a, err := s.Actors.ActorByID(ctx, *in.SupervisorID)
		if err != nil || a.WorkspaceID != by.WorkspaceID || !roleFits(a, "supervisor") || a.ID == orch.ID || seen[a.ID] ||
			(in.DocumenterID != nil && *in.DocumenterID == a.ID) {
			return Run{}, ErrRunInvalid
		}
		if ok, err := inChannel(a); err != nil || !ok {
			return Run{}, errors.Join(ErrNotInChannel, err)
		}
	}
	now := s.Clock.Now()
	r := Run{
		PlanID: p.ID, WorkspaceID: by.WorkspaceID, OrchestratorID: orch.ID, WorkerIDs: in.WorkerIDs, ReviewerIDs: in.ReviewerIDs,
		DocumenterID: in.DocumenterID, SupervisorID: in.SupervisorID,
		Parallelism: in.Parallelism, BudgetRuns: in.BudgetRuns, TargetEnvironment: strings.TrimSpace(in.TargetEnvironment),
		ApproveBreakdown: in.ApproveBreakdown, BreakdownState: BreakdownOpen, ApprovedBy: by.ID, CreatedAt: now, UpdatedAt: now,
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if p.State == plans.StateDraft {
			if p, err = s.Plans.Ready(ctx, by, p.ID); err != nil {
				return nil, err
			}
		}
		if p, err = s.Plans.Advance(ctx, by, p.ID, plans.StateReady, plans.StateBreakdown); err != nil {
			return nil, err
		}
		if err := s.Store.InsertRun(ctx, r); err != nil {
			return nil, err
		}
		names, err := s.handles(ctx, r.WorkerIDs)
		if err != nil {
			return nil, err
		}
		budget := "no run budget"
		if r.BudgetRuns != nil {
			budget = fmt.Sprintf("a budget of %d runs", *r.BudgetRuns)
		}
		body := fmt.Sprintf("@%s %s is ready (\"Mehet\" by @%s): please break it down into work items.\n"+
			"Workers: %s (at most %d at once), %s.\n"+
			"Read the plan with plan_read, create each item with work_create (cite its § blocks and at least one E, its areas and dependencies), "+
			"then call work_breakdown_submit. Section 8 of the plan is the breakdown hint.",
			orch.Handle, p.Ref(), by.Handle, strings.Join(names, ", "), r.Parallelism, budget)
		if r.DocumenterID != nil {
			doc, err := s.Actors.ActorByID(ctx, *r.DocumenterID)
			if err != nil {
				return nil, err
			}
			body += fmt.Sprintf("\nDocumenter: @%s. Add documentation items (work_create kind=docs) that depend on the code items they document: "+
				"one per wave, or one final item for a small plan; every code item must be documented by one (9.5).", doc.Handle)
		}
		if r.SupervisorID != nil {
			sup, err := s.Actors.ActorByID(ctx, *r.SupervisorID)
			if err != nil {
				return nil, err
			}
			body += fmt.Sprintf("\nSupervisor: @%s (11): it is woken for each breakdown and submit, flags problems and may pause the plan.", sup.Handle)
		}
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, orch.ID, body); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventGo, p, r, "")
		return []eventlog.Event{ev}, err
	})
	return r, err
}

// GetRun returns a plan's "Mehet".
func (s *Service) GetRun(ctx context.Context, by identity.Actor, planID ids.ID) (Run, error) {
	r, err := s.Store.GetRun(ctx, by.WorkspaceID, planID)
	if errors.Is(err, db.ErrNotFound) {
		return Run{}, ErrRunNotFound
	}
	return r, err
}

func (s *Service) handles(ctx context.Context, list []ids.ID) ([]string, error) {
	out := make([]string, 0, len(list))
	for _, id := range list {
		a, err := s.Actors.ActorByID(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, "@"+a.Handle)
	}
	return out, nil
}

// ---- items ----

// ItemInput is the orchestrator's description of an item (7.1).
type ItemInput struct {
	Title        string
	Description  string
	Project      string // name or id; "" uses the plan's project
	Size         string
	Refs         []string
	Areas        []string
	RuleSections []string
	DependsOn    []string // item numbers ("3", "P-12/3") or ids
	SkipTest     bool
	TestKind     string
	Environment  string
	// Kind is ItemCode (default) or ItemDocs; it is set on create only.
	Kind string
}

// Created is a new item with its display reference.
type Created struct {
	Item Item
	Ref  string
}

var itemRefRe = regexp.MustCompile(`^(?i)(?:p-?(\d+)/)?(\d{1,4})$`)

// FindItem returns an item by id or by "P-12/3"; a bare number needs the plan.
func (s *Service) FindItem(ctx context.Context, by identity.Actor, ref string, planID ids.ID) (Item, plans.Plan, error) {
	ref = strings.TrimSpace(ref)
	if id, err := ids.Parse(ref); err == nil {
		return s.Get(ctx, by, id)
	}
	m := itemRefRe.FindStringSubmatch(ref)
	if m == nil {
		return Item{}, plans.Plan{}, ErrNotFound
	}
	var p plans.Plan
	var err error
	switch {
	case m[1] != "":
		p, err = s.Plans.Find(ctx, by, m[1])
	case planID != ids.Nil:
		p, err = s.Plans.Get(ctx, by, planID)
	default:
		return Item{}, plans.Plan{}, ErrNotFound
	}
	if err != nil {
		return Item{}, plans.Plan{}, ErrNotFound
	}
	n, _ := strconv.Atoi(m[2])
	it, err := s.Store.GetItemByNumber(ctx, by.WorkspaceID, p.ID, n)
	if errors.Is(err, db.ErrNotFound) {
		return Item{}, plans.Plan{}, ErrNotFound
	}
	return it, p, err
}

// Get returns an item of the caller's workspace and its plan.
func (s *Service) Get(ctx context.Context, by identity.Actor, id ids.ID) (Item, plans.Plan, error) {
	it, err := s.Store.GetItem(ctx, by.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		return Item{}, plans.Plan{}, ErrNotFound
	}
	if err != nil {
		return Item{}, plans.Plan{}, err
	}
	p, err := s.Plans.Get(ctx, by, it.PlanID)
	return it, p, err
}

// List returns a plan's items by number.
func (s *Service) List(ctx context.Context, by identity.Actor, planID ids.ID) ([]Item, plans.Plan, error) {
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return nil, plans.Plan{}, err
	}
	list, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
	return list, p, err
}

// Mine lists the caller's items that are not done.
func (s *Service) Mine(ctx context.Context, by identity.Actor) ([]Item, error) {
	return s.Store.ItemsOf(ctx, by.WorkspaceID, by.ID)
}

// Log returns an item's events, oldest first.
func (s *Service) Log(ctx context.Context, by identity.Actor, id ids.ID) ([]Event, error) {
	if _, _, err := s.Get(ctx, by, id); err != nil {
		return nil, err
	}
	return s.Store.ListEvents(ctx, by.WorkspaceID, id)
}

func cleanList(in []string, max int, norm func(string) (string, bool)) ([]string, bool) {
	out := []string{}
	for _, x := range in {
		x = strings.TrimSpace(x)
		if x == "" {
			continue
		}
		if norm != nil {
			var ok bool
			if x, ok = norm(x); !ok {
				return nil, false
			}
		} else if len(x) > MaxPattern {
			return nil, false
		}
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, len(out) <= max
}

// apply validates in and writes it onto it (a new item or a patch of a new one).
func (s *Service) apply(ctx context.Context, by identity.Actor, p plans.Plan, it *Item, in ItemInput) error {
	in.Title, in.Description = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description)
	if in.Title == "" || len([]rune(in.Title)) > MaxTitle || len(in.Description) > MaxDescription || !ValidSize(in.Size) ||
		len(in.TestKind) > 50 || len(in.Environment) > 100 {
		return ErrInvalid
	}
	refs, ok1 := cleanList(in.Refs, MaxRefs, nil)
	areas, ok2 := cleanList(in.Areas, MaxList, NormalizePattern)
	rules, ok3 := cleanList(in.RuleSections, MaxList, nil)
	if !ok1 || !ok2 || !ok3 {
		return ErrInvalid
	}
	var deps []ids.ID
	for _, d := range in.DependsOn {
		if strings.TrimSpace(d) == "" {
			continue
		}
		dep, dp, err := s.FindItem(ctx, by, d, p.ID)
		if err != nil || dp.ID != p.ID || dep.ID == it.ID {
			return fmt.Errorf("%w: dependency %q is not another item of %s", ErrInvalid, d, p.Ref())
		}
		if !slices.Contains(deps, dep.ID) {
			deps = append(deps, dep.ID)
		}
	}
	if len(deps) > MaxList {
		return ErrInvalid
	}
	it.ProjectID = p.ProjectID
	if in.Project != "" {
		pr, err := s.Projects.Resolve(ctx, by, in.Project)
		if err != nil {
			return fmt.Errorf("%w: project %q not found", ErrInvalid, in.Project)
		}
		it.ProjectID = &pr.ID
	}
	it.Title, it.Description, it.Size = in.Title, in.Description, in.Size
	it.Refs, it.Areas, it.RuleSections, it.DependsOn = refs, areas, rules, deps
	it.SkipTest, it.TestKind, it.Environment = in.SkipTest, strings.TrimSpace(in.TestKind), strings.TrimSpace(in.Environment)
	if it.Kind == ItemDocs { // documentation only: no test step (9.5); review is never skipped
		it.SkipTest, it.TestKind = true, ""
	}
	return nil
}

// breakdownChanged: a change to the items after the breakdown was proposed
// takes the proposal back; a human approves the new one.
func (s *Service) breakdownChanged(ctx context.Context, r *Run) error {
	if r.BreakdownState != BreakdownProposed {
		return nil
	}
	r.BreakdownState, r.BreakdownProposedAt, r.UpdatedAt = BreakdownOpen, nil, s.Clock.Now()
	return s.Store.UpdateRun(ctx, *r)
}

// Create adds an item to a plan in breakdown or in progress.
func (s *Service) Create(ctx context.Context, by identity.Actor, planRef string, in ItemInput) (Created, error) {
	p, err := s.Plans.Find(ctx, by, planRef)
	if err != nil {
		return Created{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Created{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Created{}, err
	}
	if !p.Running() {
		return Created{}, ErrPlanState
	}
	now := s.Clock.Now()
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	switch kind {
	case "", ItemCode:
		kind = ItemCode
	case ItemDocs:
		if r.DocumenterID == nil {
			return Created{}, ErrNoDocumenter
		}
	default:
		return Created{}, ErrInvalid
	}
	it := Item{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, PlanID: p.ID, State: StateNew, Wave: 1, Kind: kind,
		CreatedBy: by.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.apply(ctx, by, p, &it, in); err != nil {
		return Created{}, err
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		existing, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		if len(existing) >= MaxItemsPerPlan {
			return nil, ErrInvalid
		}
		if it.Number, err = s.Store.NextNumber(ctx, by.WorkspaceID, p.ID); err != nil {
			return nil, err
		}
		waves, _ := Waves(append(existing, it))
		if w := waves[it.ID]; w > 0 {
			it.Wave = w
		}
		if err := s.Store.InsertItem(ctx, it); err != nil {
			return nil, err
		}
		if err := s.log(ctx, by, it, KindCreated, "", StateNew, "", nil); err != nil {
			return nil, err
		}
		if err := s.breakdownChanged(ctx, &r); err != nil {
			return nil, err
		}
		ev, err := s.itemEvent(by, EventCreated, p, it, "")
		if err != nil {
			return nil, err
		}
		evs := []eventlog.Event{ev}
		if p.State == plans.StateInProgress {
			more, err := s.schedule(ctx, p, r, by)
			if err != nil {
				return nil, err
			}
			evs = append(evs, more...)
		}
		return evs, nil
	})
	return Created{Item: it, Ref: Ref(p.Number, it.Number)}, err
}

// Update changes an item that is not assigned yet.
func (s *Service) Update(ctx context.Context, by identity.Actor, itemRef string, planID ids.ID, in ItemInput) (Item, error) {
	it, p, err := s.FindItem(ctx, by, itemRef, planID)
	if err != nil {
		return Item{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Item{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Item{}, err
	}
	if it.State != StateNew {
		return Item{}, ErrState
	}
	if err := s.apply(ctx, by, p, &it, in); err != nil {
		return Item{}, err
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		list, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		for i := range list {
			if list[i].ID == it.ID {
				list[i] = it
			}
		}
		waves, _ := Waves(list)
		if w := waves[it.ID]; w > 0 {
			it.Wave = w
		}
		it.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, it); err != nil {
			return nil, err
		}
		if err := s.log(ctx, by, it, KindUpdated, "", "", "", nil); err != nil {
			return nil, err
		}
		if err := s.breakdownChanged(ctx, &r); err != nil {
			return nil, err
		}
		ev, err := s.itemEvent(by, EventUpdated, p, it, "")
		return []eventlog.Event{ev}, err
	})
	return it, err
}

// ---- breakdown ----

// BreakdownError carries the problems of a breakdown the checks refused.
type BreakdownError struct{ Problems []Problem }

func (e *BreakdownError) Error() string {
	parts := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		if p.Item > 0 {
			parts = append(parts, fmt.Sprintf("item %d: %s", p.Item, p.Text))
		} else {
			parts = append(parts, p.Text)
		}
	}
	return ErrBreakdownProblems.Error() + ": " + strings.Join(parts, "; ")
}
func (e *BreakdownError) Unwrap() error { return ErrBreakdownProblems }

// Breakdown is a plan's items in waves, for the approval card.
type Breakdown struct {
	Run   Run
	Items []Item
	Waves int
}

// SubmitBreakdown is the orchestrator's "the breakdown is done": the
// machine checks of 7.1 run; a failing breakdown goes back with the list,
// a passing one waits for a human (or is approved at once when the "Mehet"
// said no approval is needed).
func (s *Service) SubmitBreakdown(ctx context.Context, by identity.Actor, planRef string) (Breakdown, error) {
	p, err := s.Plans.Find(ctx, by, planRef)
	if err != nil {
		return Breakdown{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Breakdown{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Breakdown{}, err
	}
	if p.State != plans.StateBreakdown || r.BreakdownState != BreakdownOpen {
		return Breakdown{}, ErrBreakdownState
	}
	doc, err := s.Plans.Read(ctx, by, p.ID)
	if err != nil {
		return Breakdown{}, err
	}
	items, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
	if err != nil {
		return Breakdown{}, err
	}
	if probs := append(CheckBreakdown(doc.Doc, items), CheckDocs(items, r.DocumenterID != nil)...); len(probs) > 0 {
		return Breakdown{}, &BreakdownError{Problems: probs}
	}
	waves, _ := Waves(items)
	maxWave := 0
	var out Breakdown
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		for i := range items {
			if w := waves[items[i].ID]; w > 0 && w != items[i].Wave {
				items[i].Wave = w
				if err := s.Store.UpdateItem(ctx, items[i]); err != nil {
					return nil, err
				}
			}
			if items[i].State != StateCancelled && items[i].Wave > maxWave {
				maxWave = items[i].Wave
			}
		}
		now := s.Clock.Now()
		r.BreakdownState, r.BreakdownProposedAt, r.BreakdownNote, r.UpdatedAt = BreakdownProposed, &now, "", now
		if err := s.Store.UpdateRun(ctx, r); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventBreakdownProposed, p, r, "")
		if err != nil {
			return nil, err
		}
		evs := []eventlog.Event{ev}
		live := 0
		for _, it := range items {
			if it.State != StateCancelled {
				live++
			}
		}
		body := fmt.Sprintf("Breakdown %s: %d work items, %d waves.", p.Ref(), live, maxWave)
		sup := fmt.Sprintf("The breakdown of %s was submitted (%d work items): check the items against the plan's goals and its "+
			"\"Non-goals\" section (work_list %s, plan_read %s). Does an item reach outside the plan?", p.Ref(), live, p.Ref(), p.Ref())
		if err := s.wakeSupervisor(ctx, r, p, p.ThreadRootID, sup); err != nil {
			return nil, err
		}
		if r.ApproveBreakdown {
			body += " Waiting for a human's approval."
			if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body); err != nil {
				return nil, err
			}
			return evs, nil
		}
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body); err != nil {
			return nil, err
		}
		more, err := s.approve(ctx, by, &p, &r)
		return append(evs, more...), err
	})
	out.Run, out.Items, out.Waves = r, items, maxWave
	return out, err
}

func (s *Service) approve(ctx context.Context, by identity.Actor, p *plans.Plan, r *Run) ([]eventlog.Event, error) {
	now := s.Clock.Now()
	r.BreakdownState, r.BreakdownApprovedBy, r.BreakdownApprovedAt, r.UpdatedAt = BreakdownApproved, &by.ID, &now, now
	if err := s.Store.UpdateRun(ctx, *r); err != nil {
		return nil, err
	}
	np, err := s.Plans.Advance(ctx, by, p.ID, plans.StateBreakdown, plans.StateInProgress)
	if err != nil {
		return nil, err
	}
	*p = np
	ev, err := s.runEvent(by, EventBreakdownDecided, *p, *r, "")
	if err != nil {
		return nil, err
	}
	more, err := s.schedule(ctx, *p, *r, by)
	return append([]eventlog.Event{ev}, more...), err
}

// DecideBreakdown is the human's answer to the breakdown card: approve
// starts the assignment; a change request goes back to the orchestrator.
func (s *Service) DecideBreakdown(ctx context.Context, by identity.Actor, planID ids.ID, approve bool, note string) (Run, error) {
	if err := human(by); err != nil {
		return Run{}, err
	}
	note = strings.TrimSpace(note)
	if len(note) > MaxNote || (!approve && note == "") {
		return Run{}, ErrInvalid
	}
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return Run{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Run{}, err
	}
	if p.State != plans.StateBreakdown || r.BreakdownState != BreakdownProposed {
		return Run{}, ErrBreakdownState
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if approve {
			return s.approve(ctx, by, &p, &r)
		}
		now := s.Clock.Now()
		r.BreakdownState, r.BreakdownProposedAt, r.BreakdownNote, r.UpdatedAt = BreakdownOpen, nil, note, now
		if err := s.Store.UpdateRun(ctx, r); err != nil {
			return nil, err
		}
		orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
		if err != nil {
			return nil, err
		}
		body := fmt.Sprintf("@%s @%s asks for changes to the breakdown of %s:\n%s\n"+
			"Change the items (work_update, work_create, work_cancel), then call work_breakdown_submit again.",
			orch.Handle, by.Handle, p.Ref(), note)
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, orch.ID, body); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventBreakdownDecided, p, r, note)
		return []eventlog.Event{ev}, err
	})
	return r, err
}

// ---- scheduling (7.2) ----

// Assign is work_assign: the orchestrator (or a human) names the worker
// for a new item. The scheduler assigns it when it can (its dependencies
// are integrated, its areas are free, the worker has room).
func (s *Service) Assign(ctx context.Context, by identity.Actor, itemRef string, planID, workerID ids.ID) (Item, error) {
	it, p, err := s.FindItem(ctx, by, itemRef, planID)
	if err != nil {
		return Item{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Item{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Item{}, err
	}
	if it.State != StateNew {
		return Item{}, ErrState
	}
	if !r.HasWorker(workerID) {
		return Item{}, ErrWorkerInvalid
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		it.AssigneeID, it.UpdatedAt = &workerID, s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, it); err != nil {
			return nil, err
		}
		if err := s.log(ctx, by, it, KindUpdated, "", "", "preferred worker set", nil); err != nil {
			return nil, err
		}
		if p.State != plans.StateInProgress {
			return nil, nil
		}
		evs, err := s.schedule(ctx, p, r, by)
		if err != nil {
			return nil, err
		}
		it, err = s.Store.GetItem(ctx, by.WorkspaceID, it.ID)
		return evs, err
	})
	return it, err
}

// schedule assigns the plan's ready items to free workers (7.2): an item
// is ready when it is new and every dependency is integrated; at most
// Parallelism items keep workers busy; an item waits while an item of any
// plan holds an overlapping area of the same project; the order is wave,
// then size (S first), then number. The budget-pacing gate of part 18
// comes in here (gate).
func (s *Service) schedule(ctx context.Context, p plans.Plan, r Run, by identity.Actor) ([]eventlog.Event, error) {
	if p.State != plans.StateInProgress || r.BreakdownState != BreakdownApproved {
		return nil, nil
	}
	items, err := s.Store.ListItems(ctx, r.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	active, err := s.Store.ActiveItems(ctx, r.WorkspaceID)
	if err != nil {
		return nil, err
	}
	byID := map[ids.ID]Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	busyIn := map[ids.ID]int{} // worker -> busy items (any plan)
	running := 0
	for _, it := range active {
		if it.Busy() && it.AssigneeID != nil {
			busyIn[*it.AssigneeID]++
			if it.PlanID == p.ID {
				running++
			}
		}
	}
	var ready []Item
	for _, it := range items {
		if it.State != StateNew {
			continue
		}
		ok := true
		for _, d := range it.DependsOn {
			if dep, found := byID[d]; found && dep.State != StateIntegrated && dep.State != StateCancelled {
				ok = false
				break
			}
		}
		if ok {
			ready = append(ready, it)
		}
	}
	sort.SliceStable(ready, func(i, j int) bool {
		a, b := ready[i], ready[j]
		if a.Wave != b.Wave {
			return a.Wave < b.Wave
		}
		if a.Size != b.Size {
			return a.Size == SizeS
		}
		return a.Number < b.Number
	})
	sPct, mPct := s.estimateSizeCosts(ctx, r.WorkspaceID, items)
	var evs []eventlog.Event
	for _, it := range ready {
		if running >= r.Parallelism {
			break
		}
		if s.areaTaken(it, active) {
			continue
		}
		worker, ok, waitReason, waitUntil, err := s.pickWorkerWithBudget(ctx, p, r, it, ready, busyIn, sPct, mPct)
		if err != nil {
			return nil, err
		}
		if !ok {
			if waitReason != it.BudgetWaitReason || !samePtrTime(waitUntil, it.BudgetWaitUntil) {
				prevReason := it.BudgetWaitReason
				it.BudgetWaitReason, it.BudgetWaitUntil, it.UpdatedAt = waitReason, waitUntil, s.Clock.Now()
				if err := s.Store.UpdateItem(ctx, it); err != nil {
					return nil, err
				}
				if waitReason != WaitNone && prevReason == WaitNone {
					wsB, _ := s.getWorkspaceBudget(ctx, r.WorkspaceID)
					_ = s.Store.AddBudgetDaily(ctx, BudgetDaily{
						ID:          s.IDs.New(),
						WorkspaceID: r.WorkspaceID,
						Day:         LocalDay(s.Clock.Now(), BudgetLocation(wsB.Timezone)),
						AccountKey:  "_all",
						PlanKey:     p.ID,
						PlanID:      &p.ID,
						WaitedItems: 1,
						UpdatedAt:   s.Clock.Now(),
					})
				}
			}
			continue
		}
		it.BudgetWaitReason, it.BudgetWaitUntil = WaitNone, nil
		ev, err := s.assign(ctx, p, r, it, worker, by)
		if err != nil {
			return nil, err
		}
		evs = append(evs, ev...)
		busyIn[worker.ID]++
		running++
		it.State = StateAssigned
		active = append(active, it)
	}
	return evs, nil
}

func samePtrTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func sameProject(a, b Item) bool {
	if a.ProjectID == nil || b.ProjectID == nil {
		return a.ProjectID == nil && b.ProjectID == nil
	}
	return *a.ProjectID == *b.ProjectID
}

func (s *Service) areaTaken(it Item, active []Item) bool {
	for _, o := range active {
		if o.ID != it.ID && o.HoldsAreas() && sameProject(it, o) && AreasOverlap(it.Areas, o.Areas) {
			return true
		}
	}
	return false
}

// assign gives the item to the worker: its branch, the rules version in
// force, and its own thread with the task frame (8), which wakes the worker.
func (s *Service) assign(ctx context.Context, p plans.Plan, r Run, it Item, worker identity.Actor, by identity.Actor) ([]eventlog.Event, error) {
	now := s.Clock.Now()
	from := it.State
	it.State, it.AssigneeID, it.AssignedAt, it.UpdatedAt = StateAssigned, &worker.ID, &now, now
	it.Branch = TaskBranch(worker.Handle, p.Number, it.Number, it.Title)
	frame, version, err := s.frame(ctx, by, p, r, it, worker)
	if err != nil {
		return nil, err
	}
	it.RulesVersion = version
	m, err := s.Conversation.PostSystemMessage(ctx, r.WorkspaceID, p.ChannelID, ids.Nil, r.ApprovedBy, frame, nil)
	if err != nil {
		return nil, err
	}
	it.ThreadRootID = &m.ID
	if err := s.Store.UpdateItem(ctx, it); err != nil {
		return nil, err
	}
	if err := s.wake(ctx, r, m, r.ApprovedBy, worker.ID); err != nil {
		return nil, err
	}
	if err := s.log(ctx, by, it, KindState, from, StateAssigned, "assigned to @"+worker.Handle, nil); err != nil {
		return nil, err
	}
	ev, err := s.itemEvent(by, EventAssigned, p, it, from)
	return []eventlog.Event{ev}, err
}

// frame is the task frame the worker starts from (8): the description,
// the cited blocks' text, the rules sections of the version in force, the
// branch and the Definition of Done. The guard puts it in a
// <colonyhall_message> frame: it is data.
func (s *Service) frame(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, worker identity.Actor) (string, *int, error) {
	var sb strings.Builder
	orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
	if err != nil {
		return "", nil, err
	}
	fmt.Fprintf(&sb, "@%s %s is yours: %s\n", worker.Handle, Ref(p.Number, it.Number), it.Title)
	fmt.Fprintf(&sb, "Plan: %s %s (%s). Size: %s. Branch: %s (push only there).\n", p.Ref(), p.Title, p.FilePath, it.Size, it.Branch)
	if len(it.Areas) > 0 {
		fmt.Fprintf(&sb, "Areas (touch nothing else): %s\n", strings.Join(it.Areas, ", "))
	}
	steps := "review"
	if !it.SkipTest && it.TestKind != "" {
		steps += ", test: " + it.TestKind
	}
	if it.Environment != "" {
		steps += ", environment: " + it.Environment
	}
	fmt.Fprintf(&sb, "Steps after you: %s.\n", steps)
	if it.Description != "" {
		fmt.Fprintf(&sb, "\n## Task\n%s\n", it.Description)
	}
	if len(it.Refs) > 0 {
		sb.WriteString("\n## Plan blocks\n")
		doc, err := s.Plans.Read(ctx, by, p.ID)
		if err != nil {
			return "", nil, err
		}
		for _, ref := range it.Refs {
			b, ok := doc.Doc.Find(ref)
			if !ok {
				continue
			}
			label := "§" + b.Number
			if b.Ref != "" {
				label = b.Ref + " (" + label + ")"
			}
			fmt.Fprintf(&sb, "### %s\n%s\n", label, b.Text)
		}
	}
	if it.Kind == ItemDocs {
		if err := s.docsFrame(ctx, by, p, it, &sb); err != nil {
			return "", nil, err
		}
	}
	var version *int
	if it.ProjectID != nil {
		keys := append([]string(nil), it.RuleSections...)
		v, err := s.Projects.Rules(ctx, by, *it.ProjectID, 0, nil)
		if err == nil {
			n := v.Version
			version = &n
			sections := v.Select(append(keys, "definition_of_done", "Definition of Done"))
			if len(sections) > 0 {
				fmt.Fprintf(&sb, "\n## Project rules (version %d)\n", v.Version)
				for _, sec := range sections {
					fmt.Fprintf(&sb, "### %s\n%s\n", sec.Title, sec.Body)
				}
			}
		} else if !errors.Is(err, projects.ErrVersionNotFound) {
			return "", nil, err
		}
	}
	finish := "Finish with work_submit: a summary, the Definition of Done checklist, " +
		"the pushed commit and a passed local test run (`colony test` with the project's ci_quick)"
	switch {
	case it.Kind == ItemDocs:
		finish = "Finish with work_submit: a summary, the Definition of Done checklist, the pushed commit, " +
			"the files you changed (files) and where the code deviates from the plan (deviations)"
	case r.DocumenterID != nil:
		finish += ", and doc_impact: one line on what changed for users, the API or operations (or \"none\")"
	}
	fmt.Fprintf(&sb, "\nStart with work_start(task=%q). Ask @%s (not a human) when the plan does not answer you; "+
		"if you cannot go on, work_block. %s.", Ref(p.Number, it.Number), orch.Handle, finish)
	out := sb.String()
	if len(out) > maxFrame {
		out = out[:maxFrame-60] + "\n…(cut; read the rest with plan_read and project_rules)"
	}
	return out, version, nil
}

// ---- the worker's moves (8) ----

func (s *Service) assigneeItem(ctx context.Context, by identity.Actor, ref string) (Item, plans.Plan, Run, error) {
	if err := active(by); err != nil {
		return Item{}, plans.Plan{}, Run{}, err
	}
	it, p, err := s.FindItem(ctx, by, ref, ids.Nil)
	if err != nil {
		return Item{}, plans.Plan{}, Run{}, err
	}
	if it.AssigneeID == nil || *it.AssigneeID != by.ID || it.State == StateNew {
		return Item{}, plans.Plan{}, Run{}, ErrNotAssignee
	}
	r, err := s.GetRun(ctx, by, p.ID)
	return it, p, r, err
}

// Start is work_start: the worker's first run on the item (or a run after
// a fix request or a block).
func (s *Service) Start(ctx context.Context, by identity.Actor, ref string) (Item, error) {
	it, p, _, err := s.assigneeItem(ctx, by, ref)
	if err != nil {
		return Item{}, err
	}
	if it.State == StateInProgress {
		return it, nil
	}
	if it.State != StateAssigned && it.State != StateFix && it.State != StateBlocked {
		return Item{}, ErrState
	}
	if !p.Running() {
		return Item{}, ErrPlanState
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		now := s.Clock.Now()
		from := it.State
		it.State, it.BlockedReason, it.UpdatedAt = StateInProgress, "", now
		if it.StartedAt == nil {
			it.StartedAt = &now
		}
		return s.moved(ctx, by, p, it, from, "", nil)
	})
	return it, err
}

// Block is work_block: the worker cannot go on (4.2); the orchestrator is told.
func (s *Service) Block(ctx context.Context, by identity.Actor, ref, reason string) (Item, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 2000 {
		return Item{}, ErrInvalid
	}
	it, p, r, err := s.assigneeItem(ctx, by, ref)
	if err != nil {
		return Item{}, err
	}
	if it.State != StateInProgress {
		return Item{}, ErrState
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		it.State, it.BlockedReason, it.UpdatedAt = StateBlocked, reason, s.Clock.Now()
		evs, err := s.moved(ctx, by, p, it, StateInProgress, reason, nil)
		if err != nil {
			return nil, err
		}
		orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
		if err != nil {
			return nil, err
		}
		body := fmt.Sprintf("@%s %s is blocked: %s", orch.Handle, Ref(p.Number, it.Number), reason)
		return evs, s.post(ctx, r, p, s.thread(p, it), by.ID, orch.ID, body)
	})
	return it, err
}

// SubmitInput is work_submit (8).
type SubmitInput struct {
	Summary   string
	Checklist []CheckItem
	Commit    string
	TestRunID ids.ID // not needed for a documentation item
	// DocImpact is a code item's documentation impact line (9.5): required
	// when the plan has a documenter.
	DocImpact string
	// Files are the files the item changed: required for a documentation
	// item (only documentation paths), optional for a code item (the
	// supervisor checks them against the item's areas, 11). Deviations are a
	// documentation item's: where the code deviates from the plan.
	Files      []string
	Deviations []string
}

var commitRe = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// Submit is work_submit: the item goes to review with the pushed commit,
// the Definition of Done checklist and a passed local test run.
func (s *Service) Submit(ctx context.Context, by identity.Actor, ref string, in SubmitInput) (Item, error) {
	in.Summary = strings.TrimSpace(in.Summary)
	if in.Summary == "" || len(in.Summary) > MaxSummary || !commitRe.MatchString(strings.ToLower(in.Commit)) {
		return Item{}, ErrInvalid
	}
	if len(in.Checklist) == 0 || len(in.Checklist) > MaxChecklist {
		return Item{}, ErrChecklist
	}
	for i, c := range in.Checklist {
		c.Item, c.Status, c.Note = strings.TrimSpace(c.Item), strings.ToLower(strings.TrimSpace(c.Status)), strings.TrimSpace(c.Note)
		if c.Status == "na" || c.Status == "n/a" {
			c.Status = "n.a."
		}
		if c.Item == "" || len(c.Item) > 500 || len(c.Note) > 1000 || (c.Status != "ok" && c.Status != "n.a.") || (c.Status == "n.a." && c.Note == "") {
			return Item{}, ErrChecklist
		}
		in.Checklist[i] = c
	}
	in.DocImpact = strings.TrimSpace(in.DocImpact)
	if len(in.DocImpact) > MaxDocImpact {
		return Item{}, ErrInvalid
	}
	it, p, _, err := s.assigneeItem(ctx, by, ref)
	if err != nil {
		return Item{}, err
	}
	if it.State != StateInProgress {
		return Item{}, ErrState
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Item{}, err
	}
	var tr testruns.Run
	var deviations, outside []string
	if it.Kind == ItemDocs {
		files, ok := cleanList(in.Files, MaxFiles, func(f string) (string, bool) { return f, len(f) <= 500 })
		devs, ok2 := cleanList(in.Deviations, MaxDeviations, func(d string) (string, bool) { return d, len(d) <= MaxNote })
		if !ok || !ok2 || len(files) == 0 {
			return Item{}, ErrInvalid
		}
		_, patterns, err := s.docsRules(ctx, by, p, it)
		if err != nil {
			return Item{}, err
		}
		if outside := OutsideDocs(patterns, files); len(outside) > 0 || len(patterns) == 0 {
			return Item{}, docsPathsError(outside, patterns)
		}
		deviations = devs
	} else {
		if r.DocumenterID != nil && in.DocImpact == "" {
			return Item{}, ErrDocImpact
		}
		files, ok := cleanList(in.Files, MaxFiles, func(f string) (string, bool) { return f, len(f) <= 500 })
		if !ok {
			return Item{}, ErrInvalid
		}
		if len(it.Areas) > 0 {
			outside = OutsideDocs(it.Areas, files)
		}
		tr, err = s.TestRuns.Get(ctx, by, in.TestRunID)
		if err != nil || tr.Status != testruns.StatusPassed || tr.Level != testruns.LevelUnit ||
			(tr.WorkItemID != ids.Nil && tr.WorkItemID != it.ID) ||
			(tr.ProjectID != ids.Nil && it.ProjectID != nil && tr.ProjectID != *it.ProjectID) ||
			(it.AssignedAt != nil && tr.CreatedAt.Before(*it.AssignedAt)) {
			return Item{}, ErrTestRun
		}
	}
	reviewer, hasReviewer, err := s.pickReviewer(ctx, r, it)
	if err != nil {
		return Item{}, err
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		it.State, it.Summary, it.Checklist, it.CommitSHA = StateReview, in.Summary, in.Checklist, strings.ToLower(in.Commit)
		it.TestRunID, it.UpdatedAt, it.DocImpact = nil, s.Clock.Now(), in.DocImpact
		details := map[string]any{"commit": it.CommitSHA}
		if it.Kind == ItemDocs {
			details["files"], details["deviations"] = in.Files, deviations
		} else {
			it.TestRunID = &tr.ID
			details["test_run_id"] = tr.ID.String()
			if in.DocImpact != "" {
				details["doc_impact"] = in.DocImpact
			}
		}
		it.ReviewerID = nil
		if hasReviewer {
			it.ReviewerID = &reviewer.ID
		}
		evs, err := s.moved(ctx, by, p, it, StateInProgress, in.Summary, details)
		if err != nil {
			return nil, err
		}
		if len(deviations) > 0 {
			if err := s.reportDeviations(ctx, by, p, r, it, deviations); err != nil {
				return nil, err
			}
		}
		ev, err := s.itemEvent(by, EventSubmitted, p, it, StateInProgress)
		if err != nil {
			return nil, err
		}
		evs = append(evs, ev)
		ref := Ref(p.Number, it.Number)
		if len(outside) > 0 {
			note := fmt.Sprintf("%s changed files outside its areas (%s): %s. Review whether the change belongs to the item.",
				ref, strings.Join(it.Areas, ", "), strings.Join(limitList(outside, 20), ", "))
			if _, err := s.signal(ctx, by, p, r, &it, SignalScope, "scope:"+it.ID.String()+":"+it.CommitSHA, TargetReviewer, note); err != nil {
				return nil, err
			}
		}
		sup := fmt.Sprintf("%s was submitted for review by @%s. Check its summary", ref, by.Handle)
		if len(deviations) > 0 {
			sup += " and the documenter's deviations"
		}
		sup += " against the plan blocks it cites (work_get " + ref + ", plan_read " + p.Ref() + "): does it deviate from the plan?"
		if err := s.wakeSupervisor(ctx, r, p, s.thread(p, it), sup); err != nil {
			return nil, err
		}
		if hasReviewer {
			return evs, s.requestReview(ctx, by, p, r, it, reviewer)
		}
		return evs, nil
	})
	return it, err
}

// ---- review, test, integration (manual in F2; parts 8, 9, 12 automate) ----

// Verdict is a review or test result.
type Verdict struct {
	Pass     bool
	Findings []Finding
	Note     string
	// Commit is the commit the reviewer looked at (9.1): the verdict is
	// refused when the item has a newer one. An agent's review needs it; a
	// human may leave it empty (the submitted commit).
	Commit string
}

func cleanFindings(in []Finding) ([]Finding, bool) {
	if len(in) > MaxFindings {
		return nil, false
	}
	out := make([]Finding, 0, len(in))
	for _, f := range in {
		f.Severity, f.Reason = strings.ToLower(strings.TrimSpace(f.Severity)), strings.TrimSpace(f.Reason)
		f.File, f.Ref = strings.TrimSpace(f.File), strings.TrimSpace(f.Ref)
		if f.Severity == "" {
			f.Severity = "blocking"
		}
		if (f.Severity != "blocking" && f.Severity != "suggested") || f.Reason == "" || len(f.Reason) > 2000 ||
			len(f.File) > 300 || len(f.Ref) > 100 || f.Line < 0 {
			return nil, false
		}
		out = append(out, f)
	}
	return out, true
}

func blocking(fs []Finding) bool {
	return slices.ContainsFunc(fs, func(f Finding) bool { return f.Severity == "blocking" })
}

// sameCommit: a short id the reviewer gives matches the full submitted one.
func sameCommit(given, have string) bool {
	given = strings.ToLower(strings.TrimSpace(given))
	return commitRe.MatchString(given) && have != "" && (strings.HasPrefix(have, given) || strings.HasPrefix(given, have))
}

// Review records a review of the submitted commit (9.1): a pass sends the
// item to testing (or straight to integration when it has no test step),
// blocking findings send it back to the same worker (4.2). The plan's
// reviewer the item went to, or a human, reviews.
func (s *Service) Review(ctx context.Context, by identity.Actor, id ids.ID, v Verdict) (Item, error) {
	return s.verdict(ctx, by, id, StateReview, v, "reviewer")
}

// Test records a test of the item: a pass sends it to integration.
func (s *Service) Test(ctx context.Context, by identity.Actor, id ids.ID, v Verdict) (Item, error) {
	return s.verdict(ctx, by, id, StateTest, v, "tester")
}

func (s *Service) verdict(ctx context.Context, by identity.Actor, id ids.ID, from string, v Verdict, role string) (Item, error) {
	if err := active(by); err != nil {
		return Item{}, err
	}
	findings, ok := cleanFindings(v.Findings)
	v.Note, v.Commit = strings.TrimSpace(v.Note), strings.ToLower(strings.TrimSpace(v.Commit))
	// Only blocking findings send an item back; a pass carries suggestions only.
	if !ok || len(v.Note) > MaxNote || v.Pass == blocking(findings) {
		return Item{}, ErrInvalid
	}
	it, p, err := s.Get(ctx, by, id)
	if err != nil {
		return Item{}, err
	}
	if it.State != from {
		return Item{}, ErrState
	}
	if it.AssigneeID != nil && *it.AssigneeID == by.ID {
		return Item{}, ErrForbidden // the four-eyes rule (3.3)
	}
	if by.Kind != identity.KindHuman {
		switch {
		case from == StateReview && it.ReviewerID != nil:
			if *it.ReviewerID != by.ID {
				return Item{}, ErrNotReviewer
			}
		case by.AgentRole != role:
			return Item{}, ErrForbidden
		}
		if from == StateReview && v.Commit == "" {
			return Item{}, ErrInvalid
		}
	}
	if v.Commit != "" && !sameCommit(v.Commit, it.CommitSHA) {
		return Item{}, ErrStaleCommit
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Item{}, err
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		it.Findings, it.UpdatedAt = findings, s.Clock.Now()
		details := map[string]any{"pass": v.Pass, "findings": findings, "commit": it.CommitSHA}
		if from == StateReview {
			it.ReviewCommit = it.CommitSHA
			details["round"] = it.Rounds + 1
		}
		var evs []eventlog.Event
		if v.Pass {
			it.State = StateIntegration
			if from == StateReview && !it.SkipTest && it.TestKind != "" {
				it.State = StateTest
			}
			if evs, err = s.moved(ctx, by, p, it, from, v.Note, details); err != nil {
				return nil, err
			}
		} else {
			it.State = StateFix
			it.Rounds++
			if evs, err = s.moved(ctx, by, p, it, from, v.Note, details); err != nil {
				return nil, err
			}
			if err := s.sendBack(ctx, by, p, r, it); err != nil {
				return nil, err
			}
		}
		if from == StateReview {
			typ := EventReviewFailed
			if v.Pass {
				typ = EventReviewPassed
			}
			ev, err := s.itemEvent(by, typ, p, it, from)
			if err != nil {
				return nil, err
			}
			evs = append(evs, ev)
		}
		return evs, nil
	})
	return it, err
}

// sendBack tells the worker what to fix, in the item's thread (the same
// session), and the orchestrator when the round limit is reached (4.3).
func (s *Service) sendBack(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item) error {
	if it.AssigneeID == nil {
		return nil
	}
	w, err := s.Actors.ActorByID(ctx, *it.AssigneeID)
	if err != nil {
		return err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "@%s %s needs fixes (round %d):\n", w.Handle, Ref(p.Number, it.Number), it.Rounds)
	for _, f := range it.Findings {
		loc := f.File
		if f.Line > 0 {
			loc += ":" + strconv.Itoa(f.Line)
		}
		if loc != "" {
			loc = " " + loc
		}
		ref := ""
		if f.Ref != "" {
			ref = " (" + f.Ref + ")"
		}
		fmt.Fprintf(&sb, "- [%s]%s %s%s\n", f.Severity, loc, f.Reason, ref)
	}
	sb.WriteString("Fix the blocking ones on your branch, then work_start and work_submit again.")
	if err := s.post(ctx, r, p, s.thread(p, it), by.ID, w.ID, sb.String()); err != nil {
		return err
	}
	if it.Rounds == MaxFixRounds {
		orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
		if err != nil {
			return err
		}
		body := fmt.Sprintf("@%s %s came back for the %d. time: decide (split it, another worker, or ask a human).",
			orch.Handle, Ref(p.Number, it.Number), it.Rounds)
		return s.post(ctx, r, p, s.thread(p, it), by.ID, orch.ID, body)
	}
	return nil
}

// Integrated records that a human merged the item into the plan branch:
// the manual step when the server cannot integrate (no write token for the
// project's provider, no repository; 9.2). Items waiting for it can start.
func (s *Service) Integrated(ctx context.Context, by identity.Actor, id ids.ID, prURL string) (Item, error) {
	if err := human(by); err != nil {
		return Item{}, err
	}
	prURL = strings.TrimSpace(prURL)
	if len(prURL) > 500 || (prURL != "" && !strings.HasPrefix(prURL, "http://") && !strings.HasPrefix(prURL, "https://")) {
		return Item{}, ErrInvalid
	}
	it, p, err := s.Get(ctx, by, id)
	if err != nil {
		return Item{}, err
	}
	if it.State != StateIntegration {
		return Item{}, ErrState
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Item{}, err
	}
	var all bool
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if prURL != "" {
			it.PRURL = prURL
		}
		var evs []eventlog.Event
		evs, all, err = s.integrated(ctx, by, p, r, &it, "", nil)
		return evs, err
	})
	if err == nil && all {
		s.finalPR(ctx, by, p, it)
	}
	return it, err
}

// integrated moves an item to "Integrált" in the caller's transaction,
// schedules the items that waited for it and tells the orchestrator when
// the plan's last item is in. all reports that every live item is in.
func (s *Service) integrated(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it *Item, note string,
	details map[string]any) (evs []eventlog.Event, all bool, err error) {
	it.State, it.UpdatedAt = StateIntegrated, s.Clock.Now()
	if evs, err = s.moved(ctx, by, p, *it, StateIntegration, note, details); err != nil {
		return nil, false, err
	}
	// A skipped review or test is a fault in the process (11): the plan
	// stops until a human looks at it.
	missing, err := s.missingStep(ctx, *it)
	if err != nil {
		return nil, false, err
	}
	if missing != "" {
		ref := Ref(p.Number, it.Number)
		msg := fmt.Sprintf("%s was integrated without %s: %s is paused until a human checks it and resumes the plan.", ref, missing, p.Ref())
		if err := s.pausePlan(ctx, by, p, r, it, SignalMissingStep, "missing:"+it.ID.String(), msg); err != nil {
			return nil, false, err
		}
		return evs, false, nil
	}
	more, err := s.schedule(ctx, p, r, by)
	if err != nil {
		return nil, false, err
	}
	evs = append(evs, more...)
	items, err := s.Store.ListItems(ctx, it.WorkspaceID, p.ID)
	if err != nil {
		return nil, false, err
	}
	done, live := 0, 0
	for _, x := range items {
		if x.State != StateCancelled {
			live++
			if x.State == StateIntegrated {
				done++
			}
		}
	}
	if live == 0 || done != live {
		return evs, false, nil
	}
	body := fmt.Sprintf("%s: all %d work items are integrated.", p.Ref(), live)
	if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, r.OrchestratorID, body); err != nil {
		return nil, false, err
	}
	return evs, true, nil
}

// Cancel takes an item out (4.2): the orchestrator or a human.
func (s *Service) Cancel(ctx context.Context, by identity.Actor, itemRef string, planID ids.ID, reason string) (Item, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) > MaxNote {
		return Item{}, ErrInvalid
	}
	it, p, err := s.FindItem(ctx, by, itemRef, planID)
	if err != nil {
		return Item{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Item{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Item{}, err
	}
	if it.Done() {
		return Item{}, ErrState
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		from := it.State
		it.State, it.UpdatedAt = StateCancelled, s.Clock.Now()
		evs, err := s.moved(ctx, by, p, it, from, reason, nil)
		if err != nil {
			return nil, err
		}
		if err := s.breakdownChanged(ctx, &r); err != nil {
			return nil, err
		}
		more, err := s.schedule(ctx, p, r, by)
		return append(evs, more...), err
	})
	return it, err
}

// StatusPost is plan_status_post: the orchestrator's status in the plan's
// thread (7.5): after the breakdown, per wave, daily, or when a human is needed.
func (s *Service) StatusPost(ctx context.Context, by identity.Actor, planRef, text string) error {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > MaxNote {
		return ErrInvalid
	}
	p, err := s.Plans.Find(ctx, by, planRef)
	if err != nil {
		return err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return err
	}
	if err := orchestrates(by, r); err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		return nil, s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, text)
	})
}

// WorkContext holds the branch and project context for a work item's thread
// (used by the guard to check out the worker's worktree from the plan branch).
type WorkContext struct {
	Item          Item
	Plan          plans.Plan
	DefaultBranch string
}

// ContextByThread returns the work item and plan branch context for a thread root.
func (s *Service) ContextByThread(ctx context.Context, by identity.Actor, threadRootID ids.ID) (WorkContext, error) {
	if err := active(by); err != nil {
		return WorkContext{}, err
	}
	it, err := s.Store.GetItemByThread(ctx, by.WorkspaceID, threadRootID)
	if errors.Is(err, db.ErrNotFound) {
		return WorkContext{}, ErrNotFound
	}
	if err != nil {
		return WorkContext{}, err
	}
	p, err := s.Plans.Get(ctx, by, it.PlanID)
	if err != nil {
		return WorkContext{}, err
	}
	out := WorkContext{Item: it, Plan: p}
	pid := it.ProjectID
	if pid == nil {
		pid = p.ProjectID
	}
	if pid != nil && s.Projects != nil {
		if pr, err := s.Projects.Get(ctx, by, *pid); err == nil && len(pr.Repos) > 0 {
			out.DefaultBranch = pr.Repos[0].DefaultBranch
		}
	}
	return out, nil
}

// BranchSyncInput reports syncing a plan's gather branch with the default branch.
type BranchSyncInput struct {
	Status        string
	BaseBranch    string
	ConflictFiles []string
	Note          string
}

// BranchSyncResult describes the outcome of a plan branch sync report.
type BranchSyncResult struct {
	PlanID               ids.ID
	PlanBranch           string
	Status               string
	OrchestratorNotified bool
}

// ReportBranchSync records syncing the plan branch with the default branch; on
// conflict it posts to the plan thread and wakes the orchestrator so a conflict
// resolution item can be scheduled (14).
func (s *Service) ReportBranchSync(ctx context.Context, by identity.Actor, planID ids.ID, in BranchSyncInput) (BranchSyncResult, error) {
	if err := active(by); err != nil {
		return BranchSyncResult{}, err
	}
	in.Status = strings.TrimSpace(in.Status)
	in.BaseBranch = strings.TrimSpace(in.BaseBranch)
	in.Note = strings.TrimSpace(in.Note)
	if (in.Status != "synced" && in.Status != "conflict") || len(in.BaseBranch) > 200 || len(in.Note) > MaxNote {
		return BranchSyncResult{}, ErrInvalid
	}
	files, ok := cleanList(in.ConflictFiles, 100, func(s string) (string, bool) {
		return s, len(s) <= 300
	})
	if !ok {
		return BranchSyncResult{}, ErrInvalid
	}
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return BranchSyncResult{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return BranchSyncResult{}, err
	}
	if by.Kind != identity.KindHuman && by.ID != r.OrchestratorID && by.AgentRole != "reviewer" {
		return BranchSyncResult{}, ErrForbidden
	}
	if !p.Running() {
		return BranchSyncResult{}, ErrPlanState
	}
	base := in.BaseBranch
	if base == "" {
		base = "main"
	}
	res := BranchSyncResult{PlanID: p.ID, PlanBranch: p.PlanBranch, Status: in.Status}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		note := in.Note
		if in.Status == "conflict" {
			orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
			if err != nil {
				return nil, err
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "@%s Merge conflict updating plan branch `%s` from `%s`.", orch.Handle, p.PlanBranch, base)
			if len(files) > 0 {
				fmt.Fprintf(&sb, "\nConflicting files: %s", strings.Join(files, ", "))
			}
			if note != "" {
				fmt.Fprintf(&sb, "\n%s", note)
			}
			sb.WriteString("\nPlease create a work item to resolve the conflict.")
			if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, orch.ID, sb.String()); err != nil {
				return nil, err
			}
			res.OrchestratorNotified = true
			if note == "" {
				note = "conflict syncing " + p.PlanBranch + " from " + base
			}
		} else if note == "" {
			note = "synced " + p.PlanBranch + " with " + base
		}
		ev, err := s.runEvent(by, EventBranchSync, p, r, note)
		return []eventlog.Event{ev}, err
	})
	return res, err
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
	if err := s.Store.UpdateItem(ctx, it); err != nil {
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
