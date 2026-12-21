// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package plans

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/delivery"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/wiki"
	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/systext"
)

// Conversation is what plans need from the conversation module: the plan's
// thread and the human message a delete request cites.
type Conversation interface {
	ChannelByID(ctx context.Context, id ids.ID) (conversation.Channel, error)
	CanWrite(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error)
	CanRead(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error)
	MessageByID(ctx context.Context, id ids.ID) (conversation.Message, error)
	PostSystemMessage(ctx context.Context, workspaceID, channelID, threadRootID, authorID ids.ID, body string, fileIDs []ids.ID) (conversation.Message, error)
}

// Actors finds an actor (the architect, the author of a cited message).
type Actors interface {
	ActorByID(ctx context.Context, id ids.ID) (identity.Actor, error)
}

// Projects finds the plan's project by id or name.
type Projects interface {
	Resolve(ctx context.Context, by identity.Actor, nameOrID string) (projects.Project, error)
	// List is the workspace's projects (a new plan's default, Create).
	List(ctx context.Context, by identity.Actor, withArchived bool) ([]projects.Project, error)
}

// Deliveries puts the note that wakes a plan's architect into its inbox: a
// system message wakes nobody by itself.
type Deliveries interface {
	Insert(ctx context.Context, d delivery.Delivery) (bool, error)
}

// Service is the plans use cases. Every actor of the workspace reads
// plans; humans and agents create them; the plan's architect (or a human)
// submits the file's versions and asks for deletes; only a human decides
// a delete and moves the plan to Ready, Paused, Cancelled or back to Draft.
type Service struct {
	Store        Store
	Conversation Conversation
	Actors       Actors
	Projects     Projects
	Deliveries   Deliveries
	Events       eventlog.Store
	Bus          bus.Bus
	Tx           db.TxRunner
	IDs          ids.Generator
	Clock        clock.Clock
}

// CreateInput creates a plan. ThreadRootID, when set, is the existing
// thread the plan grew out of; otherwise a new thread is started. A thread
// holds one plan: when another plan already lives there, the new one gets
// its own thread too, and the old thread gets a pointer to it.
// FromMessageID instead of the channel and thread: the conversation of that
// message (an agent knows the message it answers). Project is a name or id.
type CreateInput struct {
	Title         string
	ChannelID     ids.ID
	ThreadRootID  ids.ID
	FromMessageID ids.ID
	Project       string
	ArchitectID   *ids.ID
}

// Created is a new plan and the first version of its file (the template)
// that the architect commits to the plan branch.
type Created struct {
	Plan Plan
	File string
}

