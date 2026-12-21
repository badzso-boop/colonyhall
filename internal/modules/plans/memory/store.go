// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package memory is the in-memory plans.Store (tests, make run-mem).
package memory

import (
	"cmp"
	"context"
	"slices"
	"sync"

	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store keeps plans in memory.
type Store struct {
	mu        sync.RWMutex
	plans     map[ids.ID]plans.Plan
	revisions []plans.Revision
	requests  map[ids.ID]plans.DeleteRequest
}

var _ plans.Store = (*Store)(nil)

// New returns an empty store.
func New() *Store {
	return &Store{plans: map[ids.ID]plans.Plan{}, requests: map[ids.ID]plans.DeleteRequest{}}
}

func cloneRev(r plans.Revision) plans.Revision {
	r.Problems = slices.Clone(r.Problems)
	return r
}

func cloneReq(r plans.DeleteRequest) plans.DeleteRequest {
	r.BlockIDs = slices.Clone(r.BlockIDs)
	return r
}

// NextNumber implements plans.Store.
func (s *Store) NextNumber(_ context.Context, ws ids.ID) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, p := range s.plans {
		if p.WorkspaceID == ws {
			n = max(n, p.Number)
		}
	}
	return n + 1, nil
}

// Insert implements plans.Store.
func (s *Store) Insert(_ context.Context, p plans.Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.plans {
		if o.ID == p.ID || (o.WorkspaceID == p.WorkspaceID && o.Number == p.Number) {
			return db.ErrConflict
		}
	}
	s.plans[p.ID] = p
	return nil
}

// UpdateState implements plans.Store.
func (s *Store) UpdateState(_ context.Context, p plans.Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.plans[p.ID]
	if !ok || o.WorkspaceID != p.WorkspaceID {
		return db.ErrNotFound
	}
	o.State, o.PausedFrom, o.PlanBranch, o.ReadyProposedAt, o.ReadyAt, o.ReadyBy, o.UpdatedAt =
		p.State, p.PausedFrom, p.PlanBranch, p.ReadyProposedAt, p.ReadyAt, p.ReadyBy, p.UpdatedAt
	s.plans[p.ID] = o
	return nil
}

// SetProject implements plans.Store.
func (s *Store) SetProject(_ context.Context, p plans.Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.plans[p.ID]
	if !ok || o.WorkspaceID != p.WorkspaceID {
		return db.ErrNotFound
	}
	o.ProjectID, o.UpdatedAt = p.ProjectID, p.UpdatedAt
	s.plans[p.ID] = o
	return nil
}

// Get implements plans.Store.
func (s *Store) Get(_ context.Context, ws, id ids.ID) (plans.Plan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.plans[id]
	if !ok || p.WorkspaceID != ws {
		return plans.Plan{}, db.ErrNotFound
	}
	return p, nil
}

// GetByNumber implements plans.Store.
func (s *Store) GetByNumber(_ context.Context, ws ids.ID, number int) (plans.Plan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.plans {
		if p.WorkspaceID == ws && p.Number == number {
			return p, nil
		}
	}
	return plans.Plan{}, db.ErrNotFound
}

// ThreadTaken implements plans.Store.
func (s *Store) ThreadTaken(_ context.Context, ws, threadRootID ids.ID) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.plans {
		if p.WorkspaceID == ws && p.ThreadRootID == threadRootID {
			return true, nil
		}
	}
	return false, nil
}

// List implements plans.Store.
func (s *Store) List(_ context.Context, ws ids.ID, state string, limit int) ([]plans.Plan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []plans.Plan{}
	for _, p := range s.plans {
		if p.WorkspaceID == ws && (state == "" || p.State == state) {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b plans.Plan) int { return cmp.Compare(b.Number, a.Number) })
	return out[:min(len(out), limit)], nil
}

