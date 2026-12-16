// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/runs"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// countFailed counts the assignee's failed runs in a row in the item's
// thread; at the workspace's failed-runs threshold (FailedRunsSignal by
// default) the orchestrator gets a stall signal (11).
// It does not move the item: a run is no progress.
func (s *Service) countFailed(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, run runs.RunReported) error {
	it, err := s.Store.GetItem(ctx, it.WorkspaceID, it.ID) // fresh, in the transaction
	if err != nil {
		return err
	}
	failed := run.Status != runs.StatusOk && run.Status != runs.StatusHalted
	switch {
	case failed:
		it.FailedRuns++
	case it.FailedRuns == 0:
		return nil
	default:
		it.FailedRuns = 0
	}
	if err := s.Store.UpdateItem(ctx, &it); err != nil {
		return err
	}
	if !failed || it.FailedRuns != s.supervisor(ctx, it.WorkspaceID).FailedRuns {
		return nil
	}
	note := fmt.Sprintf("%s: the worker's last %d runs failed in a row. Restart or reassign it.", Ref(p.Number, it.Number), it.FailedRuns)
	_, err = s.signal(ctx, by, p, r, &it, SignalFailedRuns, "failed:"+it.ID.String()+":"+run.RunID, TargetOrchestrator, note)
	return err
}

// HandleEvent reacts to the other modules (13.1, 14):
//   - an archived worker's open items go back to new and are reassigned;
//     an archived reviewer's items go to another reviewer (or a human);
//   - a human's message in an item's thread flags the item ("human
//     intervention" on the Tasks tab);
//   - a cancelled plan cancels its open items; a resumed plan schedules.
func (s *Service) HandleEvent(ctx context.Context, ev eventlog.Event) error {
	switch ev.Type {
	case questionAsked, questionAnswered, questionWithdrawn, questionExpired:
		return s.onQuestion(ctx, ev)
	case identity.EventActorArchived:
		var p identity.ActorArchived
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil
		}
		id, err := ids.Parse(p.ActorID)
		if err != nil {
			return nil
		}
		return s.onArchived(ctx, ev, id)
	case conversation.EventMessageCreated:
		var p conversation.MessageCreated
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil
		}
		return s.onMessage(ctx, ev, p)
	case runs.EventRunReported:
		var p runs.RunReported
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil
		}
		agent, err := ids.Parse(p.AgentID)
		if err != nil {
			return nil
		}
		var root ids.ID
		if p.ThreadRootID != "" {
			r, err := ids.Parse(p.ThreadRootID)
			if err != nil {
				return nil
			}
			root = r
		}
		return s.onRunReported(ctx, ev, agent, root, p)
	case plans.EventStateChanged:
		var p plans.Changed
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil
		}
		id, err := ids.Parse(p.PlanID)
		if err != nil {
			return nil
		}
		return s.onPlanState(ctx, ev, id, p.State)
	}
	return nil
}

// system is the actor the server's own changes are recorded under: the
// one who caused the event.
func system(ev eventlog.Event) identity.Actor {
	return identity.Actor{ID: ev.ActorID, WorkspaceID: ev.WorkspaceID, Kind: identity.KindHuman}
}

func (s *Service) onArchived(ctx context.Context, ev eventlog.Event, agentID ids.ID) error {
	items, err := s.Store.ItemsOf(ctx, ev.WorkspaceID, agentID)
	if err != nil {
		return err
	}
	by := system(ev)
	touched := map[ids.ID]bool{}
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		var evs []eventlog.Event
		for _, it := range items {
			if !it.Busy() {
				continue
			}
			p, err := s.Plans.Get(ctx, by, it.PlanID)
			if err != nil {
				return nil, err
			}
			from := it.State
			it.State, it.AssigneeID, it.AssignedAt, it.UpdatedAt = StateNew, nil, nil, s.Clock.Now()
			more, err := s.moved(ctx, by, p, it, from, "the worker was deleted", nil)
			if err != nil {
				return nil, err
			}
			evs = append(evs, more...)
			touched[p.ID] = true
		}
		if err := s.rerouteTests(ctx, by, agentID); err != nil {
			return nil, err
		}
		if err := s.rerouteReviews(ctx, by, agentID); err != nil {
			return nil, err
		}
		for planID := range touched {
			p, err := s.Plans.Get(ctx, by, planID)
			if err != nil {
				return nil, err
			}
			r, err := s.Store.GetRun(ctx, ev.WorkspaceID, planID)
			if err != nil {
				return nil, err
			}
			more, err := s.schedule(ctx, p, r, by)
			if err != nil {
				return nil, err
			}
			evs = append(evs, more...)
		}
		return evs, nil
	})
}