// Create makes a plan with the next number, its thread and the template file.
func (s *Service) Create(ctx context.Context, by identity.Actor, in CreateInput) (Created, error) {
	if err := by.CanWrite(); err != nil {
		return Created{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" || utf8.RuneCountInString(title) > MaxTitle || strings.ContainsAny(title, "\n\r") {
		return Created{}, ErrTitleInvalid
	}
	if in.FromMessageID != ids.Nil {
		m, err := s.Conversation.MessageByID(ctx, in.FromMessageID)
		if err != nil || m.WorkspaceID != by.WorkspaceID {
			return Created{}, ErrThreadInvalid
		}
		in.ChannelID, in.ThreadRootID = m.ChannelID, m.ThreadRootID
		if in.ThreadRootID == ids.Nil {
			in.ThreadRootID = m.ID
		}
	}
	ch, err := s.Conversation.ChannelByID(ctx, in.ChannelID)
	if err != nil || ch.WorkspaceID != by.WorkspaceID {
		return Created{}, ErrChannelNotFound
	}
	if ok, err := s.Conversation.CanWrite(ctx, by, ch.ID); err != nil || !ok {
		return Created{}, ErrForbidden
	}
	if in.ThreadRootID != ids.Nil {
		root, err := s.Conversation.MessageByID(ctx, in.ThreadRootID)
		if err != nil || root.WorkspaceID != by.WorkspaceID || root.ChannelID != ch.ID || root.ThreadRootID != ids.Nil {
			return Created{}, ErrThreadInvalid
		}
	}
	projectID, err := s.createProject(ctx, by, in.Project, ch.ID)
	if err != nil {
		return Created{}, err
	}
	var architect identity.Actor
	if in.ArchitectID != nil {
		a, err := s.Actors.ActorByID(ctx, *in.ArchitectID)
		if err != nil || a.WorkspaceID != by.WorkspaceID || a.Kind != identity.KindAgent || a.ArchivedAt != nil {
			return Created{}, ErrArchitectInvalid
		}
		architect = a
	}
	slug := wiki.Slugify(title)
	if len(slug) > MaxSlug {
		slug = strings.TrimRight(slug[:MaxSlug], "-")
	}
	now := s.Clock.Now()
	var out Created
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		n, err := s.Store.NextNumber(ctx, by.WorkspaceID)
		if err != nil {
			return nil, err
		}
		grewFrom := ids.Nil
		if in.ThreadRootID != ids.Nil {
			taken, err := s.Store.ThreadTaken(ctx, by.WorkspaceID, in.ThreadRootID)
			if err != nil {
				return nil, err
			}
			if taken {
				grewFrom, in.ThreadRootID = in.ThreadRootID, ids.Nil
			}
		}
		p := Plan{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, Number: n, Title: title, Slug: slug, State: StateDraft,
			ProjectID: projectID, ArchitectID: in.ArchitectID, ChannelID: ch.ID, ThreadRootID: in.ThreadRootID,
			FilePath: FilePathFor(n, slug), PlanBranch: BranchFor(n, slug), CreatedBy: by.ID, CreatedAt: now, UpdatedAt: now}
		if p.ThreadRootID == ids.Nil {
			root, err := s.Conversation.PostSystemMessage(ctx, by.WorkspaceID, ch.ID, ids.Nil, by.ID,
				fmt.Sprintf("**%s** · %s\n`%s` · `%s`", p.Ref(), title, p.FilePath, p.PlanBranch), nil)
			if err != nil {
				return nil, err
			}
			p.ThreadRootID = root.ID
			if grewFrom != ids.Nil {
				if _, err := s.Conversation.PostSystemMessage(ctx, by.WorkspaceID, ch.ID, grewFrom, by.ID,
					fmt.Sprintf("**%s** · %s continues in its own thread.", p.Ref(), title), nil); err != nil {
					return nil, err
				}
			}
		}
		if err := s.Store.Insert(ctx, p); err != nil {
			return nil, err
		}
		out = Created{Plan: p, File: s.Template(ctx, p)}
		ev, err := s.event(by, EventCreated, p, Changed{})
		if err != nil {
			return nil, err
		}
		woken, err := s.wakeArchitect(ctx, by, p, architect)
		return append([]eventlog.Event{ev}, woken...), err
	})
	return out, err
}

// createProject is the new plan's project: the one named, else the
// channel's project when the channel has exactly one (live test,
// 2026-12-16: an architect started P-2 without a project, and the server
// had no repository to integrate its items into). Nil when it is not clear.
func (s *Service) createProject(ctx context.Context, by identity.Actor, nameOrID string, channelID ids.ID) (*ids.ID, error) {
	if strings.TrimSpace(nameOrID) != "" {
		pr, err := s.Projects.Resolve(ctx, by, nameOrID)
		if err != nil || pr.ArchivedAt != nil {
			return nil, ErrProjectNotFound
		}
		return &pr.ID, nil
	}
	list, err := s.Projects.List(ctx, by, false)
	if err != nil {
		return nil, err
	}
	var found *ids.ID
	for _, pr := range list {
		if pr.ChannelID == nil || *pr.ChannelID != channelID || pr.ArchivedAt != nil {
			continue
		}
		if found != nil {
			return nil, nil // more than one: the human picks it later
		}
		found = &pr.ID
	}
	return found, nil
}

