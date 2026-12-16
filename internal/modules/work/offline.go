// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// A worker's machine goes offline (4.3 worker_offline_reassign, 7.2): when
// its guard has not shown up for the workspace's OfflineReassign, the
// supervision round hands its item that has not been started (assigned) to
// another worker, and tells the orchestrator once about one that has (the
// work done so far is on the worker's machine and branch; the orchestrator
// decides). The scheduler does not pick a worker that has been offline that
// long. An agent without a machine is never offline here.

// guardOffline reports whether the agent's guard is offline, and its last
// sign of life (zero: never seen, or the machine is gone or revoked).
func (s *Service) guardOffline(ctx context.Context, agentID ids.ID) (bool, time.Time, error) {
	if s.Hosts == nil {
		return false, time.Time{}, nil
	}
	a, err := s.Hosts.Assignment(ctx, agentID)
	if errors.Is(err, db.ErrNotFound) {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	h, err := s.Hosts.HostByID(ctx, a.HostID)
	if errors.Is(err, db.ErrNotFound) {
		return true, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	if h.State != hosts.StateApproved || h.LastSeenAt == nil {
		return true, time.Time{}, nil
	}
	if s.Clock.Now().Sub(*h.LastSeenAt) <= hosts.OnlineWindow {
		return false, *h.LastSeenAt, nil
	}
	return true, *h.LastSeenAt, nil
}

// offlineFor returns how long the agent's guard has been offline, counted
// from the later of its last sign of life and from (when the agent got the
// item); 0 when it is online or has no machine.
func (s *Service) offlineFor(ctx context.Context, agentID ids.ID, from time.Time) (time.Duration, error) {
	off, last, err := s.guardOffline(ctx, agentID)
	if err != nil || !off {
		return 0, err
	}
	if last.After(from) {
		from = last
	}
	return max(s.Clock.Now().Sub(from), 0), nil
}

// longOffline reports whether the scheduler should pass over the worker:
// its guard has been offline for the workspace's OfflineReassign.
func (s *Service) longOffline(ctx context.Context, cfg SupervisorSettings, agentID ids.ID) (bool, error) {
	if cfg.OfflineReassign <= 0 {
		return false, nil
	}
	off, last, err := s.guardOffline(ctx, agentID)
	if err != nil || !off {
		return false, err
	}
	return last.IsZero() || s.Clock.Now().Sub(last) >= cfg.OfflineReassign, nil
}

// superviseOffline checks the assignee of a running plan's busy item. It
// returns true when it handed the item to another worker (the item is no
// longer the caller's to check).
func (s *Service) superviseOffline(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item) (bool, int, error) {
	cfg := s.supervisor(ctx, it.WorkspaceID)
	if cfg.OfflineReassign <= 0 || it.AssigneeID == nil || !it.Busy() {
		return false, 0, nil
	}
	from := it.UpdatedAt
	if it.AssignedAt != nil {
		from = *it.AssignedAt
	}
	off, err := s.offlineFor(ctx, *it.AssigneeID, from)
	if err != nil || off < cfg.OfflineReassign {
		return false, 0, err
	}
	worker, err := s.Actors.ActorByID(ctx, *it.AssigneeID)
	if err != nil {
		return false, 0, err
	}
	ref := Ref(p.Number, it.Number)
	if it.State != StateAssigned {
		note := fmt.Sprintf("The machine of @%s has been offline for %s; %s is started (state %s), so it stays with them. "+
			"Wait for the machine, or move the item back to new to hand it to another worker (the work so far is on %s).",
			worker.Handle, off.Truncate(time.Minute), ref, it.State, it.Branch)
		// Once per outage: the key holds when it began.
		var ok bool
		err := s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
			var err error
			ok, err = s.signal(ctx, by, p, r, &it, SignalOffline, fmt.Sprintf("offline:%s:%s:%d", it.ID, worker.ID, s.Clock.Now().Add(-off).Unix()),
				TargetOrchestrator, note)
			return nil, err
		})
		if err != nil || !ok {
			return false, 0, err
		}
		return false, 1, nil
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		cur, err := s.Store.GetItem(ctx, it.WorkspaceID, it.ID) // fresh, in the transaction
		if err != nil {
			return nil, err
		}
		if cur.State != StateAssigned || cur.AssigneeID == nil || *cur.AssigneeID != worker.ID {
			return nil, nil
		}
		oldThread := cur.ThreadRootID
		note := fmt.Sprintf("the machine of @%s was offline for %s", worker.Handle, off.Truncate(time.Minute))
		cur.State, cur.AssigneeID, cur.AssignedAt, cur.UpdatedAt = StateNew, nil, nil, s.Clock.Now()
		evs, err := s.moved(ctx, by, p, cur, StateAssigned, note, map[string]any{"worker_id": worker.ID.String()})
		if err != nil {
			return nil, err
		}
		if oldThread != nil {
			// The worker reads this first when its machine is back: the
			// item is no longer theirs.
			// A system message reaches nobody by itself: the old worker gets
			// its own inbox item, as before through the thread.
			body := fmt.Sprintf("@%s %s went to another worker: %s. Do not work on it.", worker.Handle, ref, note)
			m, err := s.Conversation.PostSystemMessage(ctx, r.WorkspaceID, p.ChannelID, *oldThread, r.ApprovedBy, body, nil)
			if err != nil {
				return nil, err
			}
			if err := s.wake(ctx, r, m, r.ApprovedBy, worker.ID); err != nil {
				return nil, err
			}
		}
		more, err := s.schedule(ctx, p, r, by)
		if err != nil {
			return nil, err
		}
		return append(evs, more...), nil
	})
	if err != nil {
		return false, 0, err
	}
	return true, 1, nil
}
