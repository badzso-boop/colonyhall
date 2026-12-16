// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/delivery"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/modules/runs"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// The supervisor watches the process, not the code (docs/27 11). The
// server computes the rule-based signals itself, without an agent: a
// stalled item, failed runs in a row, rules changed under a running item,
// a missing review or test step, files outside an item's areas, chatter in
// an item's thread, the plan's run budget, a worker's machine offline
// (offline.go). An optional supervisor agent
// (named at "Mehet") is woken for what needs judgement (a submit against
// the plan's blocks, a breakdown against the non-goals) and acts with
// supervisor_flag and plan_pause. Each signal is kept once (its dedupe
// key); an orchestrator's or reviewer's signal is a message in the item's
// thread that wakes them, a human's is collected into at most one combined
// notice per plan and SupervisorDigest. The server and the supervisor may
// pause a plan; only a human resumes it.

// SupervisionInterval is how often the supervision loop runs.
const SupervisionInterval = time.Minute

// SupervisionBatch bounds one round's items and runs.
const SupervisionBatch = 500

// ErrNotSupervisor: only the plan's supervisor agent may do this.
var ErrNotSupervisor = errors.New("only the plan's supervisor may do this")

// SupervisionLoop runs SuperviseDue every interval until ctx ends. ctx must
// be in system mode: the loop reads every workspace's items and narrows to
// the item's workspace for the work itself.
func (s *Service) SupervisionLoop(ctx context.Context, interval time.Duration, logf func(msg string, args ...any)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n, err := s.SuperviseDue(ctx, logf); err != nil && ctx.Err() == nil {
			logf("work: supervision round failed", "err", err)
		} else if n > 0 {
			logf("work: supervisor signals", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SuperviseDue checks the watched items for stalls and changed rules and
// sends the humans' combined notices that are due. It returns how many new
// signals and notices it made. One item's error is logged and retried next
// round.
func (s *Service) SuperviseDue(ctx context.Context, logf func(msg string, args ...any)) (int, error) {
	items, err := s.Store.Watched(ctx, SupervisionBatch)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, it := range items {
		made, err := s.superviseItem(db.WithWorkspace(ctx, it.WorkspaceID), it)
		if err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			logf("work: supervision step failed", "item_id", it.ID.String(), "err", err)
			continue
		}
		n += made
	}
	runs, err := s.Store.DigestDue(ctx, s.Clock.Now().Add(-SupervisorDigest), SupervisionBatch)
	if err != nil {
		return n, err
	}
	for _, r := range runs {
		sent, err := s.digest(db.WithWorkspace(ctx, r.WorkspaceID), r)
		if err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			logf("work: supervisor notice failed", "plan_id", r.PlanID.String(), "err", err)
			continue
		}
		if sent {
			n++
		}
	}
	return n, nil
}

// stallAfter is how long an item may stay unmoved (4.3).
func (c SupervisorSettings) stallAfter(size string) time.Duration {
	if size == SizeS {
		return c.StallAfterS
	}
	return c.StallAfterM
}

// supervisor is the workspace's supervisor settings, the defaults when it
// has none (or they cannot be read).
func (s *Service) supervisor(ctx context.Context, ws ids.ID) SupervisorSettings {
	b, err := s.getWorkspaceBudget(ctx, ws)
	if err != nil {
		return DefaultSupervisor()
	}
	return b.Supervisor.orDefault()
}

// QuestionTimeout is how long a plan question waits for the orchestrator's
// answer in the workspace before it goes to humans (7.4/6, 13.15); the
// question module asks it.
func (s *Service) QuestionTimeout(ctx context.Context, ws ids.ID) time.Duration {
	return s.supervisor(ctx, ws).QuestionTimeout
}

// superviseItem checks one watched item of a running plan.
func (s *Service) superviseItem(ctx context.Context, it Item) (int, error) {
	r, err := s.Store.GetRun(ctx, it.WorkspaceID, it.PlanID)
	if err != nil {
		return 0, err
	}
	by := identity.Actor{ID: r.ApprovedBy, WorkspaceID: r.WorkspaceID, Kind: identity.KindHuman}
	p, err := s.Plans.Get(ctx, by, it.PlanID)
	if err != nil || !p.Running() {
		return 0, err
	}
	handed, made, err := s.superviseOffline(ctx, by, p, r, it)
	if err != nil || handed {
		return made, err
	}
	ref := Ref(p.Number, it.Number)
	type found struct{ kind, key, note string }
	var list []found
	now := s.Clock.Now()
	if idle := now.Sub(it.UpdatedAt); idle >= s.supervisor(ctx, it.WorkspaceID).stallAfter(it.Size) {
		who := ""
		if it.AssigneeID != nil {
			if a, err := s.Actors.ActorByID(ctx, *it.AssigneeID); err == nil {
				who = ", @" + a.Handle
			}
		}
		list = append(list, found{SignalStall, fmt.Sprintf("stall:%s:%d", it.ID, it.UpdatedAt.Unix()),
			fmt.Sprintf("%s has not moved for %s (state %s%s, size %s). Restart or reassign it.",
				ref, idle.Truncate(time.Minute), it.State, who, it.Size)})
	}
	if it.ProjectID != nil && it.RulesVersion != nil && s.Projects != nil {
		v, err := s.Projects.Rules(ctx, by, *it.ProjectID, 0, nil)
		if err != nil && !errors.Is(err, projects.ErrVersionNotFound) && !errors.Is(err, projects.ErrNotFound) {
			return 0, err
		}
		if err == nil && v.Version > *it.RulesVersion {
			list = append(list, found{SignalRulesChanged, fmt.Sprintf("rules:%s:%d", it.ID, v.Version),
				fmt.Sprintf("The project rules changed under %s: it runs on version %d, version %d is in force. "+
					"Decide whether the worker should follow the new rules.", ref, *it.RulesVersion, v.Version)})
		}
	}
	for _, f := range list {
		var ok bool
		err := s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
			var err error
			ok, err = s.signal(ctx, by, p, r, &it, f.kind, f.key, TargetOrchestrator, f.note)
			return nil, err
		})
		if err != nil {
			return made, err
		}
		if ok {
			made++
		}
	}
	return made, nil
}