// SetProject sets the plan's project, whose first repository the server
// integrates the items into (9.2). Humans only. A plan without a project
// gets one in any state but closed and cancelled; a project already set
// changes only before the breakdown, when no item can have reached its
// repository. The same project again changes nothing.
func (s *Service) SetProject(ctx context.Context, by identity.Actor, planID ids.ID, project string) (Plan, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return Plan{}, err
	}
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return Plan{}, err
	}
	pr, err := s.Projects.Resolve(ctx, by, project)
	if err != nil || pr.ArchivedAt != nil {
		return Plan{}, ErrProjectNotFound
	}
	if p.ProjectID != nil && *p.ProjectID == pr.ID {
		return p, nil
	}
	state := p.State
	if state == StatePaused {
		state = p.PausedFrom
	}
	switch {
	case p.State == StateClosed || p.State == StateCancelled:
		return Plan{}, ErrState
	case p.ProjectID != nil && state != StateDraft && state != StateReady:
		return Plan{}, ErrState
	}
	p.ProjectID, p.UpdatedAt = &pr.ID, s.Clock.Now()
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if err := s.Store.SetProject(ctx, p); err != nil {
			return nil, err
		}
		body := fmt.Sprintf("@%s set the project of %s to **%s**.", by.Handle, p.Ref(), pr.Name)
		if _, err := s.Conversation.PostSystemMessage(ctx, p.WorkspaceID, p.ChannelID, p.ThreadRootID, by.ID, body, nil); err != nil {
			return nil, err
		}
		ev, err := s.event(by, EventProjectSet, p, Changed{ProjectID: pr.ID.String()})
		return []eventlog.Event{ev}, err
	})
	return p, err
}

