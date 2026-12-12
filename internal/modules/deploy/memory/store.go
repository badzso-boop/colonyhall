// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package memory is the in-memory deploy.Store for unit tests and storetest.
package memory

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements deploy.Store in memory.
type Store struct {
	mu      sync.Mutex
	deploys map[ids.ID]deploy.Request
	logs    map[ids.ID][]deploy.LogEntry
}

var _ deploy.Store = (*Store)(nil)

// New returns an initialized in-memory deploy store.
func New() *Store {
	return &Store{
		deploys: map[ids.ID]deploy.Request{},
		logs:    map[ids.ID][]deploy.LogEntry{},
	}
}

func cloneRequest(r deploy.Request) deploy.Request {
	if r.SecretNames != nil {
		r.SecretNames = append([]string(nil), r.SecretNames...)
	} else {
		r.SecretNames = []string{}
	}
	return r
}

func sameIDPtr(a, b *ids.ID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// Insert stores a new deploy request.
func (s *Store) Insert(_ context.Context, r deploy.Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.deploys[r.ID]; exists {
		return db.ErrConflict
	}
	s.deploys[r.ID] = cloneRequest(r)
	return nil
}

// Update updates mutable fields of an existing deploy request.
func (s *Store) Update(_ context.Context, r deploy.Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.deploys[r.ID]
	if !ok || cur.WorkspaceID != r.WorkspaceID {
		return db.ErrNotFound
	}
	s.deploys[r.ID] = cloneRequest(r)
	return nil
}

// Get fetches one deploy request scoped to workspaceID.
func (s *Store) Get(_ context.Context, workspaceID, id ids.ID) (deploy.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.deploys[id]
	if !ok || r.WorkspaceID != workspaceID {
		return deploy.Request{}, db.ErrNotFound
	}
	return cloneRequest(r), nil
}

// GetForUpdate fetches one deploy request for update.
func (s *Store) GetForUpdate(ctx context.Context, workspaceID, id ids.ID) (deploy.Request, error) {
	return s.Get(ctx, workspaceID, id)
}

// List filters and orders deploy requests newest first.
func (s *Store) List(_ context.Context, workspaceID ids.ID, f deploy.ListFilter) ([]deploy.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []deploy.Request
	for _, r := range s.deploys {
		if r.WorkspaceID != workspaceID {
			continue
		}
		if f.ProjectID != nil && r.ProjectID != *f.ProjectID {
			continue
		}
		if f.EnvironmentID != nil && r.EnvironmentID != *f.EnvironmentID {
			continue
		}
		if f.PlanID != nil && (r.PlanID == nil || *r.PlanID != *f.PlanID) {
			continue
		}
		if f.State != "" && r.State != f.State {
			continue
		}
		out = append(out, cloneRequest(r))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

// ExistsApprovedPlanEnv reports whether a previously approved deploy exists for the environment and plan.
func (s *Store) ExistsApprovedPlanEnv(_ context.Context, workspaceID, envID ids.ID, planID *ids.ID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.deploys {
		if r.WorkspaceID == workspaceID && r.EnvironmentID == envID && sameIDPtr(r.PlanID, planID) && r.ApprovedAt != nil {
			return true, nil
		}
	}
	return false, nil
}

// ExistsActiveForEnv reports whether an active queued/running deploy exists for the environment.
func (s *Store) ExistsActiveForEnv(_ context.Context, workspaceID, envID ids.ID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.deploys {
		if r.WorkspaceID == workspaceID && r.EnvironmentID == envID &&
			(r.State == deploy.StateQueued || r.State == deploy.StateRunning) {
			return true, nil
		}
	}
	return false, nil
}

// QueuedForHost lists queued or teardown-pending deploys for hostID oldest first.
func (s *Store) QueuedForHost(_ context.Context, workspaceID, hostID ids.ID) ([]deploy.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []deploy.Request
	for _, r := range s.deploys {
		if r.WorkspaceID != workspaceID || r.HostID == nil || *r.HostID != hostID {
			continue
		}
		if r.State == deploy.StateQueued || r.TeardownPending {
			out = append(out, cloneRequest(r))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	return out, nil
}

// DueExpire returns running/succeeded deploys whose ExpiresAt <= now across workspaces (system mode).
func (s *Store) DueExpire(_ context.Context, now time.Time) ([]deploy.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []deploy.Request
	for _, r := range s.deploys {
		if r.ExpiresAt != nil && !r.ExpiresAt.After(now) &&
			(r.State == deploy.StateRunning || r.State == deploy.StateSucceeded) {
			out = append(out, cloneRequest(r))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ExpiresAt.Equal(*out[j].ExpiresAt) {
			return out[i].ExpiresAt.Before(*out[j].ExpiresAt)
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	return out, nil
}

// ListAwaitingApproval returns pending human approvals newest first.
func (s *Store) ListAwaitingApproval(ctx context.Context, workspaceID ids.ID) ([]deploy.Request, error) {
	return s.List(ctx, workspaceID, deploy.ListFilter{State: deploy.StateAwaitingApproval, Limit: 200})
}

// InsertLog appends one log entry (append-only).
func (s *Store) InsertLog(_ context.Context, e deploy.LogEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.logs[e.DeployID]
	for _, existing := range cur {
		if existing.Seq == e.Seq {
			return db.ErrConflict
		}
	}
	s.logs[e.DeployID] = append(cur, e)
	return nil
}

// NextLogSeq returns the next 1-based sequence number for deployID.
func (s *Store) NextLogSeq(_ context.Context, workspaceID, deployID ids.ID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maxSeq := 0
	for _, e := range s.logs[deployID] {
		if e.WorkspaceID == workspaceID && e.Seq > maxSeq {
			maxSeq = e.Seq
		}
	}
	return maxSeq + 1, nil
}

// ListLogs returns all log entries for deployID ordered by Seq.
func (s *Store) ListLogs(_ context.Context, workspaceID, deployID ids.ID) ([]deploy.LogEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []deploy.LogEntry
	for _, e := range s.logs[deployID] {
		if e.WorkspaceID == workspaceID {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b deploy.LogEntry) int {
		return a.Seq - b.Seq
	})
	return out, nil
}