// signal keeps a signal and delivers it: an orchestrator's or reviewer's is
// a message in the item's thread (the plan's without an item) that wakes
// them; a human's waits for the combined notice. It must run in inTx.
// false: the plan already had it.
func (s *Service) signal(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it *Item, kind, key, target, note string) (bool, error) {
	sg := Signal{ID: s.IDs.New(), WorkspaceID: r.WorkspaceID, PlanID: p.ID, Kind: kind, DedupeKey: key, Target: target,
		Note: clip(note, MaxNote), ActorID: by.ID, CreatedAt: s.Clock.Now()}
	if it != nil {
		sg.ItemID = &it.ID
	}
	ok, err := s.Store.InsertSignal(ctx, sg)
	if err != nil || !ok || target == TargetHuman {
		return ok, err
	}
	thread := p.ThreadRootID
	if it != nil {
		thread = s.thread(p, *it)
	}
	to := []ids.ID{r.OrchestratorID}
	if target == TargetReviewer && it != nil && it.ReviewerID != nil && *it.ReviewerID != r.OrchestratorID {
		to = append([]ids.ID{*it.ReviewerID}, to...)
	}
	if target == TargetWorker && it != nil && it.AssigneeID != nil {
		to = []ids.ID{*it.AssigneeID}
	}
	names, err := s.handles(ctx, to)
	if err != nil {
		return false, err
	}
	body := fmt.Sprintf("%s Supervisor (%s): %s", strings.Join(names, " "), kind, sg.Note)
	author := r.ApprovedBy // the server's own signals: on the "Mehet" of this human
	if r.IsSupervisor(by.ID) {
		author = by.ID
	}
	m, err := s.Conversation.PostSystemMessage(ctx, r.WorkspaceID, p.ChannelID, thread, author, body, nil)
	if err != nil {
		return false, err
	}
	for _, id := range to {
		if id == author {
			continue
		}
		if err := s.wake(ctx, r, m, author, id); err != nil {
			return false, err
		}
	}
	return true, nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}