func (s *Service) onMessage(ctx context.Context, ev eventlog.Event, p conversation.MessageCreated) error {
	if p.Kind == "system" || p.ThreadRootID == "" {
		return nil
	}
	root, err := ids.Parse(p.ThreadRootID)
	if err != nil {
		return nil
	}
	it, err := s.Store.GetItemByThread(ctx, ev.WorkspaceID, root)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil || it.Done() {
		return err
	}
	author, err := s.Actors.ActorByID(ctx, ev.ActorID)
	if err != nil {
		return err
	}
	if author.Kind == identity.KindAgent {
		return s.onChatter(ctx, it, author)
	}
	if author.Kind != identity.KindHuman || it.HumanTouch {
		return nil
	}
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		it.HumanTouch, it.UpdatedAt = true, s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, &it); err != nil {
			return nil, err
		}
		return nil, s.log(ctx, author, it, KindIntervention, "", "", "@"+author.Handle+" wrote in the item's thread",
			map[string]any{"message_id": p.MessageID})
	})
}

func (s *Service) onPlanState(ctx context.Context, ev eventlog.Event, planID ids.ID, state string) error {
	r, err := s.Store.GetRun(ctx, ev.WorkspaceID, planID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	by := system(ev)
	switch state {
	case plans.StateCancelled:
		items, err := s.Store.ListItems(ctx, ev.WorkspaceID, planID)
		if err != nil {
			return err
		}
		return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
			p, err := s.Plans.Get(ctx, by, planID)
			if err != nil {
				return nil, err
			}
			var evs []eventlog.Event
			for _, it := range items {
				if it.Done() {
					continue
				}
				from := it.State
				it.State, it.UpdatedAt = StateCancelled, s.Clock.Now()
				more, err := s.moved(ctx, by, p, it, from, "the plan was cancelled", nil)
				if err != nil {
					return nil, err
				}
				evs = append(evs, more...)
			}
			return evs, nil
		})
	case plans.StateInProgress:
		return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
			p, err := s.Plans.Get(ctx, by, planID)
			if err != nil {
				return nil, err
			}
			return s.schedule(ctx, p, r, by)
		})
	}
	return nil
}

// PlanGrant reports whether a message between two agents is covered by a
// running plan's "Mehet" (13.1 delegation, 14): both are the plan's
// orchestrator or workers, the plan is in breakdown or in progress, and the
// message is in the plan's thread or one of its items' threads. It returns
// the human whose "Mehet" approves it. A paused, cancelled or closed plan
// grants nothing.
func (s *Service) PlanGrant(ctx context.Context, workspaceID, fromID, toID, channelID, threadRootID ids.ID) (ids.ID, bool, error) {
	if threadRootID == ids.Nil {
		return ids.Nil, false, nil
	}
	runs, err := s.Store.RunsWithAgent(ctx, workspaceID, fromID)
	if err != nil {
		return ids.Nil, false, err
	}
	by := identity.Actor{ID: fromID, WorkspaceID: workspaceID, Kind: identity.KindAgent}
	for _, r := range runs {
		if !r.Participant(fromID) || !r.Participant(toID) {
			continue
		}
		p, err := s.Plans.Get(ctx, by, r.PlanID)
		if err != nil {
			return ids.Nil, false, err
		}
		if !p.Running() || p.ChannelID != channelID {
			continue
		}
		if p.ThreadRootID == threadRootID {
			return r.ApprovedBy, true, nil
		}
		it, err := s.Store.GetItemByThread(ctx, workspaceID, threadRootID)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return ids.Nil, false, err
		}
		if it.PlanID == p.ID {
			return r.ApprovedBy, true, nil
		}
	}
	return ids.Nil, false, nil
}

