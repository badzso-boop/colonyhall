// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/systext"
)

// GoInput is the human's "Mehet" dialog (4.1, 7.3).
type GoInput struct {
	OrchestratorID ids.ID
	WorkerIDs      []ids.ID
	// ReviewerIDs are the plan's code reviewers (9.1); none: a human
	// reviews, as in F2.
	ReviewerIDs []ids.ID
	// TesterIDs are the plan's testers (10.1); none: a human tests, and the
	// plan goes to acceptance without an integration test.
	TesterIDs []ids.ID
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
	if err := by.CanWriteAsHuman(); err != nil {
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
	// A tester has no other role in the plan (3.1): it tries the others' work.
	if len(in.TesterIDs) > MaxWorkers {
		return Run{}, ErrRunInvalid
	}
	for _, tid := range in.TesterIDs {
		a, err := s.Actors.ActorByID(ctx, tid)
		if err != nil || a.WorkspaceID != by.WorkspaceID || !roleFits(a, "tester") || tid == orch.ID || seen[tid] ||
			(in.DocumenterID != nil && *in.DocumenterID == tid) || (in.SupervisorID != nil && *in.SupervisorID == tid) {
			return Run{}, ErrRunInvalid
		}
		if ok, err := inChannel(a); err != nil || !ok {
			return Run{}, errors.Join(ErrNotInChannel, err)
		}
		seen[tid] = true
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
		PlanID: p.ID, WorkspaceID: by.WorkspaceID, OrchestratorID: orch.ID, WorkerIDs: in.WorkerIDs, ReviewerIDs: in.ReviewerIDs, TesterIDs: in.TesterIDs,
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
		body := fmt.Sprintf("@%s %s is ready (%q by @%s): please break it down into work items.\n"+
			"Workers: %s (at most %d at once), %s.\n"+
			"Read the plan with plan_read, create each item with work_create (cite its § blocks and at least one E, its areas and dependencies, "+
			"and a session_name for the coder's session, such as add-quiz-result-api-dto), "+
			"then call work_breakdown_submit. Section 8 of the plan is the breakdown hint.",
			orch.Handle, p.Ref(), systext.T(s.language(ctx, p.WorkspaceID), systext.PlanGo), by.Handle, strings.Join(names, ", "), r.Parallelism, budget)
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
		if len(r.TesterIDs) > 0 {
			testers, err := s.handles(ctx, r.TesterIDs)
			if err != nil {
				return nil, err
			}
			body += fmt.Sprintf("\nTesters: %s (10.1): an item with a test step (test_kind) goes to one of them after review, "+
				"and the whole plan branch is tested once every item is integrated. Give every item the E points it fulfils.",
				strings.Join(testers, ", "))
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
