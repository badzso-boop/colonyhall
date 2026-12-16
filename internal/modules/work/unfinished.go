// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"fmt"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/runs"
)

// nudgeUnfinished wakes a worker whose run in its item's thread ended with
// the item still in its hands (11, live test 2026-12-16: an agent started
// its tests with its client's own background run, said it was waiting and
// ended; nothing woke it, and the item hung until a human wrote).
//
// It fires once per streak: the dedupe key names the item's assignment,
// review round and state, so a second run that ends the same way wakes
// nobody, and a move (work_start, review_fail into fix) starts a new
// streak. At most UnfinishedNudges per item; after that the stall signal
// to the orchestrator takes over. Not for a run that failed, was halted or
// stopped (failed runs have their own signal), while a question of the
// item is open (the worker waits for its answer), or while a colony-terminal
// terminal of the agent runs in the thread (its end wakes the agent).
func (s *Service) nudgeUnfinished(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, run runs.RunReported) error {
	if run.Status != runs.StatusOk || run.TerminalsRunning || !p.Running() {
		return nil
	}
	it, err := s.Store.GetItem(ctx, it.WorkspaceID, it.ID) // fresh: the run may have submitted or blocked it
	if err != nil {
		return err
	}
	if it.AssigneeID == nil || it.AssigneeID.String() != run.AgentID || it.OpenQuestions > 0 {
		return nil
	}
	switch it.State {
	case StateAssigned, StateInProgress, StateFix:
	default:
		return nil
	}
	sigs, err := s.Store.ListSignals(ctx, it.WorkspaceID, p.ID)
	if err != nil {
		return err
	}
	sent := 0
	for _, sg := range sigs {
		if sg.Kind == SignalUnfinished && sg.ItemID != nil && *sg.ItemID == it.ID {
			sent++
		}
	}
	if sent >= UnfinishedNudges {
		return nil
	}
	var assigned int64
	if it.AssignedAt != nil {
		assigned = it.AssignedAt.Unix()
	}
	key := fmt.Sprintf("unfinished:%s:%d:%d:%s", it.ID, assigned, it.Rounds, it.State)
	note := fmt.Sprintf("your run ended, but %s is still %s and in your hands. Go on with it now; "+
		"finish with work_submit, or call work_block if you cannot go on. Do not wait for a command your "+
		"client runs in the background: run it in the foreground, or with term_start, which wakes you.",
		Ref(p.Number, it.Number), it.State)
	_, err = s.signal(ctx, by, p, r, &it, SignalUnfinished, key, TargetWorker, note)
	return err
}