// onRunReported tracks weekly quota delta across all runs (even non-plan chats, 7.7)
// and advances plan-scoped run counting when the run belongs to a plan thread.
func (s *Service) onRunReported(ctx context.Context, ev eventlog.Event, agentID, root ids.ID, p runs.RunReported) error {
	var planID ids.ID
	var item *Item
	if root != ids.Nil {
		if it, err := s.Store.GetItemByThread(ctx, ev.WorkspaceID, root); err == nil {
			planID, item = it.PlanID, &it
		} else if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		if planID == ids.Nil {
			by := identity.Actor{ID: agentID, WorkspaceID: ev.WorkspaceID, Kind: identity.KindAgent}
			list, err := s.Store.RunsWithAgent(ctx, ev.WorkspaceID, agentID)
			if err != nil {
				return err
			}
			for _, r := range list {
				pl, err := s.Plans.Get(ctx, by, r.PlanID)
				if err != nil {
					return err
				}
				if pl.ThreadRootID == root {
					planID = pl.ID
					break
				}
			}
		}
	}
	if p.WeeklyDeltaPct != nil && *p.WeeklyDeltaPct > 0 {
		if err := s.recordRunDelta(ctx, ev.WorkspaceID, agentID, p.AccountKey, planID, *p.WeeklyDeltaPct); err != nil {
			return err
		}
	}
	if planID == ids.Nil {
		return nil
	}
	return s.onRunForPlan(ctx, ev, agentID, planID, item, p)
}

// onRunForPlan counts an agent run in a plan's threads against the plan's
// run budget (14): at 80% a notice in the plan's thread, at 100% the plan
// pauses (no new assignment; the plan's grant is suspended). A run of the
// item's assignee in its thread counts toward the failed runs in a row (11).
func (s *Service) onRunForPlan(ctx context.Context, ev eventlog.Event, agentID, planID ids.ID, item *Item, run runs.RunReported) error {
	by := identity.Actor{ID: agentID, WorkspaceID: ev.WorkspaceID, Kind: identity.KindAgent}
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		r, err := s.Store.GetRun(ctx, ev.WorkspaceID, planID)
		if err != nil {
			return nil, err
		}
		p, err := s.Plans.Get(ctx, by, planID)
		if err != nil {
			return nil, err
		}
		r.RunsUsed++
		r.UpdatedAt = s.Clock.Now()
		// The server's signals are recorded under the human whose "Mehet" runs the plan.
		sys := identity.Actor{ID: r.ApprovedBy, WorkspaceID: r.WorkspaceID, Kind: identity.KindHuman}
		note := ""
		pause := false
		if r.BudgetRuns != nil {
			pct := r.RunsUsed * 100 / *r.BudgetRuns
			switch {
			case pct >= BudgetPausePct && p.Running():
				pause = true
				note = fmt.Sprintf("%s used its run budget (%d/%d runs): the plan is paused. A human resumes it after raising the budget.",
					p.Ref(), r.RunsUsed, *r.BudgetRuns)
			case pct >= BudgetWarnPct && !r.BudgetWarned:
				r.BudgetWarned = true
				note = fmt.Sprintf("%s used %d%% of its run budget (%d/%d runs).", p.Ref(), pct, r.RunsUsed, *r.BudgetRuns)
			}
		}
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		if item != nil && item.AssigneeID != nil && *item.AssigneeID == agentID {
			if err := s.countFailed(ctx, sys, p, r, *item, run); err != nil {
				return nil, err
			}
			if err := s.nudgeUnfinished(ctx, sys, p, r, *item, run); err != nil {
				return nil, err
			}
		}
		if note == "" {
			return nil, nil
		}
		if err := s.post(ctx, r, p, p.ThreadRootID, r.ApprovedBy, ids.Nil, note); err != nil {
			return nil, err
		}
		ev2, err := s.runEvent(by, EventBudget, p, r, note)
		if err != nil {
			return nil, err
		}
		key := fmt.Sprintf("budget:%d", BudgetWarnPct)
		if pause {
			// Raising the budget and resuming may pause the plan again.
			key = fmt.Sprintf("budget:%d:%d", BudgetPausePct, r.RunsUsed)
			if err := s.pausePlan(ctx, sys, p, r, nil, SignalBudget, key, note); err != nil {
				return nil, err
			}
		} else if _, err := s.signal(ctx, sys, p, r, nil, SignalBudget, key, TargetHuman, note); err != nil {
			return nil, err
		}
		return []eventlog.Event{ev2}, nil
	})
}