// Template is a fresh template of the plan's file: chapters 1-11 with new
// block ids and titles in the workspace's language, which the architect
// commits to the plan branch.
func (s *Service) Template(ctx context.Context, p Plan) string {
	lang := s.language(ctx, p.WorkspaceID)
	return planfile.Render(planfile.New(p.Ref(), p.Title, func() string { return s.IDs.New().String() },
		func(n int) string { return systext.PlanChapter(lang, n) }))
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

// wakeArchitect tells the architect about a plan a human started for it
// (live test, 2026-12-16: a human started P-1 with an architect and wrote
// in its thread; a human's reply without a mention reaches only the agents
// that wrote in the thread, so the architect never heard of it). A note in
// the plan's thread mentions and wakes it; once it answers there, the
// human's later replies reach it as for any thread. Not for a plan the
// architect started itself, and not when an agent names another agent:
// that would be an agent giving a full-access agent a task, which needs a
// human's approval. Nor when the architect cannot read the channel.
func (s *Service) wakeArchitect(ctx context.Context, by identity.Actor, p Plan, architect identity.Actor) ([]eventlog.Event, error) {
	if s.Deliveries == nil || p.ArchitectID == nil || architect.ID == by.ID || by.Kind != identity.KindHuman {
		return nil, nil
	}
	if ok, err := s.Conversation.CanRead(ctx, architect, p.ChannelID); err != nil || !ok {
		return nil, err
	}
	body := fmt.Sprintf("@%s you are the architect of %s %s, started by @%s. It has no version yet: plan_read(plan=%q) "+
		"gives you the template; commit it as %s on %s, push, then plan_submit. Talk with @%s here, in this thread.",
		architect.Handle, p.Ref(), p.Title, by.Handle, p.Ref(), p.FilePath, p.PlanBranch, by.Handle)
	m, err := s.Conversation.PostSystemMessage(ctx, p.WorkspaceID, p.ChannelID, p.ThreadRootID, by.ID, body, nil)
	if err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	d := delivery.Delivery{
		ID: s.IDs.New(), WorkspaceID: p.WorkspaceID, RecipientID: architect.ID, ItemKind: delivery.ItemMessage, ItemID: m.ID,
		ChannelID: p.ChannelID, FromActorID: by.ID, Flags: delivery.FlagUnread | delivery.FlagMentioned | delivery.FlagWake,
		CreatedAt: now,
	}
	inserted, err := s.Deliveries.Insert(ctx, d)
	if err != nil || !inserted {
		return nil, err
	}
	// The item is written after the note's own event: its event wakes the
	// architect's guard at once (as the work module's notes do).
	ev, err := eventlog.NewEvent(s.IDs.New(), p.WorkspaceID, delivery.EventItemCreated, by.ID, ids.Nil, "delivery", d.ID,
		delivery.ItemCreated{RecipientID: architect.ID.String(), ItemKind: d.ItemKind}, now)
	if err != nil {
		return nil, err
	}
	return []eventlog.Event{ev}, nil
}

// Get returns a plan of the caller's workspace.
func (s *Service) Get(ctx context.Context, by identity.Actor, id ids.ID) (Plan, error) {
	p, err := s.Store.Get(ctx, by.WorkspaceID, id)
	if errors.Is(err, db.ErrNotFound) {
		return Plan{}, ErrNotFound
	}
	return p, err
}

var refRe = regexp.MustCompile(`^(?i)(?:p-?)?([1-9][0-9]{0,6})$`)

// Find returns a plan by its id or its number ("P-12", "12").
func (s *Service) Find(ctx context.Context, by identity.Actor, ref string) (Plan, error) {
	ref = strings.TrimSpace(ref)
	if id, err := ids.Parse(ref); err == nil {
		return s.Get(ctx, by, id)
	}
	m := refRe.FindStringSubmatch(ref)
	if m == nil {
		return Plan{}, ErrNotFound
	}
	n, _ := strconv.Atoi(m[1])
	p, err := s.Store.GetByNumber(ctx, by.WorkspaceID, n)
	if errors.Is(err, db.ErrNotFound) {
		return Plan{}, ErrNotFound
	}
	return p, err
}

// List returns the workspace's plans, newest first.
func (s *Service) List(ctx context.Context, by identity.Actor, state string) ([]Plan, error) {
	return s.Store.List(ctx, by.WorkspaceID, state, ListLimit)
}

// mayWrite: the plan's architect, or any human.
func mayWrite(by identity.Actor, p Plan) error {
	if err := by.CanWrite(); err != nil {
		return err
	}
	if by.Kind == identity.KindHuman || (p.ArchitectID != nil && *p.ArchitectID == by.ID) {
		return nil
	}
	return ErrForbidden
}

var commitRe = regexp.MustCompile(`^([0-9a-f]{7,64})?$`)

// Submitted is the outcome of a submitted file version.
type Submitted struct {
	Revision Revision
	// Duplicate: the same commit and content as the last revision; nothing new was stored.
	Duplicate bool
}

// Submit stores a version of the plan file (pushed at commit), checked
// against the last valid revision: its structure, the append-only rule and,
// after Ready, the frozen chapters (5.1-5.5). An invalid version is stored
// too (the UI shows it in red) but the plan keeps reading the last valid one.
func (s *Service) Submit(ctx context.Context, by identity.Actor, planID ids.ID, commit, content string) (Submitted, error) {
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return Submitted{}, err
	}
	if err := mayWrite(by, p); err != nil {
		return Submitted{}, err
	}
	if p.State == StateCancelled {
		return Submitted{}, ErrState
	}
	commit = strings.ToLower(strings.TrimSpace(commit))
	if content == "" || len(content) > MaxContent || !commitRe.MatchString(commit) || !utf8.ValidString(content) {
		return Submitted{}, ErrContentInvalid
	}
	var out Submitted
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		last, err := s.Store.LatestRevision(ctx, p.WorkspaceID, p.ID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		if err == nil && last.Content == content && last.CommitSHA == commit {
			out = Submitted{Revision: last, Duplicate: true}
			return nil, nil
		}
		next, probs := planfile.Parse(content)
		if want := "# " + p.Ref() + ":"; !strings.HasPrefix(next.Header, want) {
			probs = append(probs, planfile.Problem{Line: 1, Code: planfile.CodeSyntax, Text: "the file must start with the title line " + want + " <title>"})
		}
		lastValid, err := s.Store.LatestValidRevision(ctx, p.WorkspaceID, p.ID)
		switch {
		case err == nil:
			prev, _ := planfile.Parse(lastValid.Content)
			rules, err := s.rules(ctx, p)
			if err != nil {
				return nil, err
			}
			probs = append(probs, planfile.Check(prev, next, rules)...)
		case !errors.Is(err, db.ErrNotFound):
			return nil, err
		}
		r := Revision{ID: s.IDs.New(), WorkspaceID: p.WorkspaceID, PlanID: p.ID, Revision: last.Revision + 1, CommitSHA: commit,
			Content: content, Valid: len(probs) == 0, Problems: probs, SubmittedBy: by.ID, CreatedAt: s.Clock.Now()}
		if r.Problems == nil {
			r.Problems = []planfile.Problem{}
		}
		if err := s.Store.InsertRevision(ctx, r); err != nil {
			return nil, err
		}
		out = Submitted{Revision: r}
		valid := r.Valid
		ev, err := s.event(by, EventRevisionSubmitted, p, Changed{Revision: r.Revision, Valid: &valid, Problems: len(probs)})
		return []eventlog.Event{ev}, err
	})
	return out, err
}

