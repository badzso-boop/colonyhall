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
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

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
	if err := by.CanWrite(); err != nil {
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
	if err := by.CanWrite(); err != nil {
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
