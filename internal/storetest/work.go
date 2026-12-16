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
		ReviewerIDs: []ids.ID{f.human.ID}, TesterIDs: []ids.ID{f.agent.ID}, DocumenterID: &f.agent.ID, SupervisorID: &f.human.ID, Parallelism: 1,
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
	r.TesterIDs = []ids.ID{f.human.ID} // a human may replace the testers of a running plan
	r.Parallelism = 9                  // not a changing column
	must(t, st.UpdateRun(ctx, &r))
	got, err := st.GetRun(ctx, f.ws.ID, p.ID)
	if err != nil || got.BreakdownState != work.BreakdownApproved || got.RunsUsed != 33 || !got.BudgetWarned || got.Parallelism != 1 ||
		got.BudgetRuns == nil || *got.BudgetRuns != 40 || got.BreakdownApprovedBy == nil || len(got.WorkerIDs) != 1 ||
		len(got.ReviewerIDs) != 1 || got.ReviewerIDs[0] != f.human.ID || got.FinalPRNumber != 9 || got.FinalPRURL != r.FinalPRURL ||
		got.DocumenterID == nil || *got.DocumenterID != f.agent.ID || got.SupervisorID == nil || *got.SupervisorID != f.human.ID ||
		got.DigestAt == nil || !got.DigestAt.Equal(at) || len(got.TesterIDs) != 1 || got.TesterIDs[0] != f.human.ID {
		t.Fatalf("run: %+v %v", got, err)
	}
	// The run is an optimistic lock too: a stale copy is refused.
	if got.Version != 1 || r.Version != 1 {
		t.Fatalf("a run write bumps the version: %d %d", got.Version, r.Version)
	}
	stale := r
	stale.Version, stale.RunsUsed = 0, 1
	if err := st.UpdateRun(ctx, &stale); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("a run write of a stale version: %v, want ErrConflict", err)
	}
	if again, _ := st.GetRun(ctx, f.ws.ID, p.ID); again.RunsUsed != 33 {
		t.Fatalf("a refused run write changed the run: %d", again.RunsUsed)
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
	waitUntil := at.Add(2 * time.Hour)
	a.State, a.AssigneeID, a.AssignedAt, a.StartedAt, a.Branch, a.RulesVersion = work.StateReview, &f.agent.ID, &at, &at, "colony/bot/p1-1-migration", &ver
	a.ThreadRootID, a.CommitSHA, a.Summary, a.Rounds, a.HumanTouch, a.UpdatedAt = &itemRoot.ID, "abc1234", "done", 2, true, at
	a.ReviewerID, a.ReviewCommit, a.PRNumber, a.PRURL = &f.human.ID, "0123abc", 7, "https://git.example.com/acme/quiz/pulls/7"
	a.DocImpact, a.Kind, a.FailedRuns = "users see the results", work.ItemDocs, 2 // the kind never changes
	a.TesterID, a.SessionName = &f.agent.ID, "add-quiz-results-table"
	a.BudgetWaitReason, a.BudgetWaitUntil = work.WaitDaily, &waitUntil
	a.Checklist = []work.CheckItem{{Item: "tests", Status: "ok"}, {Item: "docs", Status: "n.a.", Note: "no docs"}}
	a.Findings = []work.Finding{{File: "x.go", Line: 3, Severity: "blocking", Reason: "no test", Ref: "§4.2"}}
	must(t, st.UpdateItem(ctx, &a))
	ga, err := st.GetItem(ctx, f.ws.ID, a.ID)
	if err != nil || ga.Version != 1 || a.Version != 1 {
		t.Fatalf("a write bumps the version, in the store and the caller's copy: %d %d %v", ga.Version, a.Version, err)
	}
	if err != nil || ga.State != work.StateReview || ga.AssigneeID == nil || *ga.AssigneeID != f.agent.ID || ga.RulesVersion == nil ||
		*ga.RulesVersion != 4 || ga.ThreadRootID == nil || *ga.ThreadRootID != itemRoot.ID || ga.CommitSHA != "abc1234" || ga.Rounds != 2 ||
		!ga.HumanTouch || len(ga.Checklist) != 2 || ga.Checklist[1].Note != "no docs" || len(ga.Findings) != 1 || ga.Findings[0].Line != 3 ||
		len(ga.Refs) != 2 || ga.Areas[0] != "migrations/" || ga.Description != "Add the table." ||
		ga.ReviewerID == nil || *ga.ReviewerID != f.human.ID || ga.ReviewCommit != "0123abc" || ga.PRNumber != 7 || ga.PRURL != a.PRURL ||
		ga.DocImpact != "users see the results" || ga.Kind != work.ItemCode || ga.FailedRuns != 2 ||
		ga.BudgetWaitReason != work.WaitDaily || ga.BudgetWaitUntil == nil || !ga.BudgetWaitUntil.Equal(waitUntil) ||
		ga.TesterID == nil || *ga.TesterID != f.agent.ID || ga.SessionName != "add-quiz-results-table" {
		t.Fatalf("item: %+v %v", ga, err)
	}

	// Test reports (10.1): an item's and the plan branch's, oldest first;
	// steps and files round-trip, and an empty report keeps empty lists.
	itemReport := work.TestReport{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, WorkItemID: &a.ID, TesterID: f.agent.ID,
		Commit: "abc1234", Environment: "local-preview", Note: "500 on save", FileIDs: []ids.ID{gen.New()},
		Steps: []work.TestStep{{Ref: "E1", Action: "Save", Expected: "listed", Actual: "500", OK: false}}, CreatedAt: at}
	planReport := work.TestReport{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, TesterID: f.human.ID, Pass: true,
		CreatedAt: at.Add(time.Minute)}
	must(t, st.InsertTestReport(ctx, planReport))
	must(t, st.InsertTestReport(ctx, itemReport))
	reports, err := st.ListTestReports(ctx, f.ws.ID, p.ID)
	if err != nil || len(reports) != 2 || reports[0].ID != itemReport.ID || reports[1].ID != planReport.ID {
		t.Fatalf("test reports, oldest first: %+v %v", reports, err)
	}
	if g := reports[0]; g.WorkItemID == nil || *g.WorkItemID != a.ID || g.Pass || g.Commit != "abc1234" || g.Environment != "local-preview" ||
		g.Note != "500 on save" || len(g.FileIDs) != 1 || g.FileIDs[0] != itemReport.FileIDs[0] || len(g.Steps) != 1 ||
		g.Steps[0] != itemReport.Steps[0] || !g.CreatedAt.Equal(at) {
		t.Fatalf("the item's report: %+v", g)
	}
	if g := reports[1]; g.WorkItemID != nil || !g.Pass || g.Steps == nil || g.FileIDs == nil {
		t.Fatalf("the plan's report: %+v", g)
	}
	if other, _ := st.ListTestReports(ctx, f.ws.ID, gen.New()); len(other) != 0 {
		t.Fatalf("another plan's reports: %+v", other)
	}

	// Acceptance (10.4): the decisions, oldest first, and the accepted run
	// the loop watches until it is closed.
	sentBack := work.Acceptance{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, DecidedBy: f.human.ID, Note: "Almost.",
		Points: []work.AcceptancePoint{{Ref: "E1", OK: true}, {Ref: "E2", Note: "overflows"}}, CreatedAt: at}
	accepted := work.Acceptance{ID: gen.New(), WorkspaceID: f.ws.ID, PlanID: p.ID, DecidedBy: f.human.ID, Accept: true, CreatedAt: at.Add(time.Hour)}
	must(t, st.InsertAcceptance(ctx, accepted))
	must(t, st.InsertAcceptance(ctx, sentBack))
	accs, err := st.ListAcceptances(ctx, f.ws.ID, p.ID)
	if err != nil || len(accs) != 2 || accs[0].ID != sentBack.ID || accs[0].Accept || accs[0].Note != "Almost." || len(accs[0].Points) != 2 ||
		accs[0].Points[1] != sentBack.Points[1] || accs[0].Failed() != 1 || !accs[1].Accept || accs[1].Points == nil {
		t.Fatalf("acceptances, oldest first: %+v %v", accs, err)
	}
	if waiting, err := st.AcceptedRuns(ctx, 10); err != nil || len(waiting) != 0 {
		t.Fatalf("no accepted run yet: %+v %v", waiting, err)
	}
	r, _ = st.GetRun(ctx, f.ws.ID, p.ID)
	r.AcceptedAt, r.AcceptedBy = &at, &f.human.ID
	must(t, st.UpdateRun(ctx, &r))
	if waiting, err := st.AcceptedRuns(ctx, 10); err != nil || len(waiting) != 1 || waiting[0].AcceptedBy == nil ||
		*waiting[0].AcceptedBy != f.human.ID || !waiting[0].AcceptedAt.Equal(at) {
		t.Fatalf("the accepted run: %+v %v", waiting, err)
	}
	closedAt := at.Add(2 * time.Hour)
	r.ClosedAt = &closedAt
	must(t, st.UpdateRun(ctx, &r))
	if waiting, _ := st.AcceptedRuns(ctx, 10); len(waiting) != 0 {
		t.Fatalf("a closed run is not watched: %+v", waiting)
	}
	if got, _ := st.GetRun(ctx, f.ws.ID, p.ID); got.ClosedAt == nil || !got.ClosedAt.Equal(closedAt) {
		t.Fatalf("closed_at: %+v", got.ClosedAt)
	}
	// The final pull requests, one per repository (17/5); a new run has none.
	if got, _ := st.GetRun(ctx, f.ws.ID, p.ID); got.FinalPRs == nil || len(got.FinalPRs) != 0 {
		t.Fatalf("no final pull requests yet: %+v", got.FinalPRs)
	}
	r, _ = st.GetRun(ctx, f.ws.ID, p.ID)
	finals := []work.FinalPR{{ProjectID: gen.New(), RepoURL: "https://git.example.com/acme/app", Base: "main", Number: 7, URL: "https://git.example.com/acme/app/pulls/7"},
		{RepoURL: "https://git.example.com/acme/cli", Base: "trunk", Number: 3, URL: "https://git.example.com/acme/cli/pulls/3"}}
	r.FinalPRs = finals
	must(t, st.UpdateRun(ctx, &r))
	finals[0].Number = 99 // the store keeps its own copy
	if got, _ := st.GetRun(ctx, f.ws.ID, p.ID); len(got.FinalPRs) != 2 || got.FinalPRs[0].Number != 7 || got.FinalPRs[0].ProjectID == ids.Nil ||
		got.FinalPRs[1] != r.FinalPRs[1] {
		t.Fatalf("final pull requests: %+v", got.FinalPRs)
	}
	// One not open yet (number 0) is retried; a merged one is kept marked (17/5).
	if retry, err := st.FinalRetryRuns(ctx, 10); err != nil || len(retry) != 0 {
		t.Fatalf("nothing to retry: %v %+v", err, retry)
	}
	r, _ = st.GetRun(ctx, f.ws.ID, p.ID)
	r.FinalPRs[0].Merged = true
	r.FinalPRs = append(r.FinalPRs, work.FinalPR{RepoURL: "https://git.example.com/acme/docs", Base: "main"})
	must(t, st.UpdateRun(ctx, &r))
	if retry, err := st.FinalRetryRuns(ctx, 10); err != nil || len(retry) != 1 || len(retry[0].FinalPRs) != 3 ||
		!retry[0].FinalPRs[0].Merged || retry[0].FinalPRs[2].Number != 0 {
		t.Fatalf("the one to retry: %v %+v", err, retry)
	}
	r.FinalPRs = r.FinalPRs[:2]
	must(t, st.UpdateRun(ctx, &r))
	if retry, _ := st.FinalRetryRuns(ctx, 10); len(retry) != 0 {
		t.Fatalf("retried away: %+v", retry)
	}
	// The API panel's pull request (12c): watched while open, forgotten after.
	if open, err := st.APIPullRuns(ctx, 10); err != nil || len(open) != 0 {
		t.Fatalf("no API pull request yet: %+v %v", open, err)
	}
	r, _ = st.GetRun(ctx, f.ws.ID, p.ID)
	r.APIBranch, r.APIPRNumber, r.APIPRURL, r.APIPRReported = "colony-api/p1-quiz-1", 12, "https://git.example.com/pulls/12", "abc123"
	must(t, st.UpdateRun(ctx, &r))
	if open, err := st.APIPullRuns(ctx, 10); err != nil || len(open) != 1 || open[0].APIBranch != r.APIBranch || open[0].APIPRNumber != 12 ||
		open[0].APIPRURL != r.APIPRURL || open[0].APIPRReported != "abc123" {
		t.Fatalf("the API pull request: %+v %v", open, err)
	}
	r.APIBranch, r.APIPRNumber, r.APIPRURL, r.APIPRReported = "", 0, "", ""
	must(t, st.UpdateRun(ctx, &r))
	if open, _ := st.APIPullRuns(ctx, 10); len(open) != 0 {
		t.Fatalf("a forgotten API pull request: %+v", open)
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
	must(t, st.UpdateItem(ctx, &a))
	bb.State, bb.UpdatedAt = work.StateIntegration, at
	must(t, st.UpdateItem(ctx, &bb))
	if list, err := st.InIntegration(sys, 10); err != nil || len(list) != 2 || list[0].ID != bb.ID || list[1].PRNumber != 7 {
		t.Fatalf("in integration: %v %v", list, err)
	}
	if list, _ := st.InIntegration(sys, 1); len(list) != 1 || list[0].ID != bb.ID {
		t.Fatalf("the limit: %v", list)
	}
	// A state change is a compare-and-set on the state its caller read:
	// a stale one is refused and changes nothing.
	fixed := a
	fixed.State = work.StateFix
	if err := st.MoveItem(ctx, &fixed, work.StateReview); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("move from a stale state: %v, want ErrConflict", err)
	}
	if got, err := st.GetItem(ctx, f.ws.ID, a.ID); err != nil || got.State != work.StateIntegration {
		t.Fatalf("a refused move changed the item: %v %v", got.State, err)
	}
	must(t, st.MoveItem(ctx, &fixed, work.StateIntegration))
	if got, err := st.GetItem(ctx, f.ws.ID, a.ID); err != nil || got.State != work.StateFix || got.Version != fixed.Version {
		t.Fatalf("move from the read state: %v %v", got.State, err)
	}
	// Every write is an optimistic lock on the version its caller read:
	// the stale copy a is refused, whatever it changes, and so is a write
	// to an item that is gone.
	a.Title = "a stale edit"
	if err := st.UpdateItem(ctx, &a); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("a write of a stale version: %v, want ErrConflict", err)
	}
	if got, _ := st.GetItem(ctx, f.ws.ID, a.ID); got.Title == "a stale edit" || got.State != work.StateFix {
		t.Fatalf("a refused write changed the item: %+v", got)
	}
	gone := fixed
	gone.ID = gen.New()
	if err := st.UpdateItem(ctx, &gone); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("a write of a missing item: %v, want ErrNotFound", err)
	}
	a = fixed
	bb.State = work.StateNew
	must(t, st.UpdateItem(ctx, &bb))
	a.State = work.StateIntegrated
	must(t, st.UpdateItem(ctx, &a))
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
	must(t, st.UpdateRun(ctx, &r))
	if due, _ := st.DigestDue(sys, at.Add(time.Hour), 10); len(due) != 0 {
		t.Fatalf("every signal was in a notice: %v", due)
	}

	// Budget pacing tables & active run queries.
	wb := work.WorkspaceBudget{
		WorkspaceID:        f.ws.ID,
		Timezone:           "Europe/Budapest",
		DailyShareCap:      22.5,
		FiveHourStartLimit: 75,
		WeeklyReserve:      88,
		Supervisor: work.SupervisorSettings{StallAfterS: 30 * time.Minute, StallAfterM: 8 * time.Hour, FailedRuns: 3,
			ChatterLimit: 40, ChatterWindow: 15 * time.Minute, QuestionTimeout: 45 * time.Minute, OfflineReassign: work.OfflineReassignOff},
		UpdatedBy: &f.human.ID,
		UpdatedAt: at,
	}
	must(t, st.UpsertWorkspaceBudget(ctx, wb))
	gotWB, err := st.GetWorkspaceBudget(ctx, f.ws.ID)
	if err != nil || gotWB.DailyShareCap != 22.5 || gotWB.FiveHourStartLimit != 75 || gotWB.WeeklyReserve != 88 ||
		gotWB.UpdatedBy == nil || *gotWB.UpdatedBy != f.human.ID || gotWB.Supervisor != wb.Supervisor {
		t.Fatalf("workspace budget: %+v %v", gotWB, err)
	}

	reset5 := at.Add(3 * time.Hour)
	reset7 := at.Add(72 * time.Hour)
	ab := work.AccountBudget{
		ID:                  gen.New(),
		WorkspaceID:         f.ws.ID,
		AccountKey:          "claude-main",
		Client:              "claude-code",
		Label:               "Main Claude",
		FiveHourPct:         42.5,
		FiveHourResetsAt:    &reset5,
		SevenDayPct:         31.25,
		SevenDayResetsAt:    &reset7,
		WarnPct:             80,
		ReservePct:          90,
		Paused:              false,
		SnapshotDay:         "2026-12-11",
		SnapshotSevenDayPct: 28,
		DailyAllowancePct:   15.5,
		DailyUsedPct:        3.25,
		DailyOverrunPct:     0.5,
		ConsecutiveCapDays:  1,
		LastCapDay:          "2026-12-10",
		MidweekSignalDay:    "2026-12-09",
		CapStreakSignalDay:  "",
		UpdatedAt:           at,
	}
	must(t, st.UpsertAccountBudget(ctx, ab))
	gotAB, err := st.GetAccountBudget(ctx, f.ws.ID, "claude-main")
	if err != nil || gotAB.FiveHourPct != 42.5 || gotAB.SevenDayPct != 31.25 || gotAB.DailyUsedPct != 3.25 || gotAB.SnapshotDay != "2026-12-11" {
		t.Fatalf("account budget: %+v %v", gotAB, err)
	}
	if list, err := st.ListAccountBudgets(ctx, f.ws.ID); err != nil || len(list) != 1 {
		t.Fatalf("list account budgets: %v %v", list, err)
	}
	if all, err := st.ListAllAccountBudgets(sys); err != nil || len(all) != 1 {
		t.Fatalf("list all account budgets: %v %v", all, err)
	}

	must(t, st.UpsertAgentAccount(ctx, work.AgentAccount{AgentID: f.agent.ID, WorkspaceID: f.ws.ID, AccountKey: "claude-main", UpdatedBy: &f.human.ID, UpdatedAt: at}))
	if mappings, err := st.ListAgentAccounts(ctx, f.ws.ID); err != nil || len(mappings) != 1 || mappings[0].AccountKey != "claude-main" {
		t.Fatalf("agent accounts: %v %v", mappings, err)
	}
	must(t, st.DeleteAgentAccount(ctx, f.ws.ID, f.agent.ID))
	if mappings, _ := st.ListAgentAccounts(ctx, f.ws.ID); len(mappings) != 0 {
		t.Fatalf("deleted agent account still present: %v", mappings)
	}

	bo := work.BudgetOverride{
		ID:           gen.New(),
		WorkspaceID:  f.ws.ID,
		PlanID:       &p.ID,
		AccountKey:   "claude-main",
		Kind:         work.OverrideTodayExtra,
		Day:          "2026-12-11",
		ExtraPct:     10,
		DayShares:    map[string]float64{"mon": 20},
		AllowWeekend: true,
		Until:        &reset5,
		Reason:       "finish p1",
		CreatedBy:    f.human.ID,
		CreatedAt:    at,
	}
	must(t, st.InsertBudgetOverride(ctx, bo))
	if ovs, err := st.ListBudgetOverrides(ctx, f.ws.ID, &p.ID, 10); err != nil || len(ovs) != 1 || ovs[0].ExtraPct != 10 || ovs[0].DayShares["mon"] != 20 || !ovs[0].AllowWeekend {
		t.Fatalf("budget overrides: %+v %v", ovs, err)
	}

	must(t, st.AddBudgetDaily(ctx, work.BudgetDaily{
		ID:            gen.New(),
		WorkspaceID:   f.ws.ID,
		Day:           "2026-12-11",
		AccountKey:    "claude-main",
		PlanKey:       p.ID,
		PlanID:        &p.ID,
		UsedPct:       4,
		OverrunPct:    1,
		WaitedItems:   2,
		OverrideCount: 1,
		UpdatedAt:     at,
	}))
	must(t, st.AddBudgetDaily(ctx, work.BudgetDaily{
		ID:          gen.New(),
		WorkspaceID: f.ws.ID,
		Day:         "2026-12-11",
		AccountKey:  "claude-main",
		PlanKey:     p.ID,
		PlanID:      &p.ID,
		UsedPct:     2.5,
		WaitedItems: 1,
		UpdatedAt:   at.Add(time.Minute),
	}))
	if daily, err := st.ListBudgetDaily(ctx, f.ws.ID, "2026-12-01", 10); err != nil || len(daily) != 1 || daily[0].UsedPct != 6.5 || daily[0].WaitedItems != 3 {
		t.Fatalf("budget daily aggregation: %+v %v", daily, err)
	}

	p.State, p.UpdatedAt = plans.StateInProgress, at
	must(t, b.Plans.UpdateState(ctx, p))
	if activeRuns, err := st.ListActiveRuns(ctx, f.ws.ID); err != nil || len(activeRuns) != 1 {
		t.Fatalf("list active runs: %+v %v", activeRuns, err)
	}
	if wss, err := st.ListAllActiveRunWorkspaces(sys); err != nil || len(wss) != 1 || wss[0] != f.ws.ID {
		t.Fatalf("list active run workspaces: %+v %v", wss, err)
	}

	// Metrics & A/B baseline store queries.
	if runsList, err := st.ListRuns(ctx, f.ws.ID); err != nil || len(runsList) != 1 || runsList[0].PlanID != p.ID {
		t.Fatalf("list runs: %+v %v", runsList, err)
	}
	if wsItems, err := st.ListWorkspaceItems(ctx, f.ws.ID); err != nil || len(wsItems) != 2 {
		t.Fatalf("list workspace items: %+v %v", wsItems, err)
	}
	if pevs, err := st.ListPlanEvents(ctx, f.ws.ID, p.ID); err != nil || len(pevs) == 0 {
		t.Fatalf("list plan events: %+v %v", pevs, err)
	}
	ab1 := work.ABBaseline{
		ID:            gen.New(),
		WorkspaceID:   f.ws.ID,
		Title:         "Pre-focus thread",
		Size:          "M",
		HumanMessages: 4,
		HumanCards:    6,
		Interruptions: 2,
		RunsCount:     9,
		LeadSeconds:   3600,
		RepairPRs14d:  1,
		CostUSD:       1.25,
		Note:          "baseline sample",
		CreatedBy:     f.human.ID,
		CreatedAt:     at,
	}
	must(t, st.InsertABBaseline(ctx, ab1))
	if gotAB, err := st.ListABBaselines(ctx, f.ws.ID); err != nil || len(gotAB) != 1 || gotAB[0].Title != "Pre-focus thread" || gotAB[0].CostUSD != 1.25 {
		t.Fatalf("ab baselines: %+v %v", gotAB, err)
	}
}