// rules are the server-side facts of the append-only check: the frozen
// chapters and the approved delete requests. Supersedes after Ready need an
// approval that comes with the orchestrator's part (5.5); until then none
// is valid.
func (s *Service) rules(ctx context.Context, p Plan) (planfile.Rules, error) {
	reqs, err := s.Store.ListDeleteRequests(ctx, p.WorkspaceID, p.ID)
	if err != nil {
		return planfile.Rules{}, err
	}
	r := planfile.Rules{Frozen: p.Frozen(), Approved: map[string][]string{}, Approvals: map[string]bool{}}
	for _, q := range reqs {
		if q.State == RequestApproved {
			r.Approved[q.ID.String()] = q.BlockIDs
		}
	}
	return r, nil
}

// Doc is a revision of the plan, parsed.
type Doc struct {
	Plan     Plan
	Revision Revision
	Doc      planfile.Doc
}

// Read returns the last valid revision of the plan, parsed.
func (s *Service) Read(ctx context.Context, by identity.Actor, planID ids.ID) (Doc, error) {
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return Doc{}, err
	}
	r, err := s.Store.LatestValidRevision(ctx, p.WorkspaceID, p.ID)
	if errors.Is(err, db.ErrNotFound) {
		return Doc{Plan: p}, ErrNoValidRevision
	}
	if err != nil {
		return Doc{}, err
	}
	d, _ := planfile.Parse(r.Content)
	return Doc{Plan: p, Revision: r, Doc: d}, nil
}

// Revision returns one revision of the plan.
func (s *Service) Revision(ctx context.Context, by identity.Actor, planID ids.ID, revision int) (Revision, error) {
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return Revision{}, err
	}
	r, err := s.Store.GetRevision(ctx, p.WorkspaceID, p.ID, revision)
	if errors.Is(err, db.ErrNotFound) {
		return Revision{}, ErrRevisionNotFound
	}
	return r, err
}

// Revisions lists the plan's revisions, newest first, without content.
func (s *Service) Revisions(ctx context.Context, by identity.Actor, planID ids.ID) ([]Revision, error) {
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return nil, err
	}
	return s.Store.ListRevisions(ctx, p.WorkspaceID, p.ID, RevisionLimit)
}

// ChangesSince lists what changed in the last valid revision since the
// given revision ("what changed since yesterday", 5.3).
func (s *Service) ChangesSince(ctx context.Context, by identity.Actor, planID ids.ID, since int) (Doc, []Change, error) {
	d, err := s.Read(ctx, by, planID)
	if err != nil {
		return d, nil, err
	}
	if since >= d.Revision.Revision {
		return d, []Change{}, nil
	}
	var prev planfile.Doc
	if since > 0 {
		r, err := s.Store.GetRevision(ctx, d.Plan.WorkspaceID, d.Plan.ID, since)
		if errors.Is(err, db.ErrNotFound) {
			return d, nil, ErrRevisionNotFound
		}
		if err != nil {
			return d, nil, err
		}
		prev, _ = planfile.Parse(r.Content)
	}
	return d, Changes(prev, d.Doc), nil
}