// digest sends the human who said "Mehet" one combined notice of the
// plan's signals since the last one (11, supervisor_digest).
func (s *Service) digest(ctx context.Context, r Run) (bool, error) {
	by := identity.Actor{ID: r.ApprovedBy, WorkspaceID: r.WorkspaceID, Kind: identity.KindHuman}
	p, err := s.Plans.Get(ctx, by, r.PlanID)
	if err != nil {
		return false, err
	}
	sigs, err := s.Store.ListSignals(ctx, r.WorkspaceID, r.PlanID)
	if err != nil {
		return false, err
	}
	var pending []Signal
	for _, sg := range sigs {
		if sg.Target == TargetHuman && (r.DigestAt == nil || sg.CreatedAt.After(*r.DigestAt)) {
			pending = append(pending, sg)
		}
	}
	if len(pending) == 0 {
		return false, nil
	}
	human, err := s.Actors.ActorByID(ctx, r.ApprovedBy)
	if err != nil {
		return false, err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "@%s Supervisor: %d signal(s) on %s that need a human", human.Handle, len(pending), p.Ref())
	if p.State == plans.StatePaused {
		sb.WriteString(" (the plan is paused; only a human resumes it)")
	}
	sb.WriteString(":\n")
	for _, sg := range pending {
		fmt.Fprintf(&sb, "- [%s] %s\n", sg.Kind, sg.Note)
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		m, err := s.Conversation.PostSystemMessage(ctx, r.WorkspaceID, p.ChannelID, p.ThreadRootID, r.ApprovedBy,
			clip(sb.String(), maxFrame), nil)
		if err != nil {
			return nil, err
		}
		if err := s.notify(ctx, r, m, r.ApprovedBy); err != nil {
			return nil, err
		}
		now := s.Clock.Now()
		r.DigestAt, r.UpdatedAt = &now, now
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventSupervisor, p, r, fmt.Sprintf("%d signal(s)", len(pending)))
		return []eventlog.Event{ev}, err
	})
	return err == nil, err
}

// notify puts a message into a human's inbox as a mention (no guard to
// wake: a human reads it in the app).
func (s *Service) notify(ctx context.Context, r Run, m conversation.Message, to ids.ID) error {
	if s.Deliveries == nil {
		return nil
	}
	d := delivery.Delivery{
		ID: s.IDs.New(), WorkspaceID: r.WorkspaceID, RecipientID: to, ItemKind: delivery.ItemMessage, ItemID: m.ID,
		ChannelID: m.ChannelID, FromActorID: r.OrchestratorID, Flags: delivery.FlagUnread | delivery.FlagMentioned,
		CreatedAt: s.Clock.Now(),
	}
	inserted, err := s.Deliveries.Insert(ctx, d)
	if err != nil || !inserted {
		return err
	}
	ev, err := eventlog.NewEvent(s.IDs.New(), r.WorkspaceID, delivery.EventItemCreated, r.OrchestratorID, ids.Nil, "delivery", d.ID,
		delivery.ItemCreated{RecipientID: to.String(), ItemKind: d.ItemKind}, s.Clock.Now())
	if err != nil {
		return err
	}
	if out, ok := ctx.Value(pendingKey{}).(*[]eventlog.Event); ok {
		*out = append(*out, ev)
	}
	return nil
}

// pausePlan pauses a running plan for the server or the supervisor and
// keeps the reason as a human's signal. It must run in inTx.
func (s *Service) pausePlan(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it *Item, kind, key, note string) error {
	if p.Running() {
		if _, err := s.Plans.Advance(ctx, by, p.ID, p.State, plans.StatePaused); err != nil {
			return err
		}
	}
	_, err := s.signal(ctx, by, p, r, it, kind, key, TargetHuman, note)
	return err
}

// missingStep reports a step an item skipped on its way to integration
// (11, "Hiányzó lépés"); "" when none.
func (s *Service) missingStep(ctx context.Context, it Item) (string, error) {
	evs, err := s.Store.ListEvents(ctx, it.WorkspaceID, it.ID)
	if err != nil {
		return "", err
	}
	return MissingStep(it, evs), nil
}

// MissingStep reads an item's log: its last move into integration must
// come from the test step when a test was due, else from review; anything
// else (or no such move) skipped a step.
func MissingStep(it Item, evs []Event) string {
	testDue := !it.SkipTest && it.TestKind != ""
	for i := len(evs) - 1; i >= 0; i-- {
		e := evs[i]
		if e.Kind != KindState || e.ToState != StateIntegration {
			continue
		}
		switch {
		case e.FromState == StateTest:
			return ""
		case e.FromState == StateReview && !testDue:
			return ""
		case e.FromState == StateReview:
			return "its test (" + it.TestKind + ")"
		default:
			return "its review"
		}
	}
	return "its review"
}

// ---- the supervisor agent's tools ----