// InsertRevision implements plans.Store.
func (s *Store) InsertRevision(_ context.Context, r plans.Revision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.revisions {
		if o.ID == r.ID || (o.PlanID == r.PlanID && o.Revision == r.Revision) {
			return db.ErrConflict
		}
	}
	s.revisions = append(s.revisions, cloneRev(r))
	return nil
}

func (s *Store) latest(ws, planID ids.ID, onlyValid bool) (plans.Revision, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best *plans.Revision
	for i, r := range s.revisions {
		if r.WorkspaceID == ws && r.PlanID == planID && (!onlyValid || r.Valid) && (best == nil || r.Revision > best.Revision) {
			best = &s.revisions[i]
		}
	}
	if best == nil {
		return plans.Revision{}, db.ErrNotFound
	}
	return cloneRev(*best), nil
}

// LatestRevision implements plans.Store.
func (s *Store) LatestRevision(_ context.Context, ws, planID ids.ID) (plans.Revision, error) {
	return s.latest(ws, planID, false)
}

// LatestValidRevision implements plans.Store.
func (s *Store) LatestValidRevision(_ context.Context, ws, planID ids.ID) (plans.Revision, error) {
	return s.latest(ws, planID, true)
}

// GetRevision implements plans.Store.
func (s *Store) GetRevision(_ context.Context, ws, planID ids.ID, revision int) (plans.Revision, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.revisions {
		if r.WorkspaceID == ws && r.PlanID == planID && r.Revision == revision {
			return cloneRev(r), nil
		}
	}
	return plans.Revision{}, db.ErrNotFound
}

// ListRevisions implements plans.Store.
func (s *Store) ListRevisions(_ context.Context, ws, planID ids.ID, limit int) ([]plans.Revision, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []plans.Revision{}
	for _, r := range s.revisions {
		if r.WorkspaceID == ws && r.PlanID == planID {
			r = cloneRev(r)
			r.Content = ""
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b plans.Revision) int { return cmp.Compare(b.Revision, a.Revision) })
	return out[:min(len(out), limit)], nil
}

// InsertDeleteRequest implements plans.Store.
func (s *Store) InsertDeleteRequest(_ context.Context, r plans.DeleteRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.requests[r.ID]; dup {
		return db.ErrConflict
	}
	s.requests[r.ID] = cloneReq(r)
	return nil
}

// DecideDeleteRequest implements plans.Store.
func (s *Store) DecideDeleteRequest(_ context.Context, r plans.DeleteRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.requests[r.ID]
	if !ok || o.WorkspaceID != r.WorkspaceID {
		return db.ErrNotFound
	}
	if o.State != plans.RequestPending {
		return db.ErrConflict
	}
	o.State, o.DecidedBy, o.DecidedAt = r.State, r.DecidedBy, r.DecidedAt
	s.requests[r.ID] = o
	return nil
}

// GetDeleteRequest implements plans.Store.
func (s *Store) GetDeleteRequest(_ context.Context, ws, id ids.ID) (plans.DeleteRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.requests[id]
	if !ok || r.WorkspaceID != ws {
		return plans.DeleteRequest{}, db.ErrNotFound
	}
	return cloneReq(r), nil
}

// ListPendingDeleteRequests implements plans.Store.
func (s *Store) ListPendingDeleteRequests(_ context.Context, ws ids.ID) ([]plans.DeleteRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []plans.DeleteRequest{}
	for _, r := range s.requests {
		if r.WorkspaceID == ws && r.State == plans.RequestPending {
			out = append(out, cloneReq(r))
		}
	}
	slices.SortFunc(out, func(a, b plans.DeleteRequest) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}

// ListDeleteRequests implements plans.Store.
func (s *Store) ListDeleteRequests(_ context.Context, ws, planID ids.ID) ([]plans.DeleteRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []plans.DeleteRequest{}
	for _, r := range s.requests {
		if r.WorkspaceID == ws && r.PlanID == planID {
			out = append(out, cloneReq(r))
		}
	}
	slices.SortFunc(out, func(a, b plans.DeleteRequest) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}
