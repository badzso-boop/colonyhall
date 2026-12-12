// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// The tester (docs/27 10.1, part 12a): an item that passed review and has a
// test step goes to one of the plan's testers, who tries it against its E
// points and answers with test_pass or test_fail and a report. Once every
// item is integrated, the plan branch gets an integration test (4.1); when
// it passes, the plan waits for a human's acceptance. Without a tester a
// human tests, as before part 12, and the plan goes straight to acceptance.

// defaultTestEnvironment is where a tester tries a change when neither the
// item nor the "Mehet" names one (10.3: always allowed).
const defaultTestEnvironment = "local-preview"

// cleanReport checks a test verdict's report: at most MaxTestSteps steps,
// each with an action and bounded texts, and at most MaxTestFiles distinct
// files. A failed test needs a reason: a failed step or a note.
func cleanReport(v *Verdict) bool {
	if len(v.Steps) > MaxTestSteps || len(v.FileIDs) > MaxTestFiles || len(v.Environment) > 100 {
		return false
	}
	steps := make([]TestStep, 0, len(v.Steps))
	failed := false
	for _, st := range v.Steps {
		st.Ref, st.Action = strings.TrimSpace(st.Ref), strings.TrimSpace(st.Action)
		st.Expected, st.Actual = strings.TrimSpace(st.Expected), strings.TrimSpace(st.Actual)
		if st.Action == "" || len(st.Ref) > 20 || len(st.Action) > MaxStepText || len(st.Expected) > MaxStepText ||
			len(st.Actual) > MaxStepText {
			return false
		}
		failed = failed || !st.OK
		steps = append(steps, st)
	}
	seen := map[ids.ID]bool{}
	files := make([]ids.ID, 0, len(v.FileIDs))
	for _, f := range v.FileIDs {
		if f == ids.Nil || seen[f] {
			return false
		}
		seen[f] = true
		files = append(files, f)
	}
	if !v.Pass && !failed && v.Note == "" && len(v.Findings) == 0 {
		return false
	}
	v.Steps, v.FileIDs, v.Environment = steps, files, strings.TrimSpace(v.Environment)
	return true
}

// stepFindings turns a failed test's failed steps into blocking findings,
// so the worker gets them as it gets a review's (4.2 "Javítandó").
func stepFindings(steps []TestStep) []Finding {
	var out []Finding
	for _, st := range steps {
		if st.OK || strings.TrimSpace(st.Action) == "" {
			continue
		}
		// 500 runes stay within a finding's 2000 bytes.
		reason := textutil.Fit(fmt.Sprintf("%s: expected %s, got %s", strings.TrimSpace(st.Action), orDash(st.Expected),
			orDash(st.Actual)), 500)
		out = append(out, Finding{Severity: "blocking", Reason: reason, Ref: strings.TrimSpace(st.Ref)})
	}
	return out
}

// pickTester chooses the plan's tester for an item, as pickReviewer does
// for reviews: the one that tested it before, else the least busy one.
func (s *Service) pickTester(ctx context.Context, r Run, it Item) (identity.Actor, bool, error) {
	return s.pickAgent(ctx, r, r.TesterIDs, it.TesterID, it.AssigneeID, func(x Item) *ids.ID {
		if x.State == StateTest && x.ID != it.ID {
			return x.TesterID
		}
		return nil
	})
}

// testEnvironment is where the item is tried: its own, the "Mehet"'s target
// environment, or the local preview.
func testEnvironment(r Run, it Item) string {
	switch {
	case it.Environment != "":
		return it.Environment
	case r.TargetEnvironment != "":
		return r.TargetEnvironment
	}
	return defaultTestEnvironment
}