// supervisorRun returns the plan and run of a plan the caller supervises.
func (s *Service) supervisorRun(ctx context.Context, by identity.Actor, planRef string) (plans.Plan, Run, error) {
	if err := by.CanWrite(); err != nil {
		return plans.Plan{}, Run{}, err
	}
	p, err := s.Plans.Find(ctx, by, planRef)
	if err != nil {
		return plans.Plan{}, Run{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return plans.Plan{}, Run{}, err
	}
	if !r.IsSupervisor(by.ID) {
		return plans.Plan{}, Run{}, ErrNotSupervisor
	}
	return p, r, nil
}

// PausePlan is plan_pause: the supervisor stops new work on a running plan;
// the running items finish, only a human resumes it.
func (s *Service) PausePlan(ctx context.Context, by identity.Actor, planRef, reason string) (plans.Plan, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > MaxNote {
		return plans.Plan{}, ErrInvalid
	}
	p, r, err := s.supervisorRun(ctx, by, planRef)
	if err != nil {
		return plans.Plan{}, err
	}
	if !p.Running() {
		return plans.Plan{}, ErrPlanState
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		note := fmt.Sprintf("@%s paused %s: %s", by.Handle, p.Ref(), reason)
		if err := s.pausePlan(ctx, by, p, r, nil, SignalPaused, "paused:"+s.IDs.New().String(), note); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventSupervisor, p, r, note)
		return []eventlog.Event{ev}, err
	})
	if err != nil {
		return plans.Plan{}, err
	}
	return s.Plans.Get(ctx, by, p.ID)
}

// FlagInput is supervisor_flag.
type FlagInput struct {
	Plan   string
	Item   string // optional: "P-12/3" or the item's number
	Target string // orchestrator | human | reviewer
	Text   string
}

// Flag is supervisor_flag: the supervisor's finding that needs judgement
// (a deviation from the plan, a non-goal, contradicting answers) goes to the
// orchestrator, the item's reviewer or (in the combined notice) a human.
func (s *Service) Flag(ctx context.Context, by identity.Actor, in FlagInput) (Signal, error) {
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" || len(in.Text) > MaxNote ||
		!slices.Contains([]string{TargetOrchestrator, TargetHuman, TargetReviewer}, in.Target) {
		return Signal{}, ErrInvalid
	}
	p, r, err := s.supervisorRun(ctx, by, in.Plan)
	if err != nil {
		return Signal{}, err
	}
	var it *Item
	if strings.TrimSpace(in.Item) != "" {
		x, _, err := s.FindItem(ctx, by, in.Item, p.ID)
		if err != nil {
			return Signal{}, err
		}
		it = &x
	}
	if in.Target == TargetReviewer && it == nil {
		return Signal{}, ErrInvalid
	}
	key := "flag:" + s.IDs.New().String()
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if _, err := s.signal(ctx, by, p, r, it, SignalFlag, key, in.Target, in.Text); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventSupervisor, p, r, in.Text)
		return []eventlog.Event{ev}, err
	})
	if err != nil {
		return Signal{}, err
	}
	sigs, err := s.Store.ListSignals(ctx, by.WorkspaceID, p.ID)
	if err != nil {
		return Signal{}, err
	}
	for _, sg := range sigs {
		if sg.DedupeKey == key {
			return sg, nil
		}
	}
	return Signal{}, ErrNotFound
}

// Signals lists a plan's supervisor signals, the oldest first.
func (s *Service) Signals(ctx context.Context, by identity.Actor, planID ids.ID) ([]Signal, error) {
	if _, err := s.GetRun(ctx, by, planID); err != nil {
		return nil, err
	}
	return s.Store.ListSignals(ctx, by.WorkspaceID, planID)
}

// wakeSupervisor asks the plan's supervisor agent to judge a submit or a
// breakdown against the plan (11, the LLM part). Without one these stay
// with the orchestrator. It must run in inTx.
func (s *Service) wakeSupervisor(ctx context.Context, r Run, p plans.Plan, thread ids.ID, body string) error {
	if r.SupervisorID == nil {
		return nil
	}
	sup, err := s.Actors.ActorByID(ctx, *r.SupervisorID)
	if err != nil {
		return err
	}
	return s.post(ctx, r, p, thread, r.ApprovedBy, sup.ID, "@"+sup.Handle+" "+body+
		"\nIf something is wrong, call supervisor_flag (to the orchestrator, the reviewer or a human); "+
		"plan_pause only for a problem that must stop new work. Otherwise do nothing: do not reply in the thread.")
}

// chatter counts the agents' messages in each item's thread over the last
// workspace's chatter window. It is kept in memory: a restart only delays
// the signal.
type chatter struct {
	mu   sync.Mutex
	seen map[ids.ID][]time.Time
}

// add records a message at now and returns how many the thread had in the
// window, and when the window's first one was.
func (c *chatter) add(thread ids.ID, now time.Time, window time.Duration, limit int) (int, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = map[ids.ID][]time.Time{}
	}
	from := now.Add(-window)
	list := c.seen[thread]
	i := 0
	for i < len(list) && !list[i].After(from) {
		i++
	}
	list = append(list[i:], now)
	if len(list) > limit+1 {
		list = list[len(list)-limit-1:]
	}
	c.seen[thread] = list
	// Forget the quiet threads now and then.
	if len(c.seen) > 1000 {
		for k, l := range c.seen {
			if len(l) == 0 || !l[len(l)-1].After(from) {
				delete(c.seen, k)
			}
		}
	}
	return len(list), list[0]
}

