// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/ids"
)

// SetTesters replaces the testers of a plan that has its "Mehet" (10.1;
// live test, 2026-12-16: a plan started without a tester sent every
// reviewed item with a test step to a human, and a tester agent created
// afterwards could not join it). Humans only, while the plan is not closed
// or cancelled. The testers are checked as in Go: agents with the tester
// (or general) role, readers of the plan's channel, with no other role in
// the plan.
//
// The items waiting for their test without a tester, or with one that is
// no longer listed, go to one of the new testers now, with the same request
// as after a review; with no tester left they wait for a human, as when the
// plan had none. Items whose tester stays keep it.
func (s *Service) SetTesters(ctx context.Context, by identity.Actor, planID ids.ID, testerIDs []ids.ID) (Run, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return Run{}, err
	}
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return Run{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Run{}, err
	}
	if p.State == plans.StateClosed || p.State == plans.StateCancelled {
		return Run{}, ErrPlanState
	}
	if len(testerIDs) > MaxWorkers {
		return Run{}, ErrTestersInvalid
	}
	// One agent, one role per plan (3.1).
	taken := map[ids.ID]bool{r.OrchestratorID: true}
	for _, id := range append(slices.Clone(r.WorkerIDs), r.ReviewerIDs...) {
		taken[id] = true
	}
	if r.DocumenterID != nil {
		taken[*r.DocumenterID] = true
	}
	if r.SupervisorID != nil {
		taken[*r.SupervisorID] = true
	}
	seen := map[ids.ID]bool{}
	for _, tid := range testerIDs {
		a, err := s.Actors.ActorByID(ctx, tid)
		if err != nil || a.WorkspaceID != by.WorkspaceID || !roleFits(a, "tester") || taken[tid] || seen[tid] {
			return Run{}, ErrTestersInvalid
		}
		if ok, err := s.Conversation.CanRead(ctx, a, p.ChannelID); err != nil || !ok {
			return Run{}, ErrNotInChannel
		}
		seen[tid] = true
	}
	r.TesterIDs = slices.Clone(testerIDs)
	if r.TesterIDs == nil {
		r.TesterIDs = []ids.ID{}
	}
	r.UpdatedAt = s.Clock.Now()
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		moved, err := s.routeWaitingTests(ctx, by, p, r)
		if err != nil {
			return nil, err
		}
		names, err := s.handles(ctx, r.TesterIDs)
		if err != nil {
			return nil, err
		}
		body := fmt.Sprintf("@%s set the testers of %s: none, a human tests the items with a test step.", by.Handle, p.Ref())
		if len(names) > 0 {
			body = fmt.Sprintf("@%s set the testers of %s: %s (10.1). An item with a test step (test_kind) goes to one of them "+
				"after review, and the whole plan branch is tested once every item is integrated.",
				by.Handle, p.Ref(), strings.Join(names, ", "))
		}
		if moved > 0 {
			body += fmt.Sprintf(" %d waiting item(s) went to their new tester.", moved)
		}
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventTestersSet, p, r, strings.Join(names, ", "))
		return []eventlog.Event{ev}, err
	})
	return r, err
}

// routeWaitingTests gives the plan's items in their test step a tester of
// r: those with none or with one r no longer lists. It returns how many got
// a new tester; with none left an item waits for a human.
func (s *Service) routeWaitingTests(ctx context.Context, by identity.Actor, p plans.Plan, r Run) (int, error) {
	items, err := s.Store.ListItems(ctx, r.WorkspaceID, p.ID)
	if err != nil {
		return 0, err
	}
	moved := 0
	for _, it := range items {
		if it.State != StateTest || (it.TesterID != nil && slices.Contains(r.TesterIDs, *it.TesterID)) {
			continue
		}
		had := it.TesterID != nil
		it.TesterID = nil
		next, ok, err := s.pickTester(ctx, r, it)
		if err != nil {
			return 0, err
		}
		if !ok && !had {
			continue // still a human's, nothing changes
		}
		note := "the plan's testers changed: a human tests"
		if ok {
			it.TesterID = &next.ID
			note = "the plan's testers changed: @" + next.Handle + " tests"
		}
		it.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, &it); err != nil {
			return 0, err
		}
		if err := s.log(ctx, by, it, KindUpdated, "", "", note, nil); err != nil {
			return 0, err
		}
		if ok {
			if err := s.requestTest(ctx, by, p, r, it, next); err != nil {
				return 0, err
			}
			moved++
		}
	}
	return moved, nil
}
