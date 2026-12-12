// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/ids"
)

func (s *Service) assigneeItem(ctx context.Context, by identity.Actor, ref string) (Item, plans.Plan, Run, error) {
	if err := by.CanWrite(); err != nil {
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