// DeleteInput asks for deleting blocks; MessageID is the human's message in
// the plan's thread that asked for it.
type DeleteInput struct {
	BlockIDs  []string
	Reason    string
	MessageID ids.ID
}

// RequestDelete asks a human to delete blocks (5.4). An agent cannot ask on
// its own: the cited message must be a human's, in the plan's thread.
func (s *Service) RequestDelete(ctx context.Context, by identity.Actor, planID ids.ID, in DeleteInput) (DeleteRequest, error) {
	d, err := s.Read(ctx, by, planID)
	if err != nil {
		return DeleteRequest{}, err
	}
	p := d.Plan
	if err := mayWrite(by, p); err != nil {
		return DeleteRequest{}, err
	}
	if p.State == StateCancelled {
		return DeleteRequest{}, ErrState
	}
	reason := strings.TrimSpace(in.Reason)
	blocks := []string{}
	for _, ref := range in.BlockIDs {
		b, ok := d.Doc.Find(ref)
		if !ok || b.Kind == planfile.KindChapter || b.Deleted != "" {
			return DeleteRequest{}, ErrDeleteInvalid
		}
		if !slices.Contains(blocks, b.ID) {
			blocks = append(blocks, b.ID)
		}
	}
	if len(blocks) == 0 || len(blocks) > MaxDelete || reason == "" || utf8.RuneCountInString(reason) > MaxReason {
		return DeleteRequest{}, ErrDeleteInvalid
	}
	m, err := s.Conversation.MessageByID(ctx, in.MessageID)
	if err != nil || m.WorkspaceID != p.WorkspaceID || (m.ID != p.ThreadRootID && m.ThreadRootID != p.ThreadRootID) {
		return DeleteRequest{}, ErrDeleteMessage
	}
	author, err := s.Actors.ActorByID(ctx, m.AuthorID)
	if err != nil || author.Kind != identity.KindHuman || m.Kind == "system" {
		return DeleteRequest{}, ErrDeleteMessage
	}
	r := DeleteRequest{ID: s.IDs.New(), WorkspaceID: p.WorkspaceID, PlanID: p.ID, BlockIDs: blocks, Reason: reason,
		RequestMessageID: m.ID, RequestedBy: by.ID, State: RequestPending, CreatedAt: s.Clock.Now()}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if err := s.Store.InsertDeleteRequest(ctx, r); err != nil {
			return nil, err
		}
		ev, err := s.event(by, EventDeleteRequested, p, Changed{RequestID: r.ID.String()})
		return []eventlog.Event{ev}, err
	})
	return r, err
}

// Decisions on a delete request.
const (
	DecisionApprove = "approve"
	DecisionReject  = "reject"
)

// DecideDelete approves or rejects a pending delete request; only a human,
// once. On approval the request's id is the deleted= mark the architect
// writes on the listed blocks.
func (s *Service) DecideDelete(ctx context.Context, by identity.Actor, planID, requestID ids.ID, decision string) (DeleteRequest, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return DeleteRequest{}, err
	}
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return DeleteRequest{}, err
	}
	state := map[string]string{DecisionApprove: RequestApproved, DecisionReject: RequestRejected}[decision]
	if state == "" {
		return DeleteRequest{}, ErrDecision
	}
	var out DeleteRequest
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		r, err := s.Store.GetDeleteRequest(ctx, p.WorkspaceID, requestID)
		if errors.Is(err, db.ErrNotFound) || (err == nil && r.PlanID != p.ID) {
			return nil, ErrRequestNotFound
		}
		if err != nil {
			return nil, err
		}
		if r.State != RequestPending {
			return nil, ErrDecided
		}
		now := s.Clock.Now()
		r.State, r.DecidedBy, r.DecidedAt = state, &by.ID, &now
		if err := s.Store.DecideDeleteRequest(ctx, r); errors.Is(err, db.ErrConflict) {
			return nil, ErrDecided
		} else if err != nil {
			return nil, err
		}
		out = r
		ev, err := s.event(by, EventDeleteDecided, p, Changed{RequestID: r.ID.String(), Decision: decision})
		return []eventlog.Event{ev}, err
	})
	return out, err
}

