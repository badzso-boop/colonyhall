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
		if err := json.Unmarshal(ev.Payload, &p); err != nil || p.ThreadRootID == "" {
			return nil
		}
		agent, err1 := ids.Parse(p.AgentID)
		root, err2 := ids.Parse(p.ThreadRootID)
		if err1 != nil || err2 != nil {
			return nil
		}
		return s.onRun(ctx, ev, agent, root)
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
	if err != nil || it.HumanTouch || it.Done() {
		return err
	}
	author, err := s.Actors.ActorByID(ctx, ev.ActorID)
	if err != nil || author.Kind != identity.KindHuman {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		it.HumanTouch, it.UpdatedAt = true, s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, it); err != nil {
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

// onRun counts an agent run in a plan's threads against the plan's run
// budget (14): at 80% a notice in the plan's thread, at 100% the plan
// pauses (no new assignment; the plan's grant is suspended).
func (s *Service) onRun(ctx context.Context, ev eventlog.Event, agentID, root ids.ID) error {
	planID := ids.Nil
	if it, err := s.Store.GetItemByThread(ctx, ev.WorkspaceID, root); err == nil {
		planID = it.PlanID
	} else if !errors.Is(err, db.ErrNotFound) {
		return err
	}
	by := identity.Actor{ID: agentID, WorkspaceID: ev.WorkspaceID, Kind: identity.KindAgent}
	if planID == ids.Nil {
		list, err := s.Store.RunsWithAgent(ctx, ev.WorkspaceID, agentID)
		if err != nil {
			return err
		}
		for _, r := range list {
			p, err := s.Plans.Get(ctx, by, r.PlanID)
			if err != nil {
				return err
			}
			if p.ThreadRootID == root {
				planID = p.ID
				break
			}
		}
	}
	if planID == ids.Nil {
		return nil
	}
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
		if err := s.Store.UpdateRun(ctx, r); err != nil {
			return nil, err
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
		if pause {
			if _, err := s.Plans.Advance(ctx, by, p.ID, p.State, plans.StatePaused); err != nil {
				return nil, err
			}
		}
		return []eventlog.Event{ev2}, nil
	})
}
