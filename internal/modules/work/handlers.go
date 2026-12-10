// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"encoding/json"
	"errors"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// HandleEvent reacts to the other modules (13.1, 14):
//   - an archived worker's open items go back to new and are reassigned;
//   - a human's message in an item's thread flags the item ("human
//     intervention" on the Tasks tab);
//   - a cancelled plan cancels its open items; a resumed plan schedules.
func (s *Service) HandleEvent(ctx context.Context, ev eventlog.Event) error {
	switch ev.Type {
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