// DeleteRequests lists the plan's delete requests.
func (s *Service) DeleteRequests(ctx context.Context, by identity.Actor, planID ids.ID) ([]DeleteRequest, error) {
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return nil, err
	}
	return s.Store.ListDeleteRequests(ctx, p.WorkspaceID, p.ID)
}

// PendingDeleteRequests lists the workspace's undecided delete requests,
// every plan's, oldest first: one read for the attention list (12.4).
func (s *Service) PendingDeleteRequests(ctx context.Context, by identity.Actor) ([]DeleteRequest, error) {
	return s.Store.ListPendingDeleteRequests(ctx, by.WorkspaceID)
}

// Readiness lists why a plan cannot be Ready yet (4.1): chapters 1-6 of the
// last valid revision filled, the last submitted revision valid, no pending
// delete request. Empty means it can.
func (s *Service) Readiness(ctx context.Context, p Plan) ([]string, error) {
	var why []string
	last, err := s.Store.LatestRevision(ctx, p.WorkspaceID, p.ID)
	if errors.Is(err, db.ErrNotFound) {
		return []string{"no version of the plan file was submitted yet"}, nil
	}
	if err != nil {
		return nil, err
	}
	if !last.Valid {
		why = append(why, fmt.Sprintf("revision %d breaks the plan's rules; submit a fixed version", last.Revision))
	}
	if r, err := s.Store.LatestValidRevision(ctx, p.WorkspaceID, p.ID); err == nil {
		d, _ := planfile.Parse(r.Content)
		lang := s.language(ctx, p.WorkspaceID)
		for _, c := range planfile.Template[:planfile.ReadyMaxChapter] {
			if d.Empty(c.N) {
				why = append(why, fmt.Sprintf("chapter %d (%s) is empty", c.N, systext.PlanChapter(lang, c.N)))
			}
		}
	} else if !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	reqs, err := s.Store.ListDeleteRequests(ctx, p.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	for _, q := range reqs {
		if q.State == RequestPending {
			why = append(why, "a delete request is waiting for a decision")
			break
		}
	}
	return why, nil
}

// NotReady carries the reasons a plan cannot be Ready.
type NotReady struct{ Reasons []string }

func (e *NotReady) Error() string { return ErrNotReady.Error() + ": " + strings.Join(e.Reasons, "; ") }
func (e *NotReady) Unwrap() error { return ErrNotReady }

// ProposeReady: the architect says the plan is complete; a human decides.
func (s *Service) ProposeReady(ctx context.Context, by identity.Actor, planID ids.ID) (Plan, error) {
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return Plan{}, err
	}
	if err := mayWrite(by, p); err != nil {
		return Plan{}, err
	}
	if p.State != StateDraft {
		return Plan{}, ErrState
	}
	why, err := s.Readiness(ctx, p)
	if err != nil {
		return Plan{}, err
	}
	if len(why) > 0 {
		return Plan{}, &NotReady{Reasons: why}
	}
	now := s.Clock.Now()
	p.ReadyProposedAt, p.UpdatedAt = &now, now
	return p, s.save(ctx, by, EventReadyProposed, p)
}

// Ready is the human's "Mehet" (4.1): chapters 1-8 freeze. The rest of the
// "Mehet" dialog (orchestrator, workers, budget) comes with part 5.
func (s *Service) Ready(ctx context.Context, by identity.Actor, planID ids.ID) (Plan, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return Plan{}, err
	}
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return Plan{}, err
	}
	if p.State != StateDraft {
		return Plan{}, ErrState
	}
	why, err := s.Readiness(ctx, p)
	if err != nil {
		return Plan{}, err
	}
	if len(why) > 0 {
		return Plan{}, &NotReady{Reasons: why}
	}
	now := s.Clock.Now()
	p.State, p.ReadyAt, p.ReadyBy, p.UpdatedAt = StateReady, &now, &by.ID, now
	return p, s.save(ctx, by, EventReady, p)
}

