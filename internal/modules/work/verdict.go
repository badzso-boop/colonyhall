// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/ids"
)

// Verdict is a review or test result.
type Verdict struct {
	Pass     bool
	Findings []Finding
	Note     string
	// Commit is the commit the reviewer looked at (9.1): the verdict is
	// refused when the item has a newer one. An agent's review needs it; a
	// human may leave it empty (the submitted commit).
	Commit string
	// A tester's report (10.1): the steps tried, the environment and the
	// files uploaded before (screenshots, logs). Only for a test.
	Steps       []TestStep
	Environment string
	FileIDs     []ids.ID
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
	if err := by.CanWrite(); err != nil {
		return Item{}, err
	}
	if from == StateTest && !v.Pass && !blocking(v.Findings) {
		v.Findings = append(v.Findings, stepFindings(v.Steps)...)
	}
	findings, ok := cleanFindings(v.Findings)
	v.Note, v.Commit = strings.TrimSpace(v.Note), strings.ToLower(strings.TrimSpace(v.Commit))
	// Only blocking findings send an item back; a pass carries suggestions only.
	if !ok || len(v.Note) > MaxNote || v.Pass == blocking(findings) {
		return Item{}, ErrInvalid
	}
	if from == StateTest {
		if !cleanReport(&v) {
			return Item{}, ErrInvalid
		}
	} else if len(v.Steps) > 0 || len(v.FileIDs) > 0 || v.Environment != "" {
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
		case from == StateTest && it.TesterID != nil:
			if *it.TesterID != by.ID {
				return Item{}, ErrNotTester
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
		if from == StateTest {
			if err := s.insertReport(ctx, by, p, &it.ID, it.CommitSHA, v); err != nil {
				return nil, err
			}
			details["steps"] = len(v.Steps)
		}
		var evs []eventlog.Event
		if v.Pass {
			it.State = StateIntegration
			if from == StateReview && !it.SkipTest && it.TestKind != "" {
				it.State = StateTest
			}
			var tester identity.Actor
			hasTester := false
			if it.State == StateTest {
				if tester, hasTester, err = s.pickTester(ctx, r, it); err != nil {
					return nil, err
				}
				it.TesterID = nil
				if hasTester {
					it.TesterID = &tester.ID
				}
			}
			if evs, err = s.moved(ctx, by, p, it, from, v.Note, details); err != nil {
				return nil, err
			}
			if hasTester {
				if err := s.requestTest(ctx, by, p, r, it, tester); err != nil {
					return nil, err
				}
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
		ev, err := s.itemEvent(by, verdictEvent(from, v.Pass), p, it, from)
		if err != nil {
			return nil, err
		}
		return append(evs, ev), nil
	})
	return it, err
}

// verdictEvent is the event of a review's or a test's verdict.
func verdictEvent(from string, pass bool) string {
	switch {
	case from == StateTest && pass:
		return EventTestPassed
	case from == StateTest:
		return EventTestFailed
	case pass:
		return EventReviewPassed
	}
	return EventReviewFailed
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
	if err := by.CanWriteAsHuman(); err != nil {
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
	if err := s.startIntegrationTest(ctx, by, p, r); err != nil {
		return nil, false, err
	}
	return evs, true, nil
}