// requestTest asks the tester in the item's thread and wakes it.
func (s *Service) requestTest(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, tester identity.Actor) error {
	ref := Ref(p.Number, it.Number)
	body := fmt.Sprintf("@%s %s is waiting for your test: %s, commit %s on %s, in %s (%s).\n"+
		"Try it against its E points (work_get(task=%q)), then answer with test_pass or test_fail: the commit you "+
		"tested, each step with what you expected and what happened, and the files (screenshots, logs) you uploaded.",
		tester.Handle, ref, it.Title, short(it.CommitSHA), it.Branch, testEnvironment(r, it), it.TestKind, ref)
	return s.post(ctx, r, p, s.thread(p, it), by.ID, tester.ID, body)
}

// insertReport records a tester's report in the caller's transaction.
func (s *Service) insertReport(ctx context.Context, by identity.Actor, p plans.Plan, itemID *ids.ID, commit string, v Verdict) error {
	return s.Store.InsertTestReport(ctx, TestReport{ID: s.IDs.New(), WorkspaceID: p.WorkspaceID, PlanID: p.ID, WorkItemID: itemID,
		TesterID: by.ID, Pass: v.Pass, Commit: commit, Environment: v.Environment, Note: v.Note, Steps: v.Steps,
		FileIDs: v.FileIDs, CreatedAt: s.Clock.Now()})
}

// rerouteTests moves the items waiting for an archived tester to another
// tester of their plan, or to a human when none is left.
func (s *Service) rerouteTests(ctx context.Context, by identity.Actor, testerID ids.ID) error {
	active, err := s.Store.ActiveItems(ctx, by.WorkspaceID)
	if err != nil {
		return err
	}
	for _, it := range active {
		if it.State != StateTest || it.TesterID == nil || *it.TesterID != testerID {
			continue
		}
		p, err := s.Plans.Get(ctx, by, it.PlanID)
		if err != nil {
			return err
		}
		r, err := s.Store.GetRun(ctx, by.WorkspaceID, it.PlanID)
		if err != nil {
			return err
		}
		it.TesterID = nil
		next, ok, err := s.pickTester(ctx, r, it)
		if err != nil {
			return err
		}
		note := "the tester was deleted: a human tests"
		if ok {
			it.TesterID = &next.ID
			note = "the tester was deleted: @" + next.Handle + " tests"
		}
		it.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, &it); err != nil {
			return err
		}
		if err := s.log(ctx, by, it, KindUpdated, "", "", note, nil); err != nil {
			return err
		}
		if ok {
			if err := s.requestTest(ctx, by, p, r, it, next); err != nil {
				return err
			}
		}
	}
	return nil
}

// startIntegrationTest runs in the transaction that integrated the plan's
// last item (4.1): with a usable tester the plan moves to its integration
// test and the tester is asked to try the whole plan branch; without one it
// waits for a human's acceptance right away. A plan that is no longer in
// progress (cancelled meanwhile) is left alone.
func (s *Service) startIntegrationTest(ctx context.Context, by identity.Actor, p plans.Plan, r Run) error {
	tester, ok, err := s.pickAgent(ctx, r, r.TesterIDs, nil, nil, func(Item) *ids.ID { return nil })
	if err != nil {
		return err
	}
	to := plans.StateAcceptance
	if ok {
		to = plans.StateIntegrationTest
	}
	if _, err := s.Plans.Advance(ctx, by, p.ID, plans.StateInProgress, to); err != nil {
		if errors.Is(err, plans.ErrState) {
			return nil
		}
		return err
	}
	if !ok {
		body := fmt.Sprintf("%s has no tester: it waits for a human's acceptance (try its E points on the Acceptance tab).", p.Ref())
		return s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body)
	}
	env := r.TargetEnvironment
	if env == "" {
		env = defaultTestEnvironment
	}
	body := fmt.Sprintf("@%s every work item of %s is integrated into `%s`. Test the whole plan branch in %s against "+
		"every E point of the plan, then answer with test_pass or test_fail and plan=%q: each step with what you "+
		"expected and what happened, and the files you uploaded. A pass hands the plan to a human for acceptance; a "+
		"failure goes to the orchestrator for fix items.", tester.Handle, p.Ref(), p.PlanBranch, env, p.Ref())
	return s.post(ctx, r, p, p.ThreadRootID, by.ID, tester.ID, body)
}