// Pause, Resume, Cancel and BackToDraft are the human's state changes.
func (s *Service) Pause(ctx context.Context, by identity.Actor, planID ids.ID) (Plan, error) {
	return s.move(ctx, by, planID, func(p *Plan) bool {
		if p.State == StatePaused || p.State == StateCancelled || p.State == StateClosed {
			return false
		}
		p.PausedFrom, p.State = p.State, StatePaused
		return true
	})
}

// Resume returns a paused plan to the state it was paused in.
func (s *Service) Resume(ctx context.Context, by identity.Actor, planID ids.ID) (Plan, error) {
	return s.move(ctx, by, planID, func(p *Plan) bool {
		if p.State != StatePaused {
			return false
		}
		p.State, p.PausedFrom = p.PausedFrom, ""
		return true
	})
}

// Cancel stops the plan for good; its file and branches stay.
func (s *Service) Cancel(ctx context.Context, by identity.Actor, planID ids.ID) (Plan, error) {
	return s.move(ctx, by, planID, func(p *Plan) bool {
		if p.State == StateCancelled || p.State == StateClosed {
			return false
		}
		p.State, p.PausedFrom = StateCancelled, ""
		return true
	})
}

// BackToDraft reopens a Ready plan for larger changes (4.1).
func (s *Service) BackToDraft(ctx context.Context, by identity.Actor, planID ids.ID) (Plan, error) {
	return s.move(ctx, by, planID, func(p *Plan) bool {
		if !p.Frozen() || p.State == StateClosed {
			return false
		}
		p.State, p.PausedFrom, p.ReadyAt, p.ReadyBy, p.ReadyProposedAt = StateDraft, "", nil, nil, nil
		p.PlanBranch = BranchFor(p.Number, p.Slug)
		return true
	})
}

// Advance moves a plan from one state to another for the work module
// (Ready -> breakdown -> in progress, 4.1) and for the budget's pause; the
// caller has checked who may do it. A paused plan moves only its
// PausedFrom state, so it resumes where the work got to.
func (s *Service) Advance(ctx context.Context, by identity.Actor, planID ids.ID, from, to string) (Plan, error) {
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return Plan{}, err
	}
	switch {
	case p.State == from && to == StatePaused:
		p.PausedFrom, p.State = p.State, StatePaused
	case p.State == from:
		p.State = to
	case p.State == StatePaused && p.PausedFrom == from && to != StatePaused:
		p.PausedFrom = to
	default:
		return Plan{}, ErrState
	}
	if to == StateBreakdown {
		p.PlanBranch = GatherBranchFor(p.Number, p.Slug)
	}
	p.UpdatedAt = s.Clock.Now()
	return p, s.save(ctx, by, EventStateChanged, p)
}

func (s *Service) move(ctx context.Context, by identity.Actor, planID ids.ID, f func(p *Plan) bool) (Plan, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return Plan{}, err
	}
	p, err := s.Get(ctx, by, planID)
	if err != nil {
		return Plan{}, err
	}
	if !f(&p) {
		return Plan{}, ErrState
	}
	p.UpdatedAt = s.Clock.Now()
	return p, s.save(ctx, by, EventStateChanged, p)
}

func (s *Service) save(ctx context.Context, by identity.Actor, typ string, p Plan) error {
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if err := s.Store.UpdateState(ctx, p); err != nil {
			return nil, err
		}
		ev, err := s.event(by, typ, p, Changed{})
		return []eventlog.Event{ev}, err
	})
}

func (s *Service) event(by identity.Actor, typ string, p Plan, c Changed) (eventlog.Event, error) {
	c.PlanID, c.Number, c.Title, c.State = p.ID.String(), p.Number, p.Title, p.State
	return eventlog.NewEvent(s.IDs.New(), p.WorkspaceID, typ, by.ID, p.ChannelID, "plan", p.ID, c, s.Clock.Now())
}

// inTx runs write in a transaction and appends the events it returns in
// the same transaction (the outbox), then wakes the listeners.
func (s *Service) inTx(ctx context.Context, write func(ctx context.Context) ([]eventlog.Event, error)) error {
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		evs, err := write(ctx)
		if err != nil || s.Events == nil {
			return err
		}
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