// onChatter signals the orchestrator (or, when the orchestrator is one of
// the talkers, a human) when the agents exchange more than the workspace's
// chatter limit of messages in an item's thread within its window (11,
// "Körbejárás"; ChatterLimit in ChatterWindow by default).
func (s *Service) onChatter(ctx context.Context, it Item, author identity.Actor) error {
	if !WatchedState(it.State) && it.State != StateBlocked {
		return nil
	}
	cfg := s.supervisor(ctx, it.WorkspaceID)
	n, first := s.chat.add(it.ID, s.Clock.Now(), cfg.ChatterWindow, cfg.ChatterLimit)
	if n <= cfg.ChatterLimit {
		return nil
	}
	r, err := s.Store.GetRun(ctx, it.WorkspaceID, it.PlanID)
	if err != nil {
		return err
	}
	by := identity.Actor{ID: r.ApprovedBy, WorkspaceID: r.WorkspaceID, Kind: identity.KindHuman}
	p, err := s.Plans.Get(ctx, by, it.PlanID)
	if err != nil || !p.Running() {
		return err
	}
	target := TargetOrchestrator
	if author.ID == r.OrchestratorID {
		target = TargetHuman
	}
	note := fmt.Sprintf("More than %d agent messages in %s's thread within %s: the agents may be going round in circles.",
		cfg.ChatterLimit, Ref(p.Number, it.Number), cfg.ChatterWindow)
	key := fmt.Sprintf("chatter:%s:%d", it.ID, first.Unix()/int64(cfg.ChatterWindow/time.Second))
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		_, err := s.signal(ctx, by, p, r, &it, SignalChatter, key, target, note)
		return nil, err
	})
}

// limitList keeps the first n entries and notes how many more there were.
func limitList(l []string, n int) []string {
	if len(l) <= n {
		return l
	}
	return append(slices.Clone(l[:n]), fmt.Sprintf("… %d more", len(l)-n))
}

// PlanRun is one agent run of a plan's participant, for runs_list.
type PlanRun struct {
	runs.Run
	Agent string // the agent's handle
	Item  string // the item's reference when the run was in its thread
}

// PlanRuns is runs_list: the supervisor reads the latest runs of the plan's
// agents (11), or of one item's assignee, to judge a stall or failures.
func (s *Service) PlanRuns(ctx context.Context, by identity.Actor, planRef, itemRef string, limit int) ([]PlanRun, error) {
	p, r, err := s.supervisorRun(ctx, by, planRef)
	if err != nil {
		return nil, err
	}
	if s.RunList == nil {
		return []PlanRun{}, nil
	}
	items, err := s.Store.ListItems(ctx, p.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	var agents []ids.ID
	if strings.TrimSpace(itemRef) != "" {
		it, _, err := s.FindItem(ctx, by, itemRef, p.ID)
		if err != nil {
			return nil, err
		}
		if it.AssigneeID != nil {
			agents = []ids.ID{*it.AssigneeID}
		}
	} else {
		agents = append(agents, r.OrchestratorID)
		agents = append(agents, r.WorkerIDs...)
		agents = append(agents, r.ReviewerIDs...)
		agents = append(agents, r.TesterIDs...)
		if r.DocumenterID != nil {
			agents = append(agents, *r.DocumenterID)
		}
		slices.SortFunc(agents, func(a, b ids.ID) int { return strings.Compare(a.String(), b.String()) })
		agents = slices.Compact(agents)
	}
	list, err := s.RunList.AgentRuns(ctx, p.WorkspaceID, agents, cmp.Or(limit, 20))
	if err != nil {
		return nil, err
	}
	threads := map[ids.ID]string{}
	for _, it := range items {
		if it.ThreadRootID != nil {
			threads[*it.ThreadRootID] = Ref(p.Number, it.Number)
		}
	}
	handles := map[ids.ID]string{}
	out := make([]PlanRun, 0, len(list))
	for _, run := range list {
		h, ok := handles[run.AgentID]
		if !ok {
			if a, err := s.Actors.ActorByID(ctx, run.AgentID); err == nil {
				h = "@" + a.Handle
			} else {
				h = run.AgentID.String()
			}
			handles[run.AgentID] = h
		}
		out = append(out, PlanRun{Run: run, Agent: h, Item: threads[run.ThreadRootID]})
	}
	return out, nil
}