// PlanTest records the integration test of the whole plan branch (4.1,
// 10.1). Only one of the plan's testers, or a human, reports it, and only
// while the plan is in its integration test. A pass moves the plan to
// acceptance; a failure back to in progress, and the orchestrator gets the
// failed steps to break into fix items.
func (s *Service) PlanTest(ctx context.Context, by identity.Actor, planID ids.ID, v Verdict) (TestReport, error) {
	if err := by.CanWrite(); err != nil {
		return TestReport{}, err
	}
	v.Note, v.Commit = strings.TrimSpace(v.Note), strings.ToLower(strings.TrimSpace(v.Commit))
	if len(v.Note) > MaxNote || len(v.Findings) > 0 || (v.Commit != "" && !commitRe.MatchString(v.Commit)) || !cleanReport(&v) {
		return TestReport{}, ErrInvalid
	}
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return TestReport{}, err
	}
	if p.State != plans.StateIntegrationTest {
		return TestReport{}, ErrPlanState
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return TestReport{}, err
	}
	if by.Kind != identity.KindHuman && !r.HasTester(by.ID) {
		return TestReport{}, ErrNotTester
	}
	var out TestReport
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		to, typ := plans.StateAcceptance, EventPlanTestPassed
		if !v.Pass {
			to, typ = plans.StateInProgress, EventPlanTestFailed
		}
		if _, err := s.Plans.Advance(ctx, by, p.ID, plans.StateIntegrationTest, to); err != nil {
			if errors.Is(err, plans.ErrState) {
				return nil, ErrPlanState
			}
			return nil, err
		}
		out = TestReport{ID: s.IDs.New(), WorkspaceID: p.WorkspaceID, PlanID: p.ID, TesterID: by.ID, Pass: v.Pass,
			Commit: v.Commit, Environment: v.Environment, Note: v.Note, Steps: v.Steps, FileIDs: v.FileIDs, CreatedAt: s.Clock.Now()}
		if err := s.Store.InsertTestReport(ctx, out); err != nil {
			return nil, err
		}
		if err := s.postPlanTest(ctx, by, p, r, v); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, typ, p, r, v.Note)
		return []eventlog.Event{ev}, err
	})
	return out, err
}

// postPlanTest tells the plan's thread how the integration test went; a
// failure goes to the orchestrator with the failed steps.
func (s *Service) postPlanTest(ctx context.Context, by identity.Actor, p plans.Plan, r Run, v Verdict) error {
	if v.Pass {
		body := fmt.Sprintf("%s passed the integration test (%d steps): it waits for a human's acceptance.", p.Ref(), len(v.Steps))
		return s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body)
	}
	orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
	if err != nil {
		return err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "@%s %s failed the integration test of `%s`:\n", orch.Handle, p.Ref(), p.PlanBranch)
	for _, st := range v.Steps {
		if st.OK {
			continue
		}
		ref := ""
		if st.Ref != "" {
			ref = "[" + st.Ref + "] "
		}
		fmt.Fprintf(&sb, "- %s%s: expected %s, got %s\n", ref, st.Action, orDash(st.Expected), orDash(st.Actual))
	}
	if v.Note != "" {
		sb.WriteString(v.Note + "\n")
	}
	sb.WriteString("Create fix items with work_create (refs: the E points above); once they are integrated, the plan branch is tested again.")
	return s.post(ctx, r, p, p.ThreadRootID, by.ID, orch.ID, sb.String())
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// TestReports lists a plan's test reports, oldest first: its items' and the
// plan branch's. Everyone in the workspace reads the plans.
func (s *Service) TestReports(ctx context.Context, by identity.Actor, planID ids.ID) ([]TestReport, error) {
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return nil, err
	}
	return s.Store.ListTestReports(ctx, by.WorkspaceID, p.ID)
}
