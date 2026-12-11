// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// testWork covers the work store (the Focus plan, part 5): a plan's run
// with its changing breakdown columns, items numbered per plan with every
// column round-tripped, the scheduler's reads (active items, an agent's
// items, by thread, the integration loop's items in every workspace) and
// the append-only item log.
func testWork(t *testing.T, b Backend) {
	f := setup(t, b)
	ctx := db.WithWorkspace(context.Background(), f.ws.ID)
	st := b.Work
	root := conversation.Message{ID: gen.New(), WorkspaceID: f.ws.ID, ChannelID: f.channel.ID, AuthorID: f.human.ID, Kind: "text", Body: "plan", CreatedAt: t0}
	must(t, b.Conversation.InsertMessage(ctx, root))
	itemRoot := conversation.Message{ID: gen.New(), WorkspaceID: f.ws.ID, ChannelID: f.channel.ID, AuthorID: f.human.ID, Kind: "system", Body: "P-1/1", CreatedAt: t0}
	must(t, b.Conversation.InsertMessage(ctx, itemRoot))
	p := plans.Plan{ID: gen.New(), WorkspaceID: f.ws.ID, Number: 1, Title: "Quiz", Slug: "quiz", State: plans.StateBreakdown,
		ChannelID: f.channel.ID, ThreadRootID: root.ID, FilePath: plans.FilePathFor(1, "quiz"), PlanBranch: plans.BranchFor(1, "quiz"),
		CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0}
	must(t, b.Plans.Insert(ctx, p))

	if _, err := st.GetRun(ctx, f.ws.ID, p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("no run yet: %v", err)
	}
	budget := 40
	r := work.Run{PlanID: p.ID, WorkspaceID: f.ws.ID, OrchestratorID: f.agent.ID, WorkerIDs: []ids.ID{f.agent.ID},
		ReviewerIDs: []ids.ID{f.human.ID}, DocumenterID: &f.agent.ID, SupervisorID: &f.human.ID, Parallelism: 1,
		BudgetRuns: &budget, ApproveBreakdown: true, BreakdownState: work.BreakdownOpen, ApprovedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.InsertRun(ctx, r))
	if err := st.InsertRun(ctx, r); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("a second run: %v, want ErrConflict", err)
	}
	at := t0.Add(time.Hour)
	r.BreakdownState, r.BreakdownApprovedBy, r.BreakdownApprovedAt, r.RunsUsed, r.BudgetWarned, r.UpdatedAt =
		work.BreakdownApproved, &f.human.ID, &at, 33, true, at
	r.FinalPRNumber, r.FinalPRURL = 9, "https://git.example.com/acme/quiz/pulls/9"
	r.DigestAt = &at
	r.Parallelism = 9 // not a changing column
	must(t, st.UpdateRun(ctx, r))
	got, err := st.GetRun(ctx, f.ws.ID, p.ID)
	if err != nil || got.BreakdownState != work.BreakdownApproved || got.RunsUsed != 33 || !got.BudgetWarned || got.Parallelism != 1 ||
		got.BudgetRuns == nil || *got.BudgetRuns != 40 || got.BreakdownApprovedBy == nil || len(got.WorkerIDs) != 1 ||
		len(got.ReviewerIDs) != 1 || got.ReviewerIDs[0] != f.human.ID || got.FinalPRNumber != 9 || got.FinalPRURL != r.FinalPRURL ||
		got.DocumenterID == nil || *got.DocumenterID != f.agent.ID || got.SupervisorID == nil || *got.SupervisorID != f.human.ID ||
		got.DigestAt == nil || !got.DigestAt.Equal(at) {
		t.Fatalf("run: %+v %v", got, err)
	}
	if runs, err := st.RunsWithAgent(ctx, f.ws.ID, f.agent.ID); err != nil || len(runs) != 1 {
		t.Fatalf("RunsWithAgent: %v %v", runs, err)
	}
	if runs, err := st.RunsWithAgent(ctx, f.ws.ID, f.human.ID); err != nil || len(runs) != 1 {
		t.Fatalf("RunsWithAgent of a reviewer: %v %v", runs, err)
	}
	if runs, _ := st.RunsWithAgent(ctx, f.ws.ID, gen.New()); len(runs) != 0 {
		t.Fatalf("RunsWithAgent of someone else: %v", runs)
	}

	if n, err := st.NextNumber(ctx, f.ws.ID, p.ID); err != nil || n != 1 {
		t.Fatalf("first number: %d %v", n, err)
	}
	a := work.Item{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, Number: 1, Title: "Migration", Description: "Add the table.",
		State: work.StateNew, Size: work.SizeS, Wave: 1, Refs: []string{"E1", "§4.2"}, Areas: []string{"migrations/"},
		RuleSections: []string{"migrations"}, CreatedBy: f.agent.ID, CreatedAt: t0, UpdatedAt: t0}
	bb := work.Item{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, Number: 2, Title: "API", Kind: work.ItemDocs, State: work.StateNew, Size: work.SizeM,
		Wave: 2, DependsOn: []ids.ID{a.ID}, CreatedBy: f.agent.ID, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.InsertItem(ctx, a))
	must(t, st.InsertItem(ctx, bb))
	dup := a
	dup.ID = gen.New()
	if err := st.InsertItem(ctx, dup); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("the same number twice: %v", err)
	}
	if n, _ := st.NextNumber(ctx, f.ws.ID, p.ID); n != 3 {
		t.Fatalf("next number: %d", n)
	}
	if act, _ := st.ActiveItems(ctx, f.ws.ID); len(act) != 0 {
		t.Fatalf("new items are not active: %v", act)
	}

	// Assigned, then submitted: every changing column round-trips.
	ver := 4
	a.State, a.AssigneeID, a.AssignedAt, a.StartedAt, a.Branch, a.RulesVersion = work.StateReview, &f.agent.ID, &at, &at, "colony/bot/p1-1-migration", &ver
	a.ThreadRootID, a.CommitSHA, a.Summary, a.Rounds, a.HumanTouch, a.UpdatedAt = &itemRoot.ID, "abc1234", "done", 2, true, at
	a.ReviewerID, a.ReviewCommit, a.PRNumber, a.PRURL = &f.human.ID, "0123abc", 7, "https://git.example.com/acme/quiz/pulls/7"
	a.DocImpact, a.Kind, a.FailedRuns = "users see the results", work.ItemDocs, 2 // the kind never changes
	a.Checklist = []work.CheckItem{{Item: "tests", Status: "ok"}, {Item: "docs", Status: "n.a.", Note: "no docs"}}
	a.Findings = []work.Finding{{File: "x.go", Line: 3, Severity: "blocking", Reason: "no test", Ref: "§4.2"}}
	must(t, st.UpdateItem(ctx, a))
	ga, err := st.GetItem(ctx, f.ws.ID, a.ID)
	if err != nil || ga.State != work.StateReview || ga.AssigneeID == nil || *ga.AssigneeID != f.agent.ID || ga.RulesVersion == nil ||
		*ga.RulesVersion != 4 || ga.ThreadRootID == nil || *ga.ThreadRootID != itemRoot.ID || ga.CommitSHA != "abc1234" || ga.Rounds != 2 ||
		!ga.HumanTouch || len(ga.Checklist) != 2 || ga.Checklist[1].Note != "no docs" || len(ga.Findings) != 1 || ga.Findings[0].Line != 3 ||
		len(ga.Refs) != 2 || ga.Areas[0] != "migrations/" || ga.Description != "Add the table." ||
		ga.ReviewerID == nil || *ga.ReviewerID != f.human.ID || ga.ReviewCommit != "0123abc" || ga.PRNumber != 7 || ga.PRURL != a.PRURL ||
		ga.DocImpact != "users see the results" || ga.Kind != work.ItemCode || ga.FailedRuns != 2 {
		t.Fatalf("item: %+v %v", ga, err)
	}
	if gb, _ := st.GetItem(ctx, f.ws.ID, bb.ID); len(gb.DependsOn) != 1 || gb.DependsOn[0] != a.ID || gb.Refs == nil || gb.Checklist == nil ||
		gb.Kind != work.ItemDocs {
		t.Fatalf("dependencies and empty lists: %+v", gb)
	}
	if byNum, err := st.GetItemByNumber(ctx, f.ws.ID, p.ID, 2); err != nil || byNum.ID != bb.ID {
		t.Fatalf("by number: %v", err)
	}
	if byThread, err := st.GetItemByThread(ctx, f.ws.ID, itemRoot.ID); err != nil || byThread.ID != a.ID {
		t.Fatalf("by thread: %v", err)
	}
	if _, err := st.GetItemByThread(ctx, f.ws.ID, root.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("a thread of no item: %v", err)
	}
	if _, err := st.GetItem(ctx, gen.New(), a.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("another workspace: %v", err)
	}
	if list, _ := st.ListItems(ctx, f.ws.ID, p.ID); len(list) != 2 || list[0].Number != 1 || list[1].Number != 2 {
		t.Fatalf("list: %v", list)
	}
	if act, _ := st.ActiveItems(ctx, f.ws.ID); len(act) != 1 || act[0].ID != a.ID {
		t.Fatalf("active: %v", act)
	}
	if mine, _ := st.ItemsOf(ctx, f.ws.ID, f.agent.ID); len(mine) != 1 {
		t.Fatalf("ItemsOf: %v", mine)
	}
	// The integration loop's read: every workspace's items in integration
	// (system mode), the longest waiting first, at most limit.
	sys := b.System(context.Background())
	// The supervision loop's read: every workspace's items someone has to
	// move (not new, blocked, in integration or done).
	if list, err := st.Watched(sys, 10); err != nil || len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("watched: %v %v", list, err)
	}
	if list, err := st.InIntegration(sys, 10); err != nil || len(list) != 0 {
		t.Fatalf("nothing in integration yet: %v %v", list, err)
	}
	a.State, a.UpdatedAt = work.StateIntegration, at.Add(time.Minute)
	must(t, st.UpdateItem(ctx, a))
	bb.State, bb.UpdatedAt = work.StateIntegration, at
	must(t, st.UpdateItem(ctx, bb))
	if list, err := st.InIntegration(sys, 10); err != nil || len(list) != 2 || list[0].ID != bb.ID || list[1].PRNumber != 7 {
		t.Fatalf("in integration: %v %v", list, err)
	}
	if list, _ := st.InIntegration(sys, 1); len(list) != 1 || list[0].ID != bb.ID {
		t.Fatalf("the limit: %v", list)
	}
	bb.State = work.StateNew
	must(t, st.UpdateItem(ctx, bb))
	a.State = work.StateIntegrated
	must(t, st.UpdateItem(ctx, a))
	if act, _ := st.ActiveItems(ctx, f.ws.ID); len(act) != 0 {
		t.Fatalf("an integrated item is not active: %v", act)
	}
	if mine, _ := st.ItemsOf(ctx, f.ws.ID, f.agent.ID); len(mine) != 0 {
		t.Fatalf("an integrated item is not open: %v", mine)
	}

	e1 := work.Event{ID: gen.New(), WorkspaceID: f.ws.ID, ItemID: a.ID, Kind: work.KindState, FromState: work.StateNew,
		ToState: work.StateAssigned, ActorID: f.human.ID, Note: "assigned", Details: map[string]any{"x": "y"}, CreatedAt: t0}
	e2 := work.Event{ID: gen.New(), WorkspaceID: f.ws.ID, ItemID: a.ID, Kind: work.KindIntervention, ActorID: f.human.ID, CreatedAt: at}
	must(t, st.InsertEvent(ctx, e1))
	must(t, st.InsertEvent(ctx, e2))
	evs, err := st.ListEvents(ctx, f.ws.ID, a.ID)
	if err != nil || len(evs) != 2 || evs[0].ToState != work.StateAssigned || evs[0].Details["x"] != "y" || evs[1].Kind != work.KindIntervention || evs[1].Details == nil {
		t.Fatalf("events: %+v %v", evs, err)
	}

	// Supervisor signals (11): one per dedupe key and plan, the oldest first;
	// a run is due for a combined notice when a human's signal came after
	// its last notice and that notice is old enough.
	if due, err := st.DigestDue(sys, at.Add(time.Hour), 10); err != nil || len(due) != 0 {
		t.Fatalf("no signal, no notice: %v %v", due, err)
	}
	s1 := work.Signal{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, ItemID: &a.ID, Kind: work.SignalStall, DedupeKey: "stall:a:1",
		Target: work.TargetOrchestrator, Note: "P-1/1 has not moved", ActorID: f.human.ID, CreatedAt: at.Add(time.Minute)}
	if ok, err := st.InsertSignal(ctx, s1); err != nil || !ok {
		t.Fatalf("signal: %v %v", ok, err)
	}
	again := s1
	again.ID = gen.New()
	if ok, err := st.InsertSignal(ctx, again); err != nil || ok {
		t.Fatalf("the same key again: %v %v, want false", ok, err)
	}
	if due, _ := st.DigestDue(sys, at.Add(time.Hour), 10); len(due) != 0 {
		t.Fatalf("an orchestrator's signal needs no notice: %v", due)
	}
	s2 := work.Signal{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, Kind: work.SignalPaused, DedupeKey: "paused:1",
		Target: work.TargetHuman, Note: "paused", ActorID: f.agent.ID, CreatedAt: at.Add(2 * time.Minute)}
	if ok, err := st.InsertSignal(ctx, s2); err != nil || !ok {
		t.Fatalf("human signal: %v %v", ok, err)
	}
	sigs, err := st.ListSignals(ctx, f.ws.ID, p.ID)
	if err != nil || len(sigs) != 2 || sigs[0].ID != s1.ID || sigs[0].ItemID == nil || *sigs[0].ItemID != a.ID || sigs[1].ItemID != nil ||
		sigs[1].Target != work.TargetHuman || sigs[1].Note != "paused" || !sigs[1].CreatedAt.Equal(s2.CreatedAt) {
		t.Fatalf("signals: %+v %v", sigs, err)
	}
	if list, _ := st.ListSignals(ctx, f.ws.ID, gen.New()); len(list) != 0 {
		t.Fatalf("another plan's signals: %v", list)
	}
	if due, _ := st.DigestDue(sys, at, 10); len(due) != 0 {
		t.Fatalf("the last notice is too recent: %v", due)
	}
	if due, err := st.DigestDue(sys, at.Add(time.Second), 10); err != nil || len(due) != 1 || due[0].PlanID != p.ID {
		t.Fatalf("notice due: %v %v", due, err)
	}
	r.DigestAt = &s2.CreatedAt
	must(t, st.UpdateRun(ctx, r))
	if due, _ := st.DigestDue(sys, at.Add(time.Hour), 10); len(due) != 0 {
		t.Fatalf("every signal was in a notice: %v", due)
	}
}
