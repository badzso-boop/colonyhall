// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package memory is the in-memory testruns.Store.
package memory

import (
	"context"
	"slices"
	"sync"

	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements testruns.Store in memory.
type Store struct {
	mu          sync.RWMutex
	runs        []testruns.Run
	cases       []testruns.CaseResult
	attachments []testruns.RunAttachment
}

var _ testruns.Store = (*Store)(nil)

// New returns an empty store.
func New() *Store { return &Store{} }

// InsertRun implements testruns.Store.
func (s *Store) InsertRun(_ context.Context, r testruns.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.runs {
		if x.ID == r.ID {
			return db.ErrConflict
		}
	}
	s.runs = append(s.runs, r)
	return nil
}

// UpdateRun implements testruns.Store: only the state fields change.
func (s *Store) UpdateRun(_ context.Context, r testruns.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.runs {
		if x.ID == r.ID && x.WorkspaceID == r.WorkspaceID {
			x.Status, x.ExitCode, x.Counts, x.DurationMS = r.Status, r.ExitCode, r.Counts, r.DurationMS
			x.RunnerID, x.StartedAt, x.FinishedAt = r.RunnerID, r.StartedAt, r.FinishedAt
			s.runs[i] = x
			return nil
		}
	}
	return db.ErrNotFound
}

// GetRun implements testruns.Store.
func (s *Store) GetRun(_ context.Context, workspaceID, id ids.ID) (testruns.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, x := range s.runs {
		if x.ID == id && x.WorkspaceID == workspaceID {
			return x, nil
		}
	}
	return testruns.Run{}, db.ErrNotFound
}

// GetRunForUpdate implements testruns.Store (the memory transaction runner
// already serialises writers).
func (s *Store) GetRunForUpdate(ctx context.Context, workspaceID, id ids.ID) (testruns.Run, error) {
	return s.GetRun(ctx, workspaceID, id)
}

// ListRuns implements testruns.Store.
func (s *Store) ListRuns(_ context.Context, workspaceID ids.ID, f testruns.ListFilter) ([]testruns.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []testruns.Run
	for i := len(s.runs) - 1; i >= 0; i-- {
		r := s.runs[i]
		if r.WorkspaceID != workspaceID ||
			(f.ProjectID != ids.Nil && r.ProjectID != f.ProjectID) ||
			(f.PlanID != ids.Nil && r.PlanID != f.PlanID) ||
			(f.WorkItemID != ids.Nil && r.WorkItemID != f.WorkItemID) ||
			(f.HostID != ids.Nil && r.HostID != f.HostID) ||
			(f.Commit != "" && r.Commit != f.Commit) ||
			(f.Status != "" && r.Status != f.Status) {
			continue
		}
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b testruns.Run) int { return b.CreatedAt.Compare(a.CreatedAt) })
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

// InsertCases implements testruns.Store.
func (s *Store) InsertCases(_ context.Context, cases []testruns.CaseResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[[3]string]bool{}
	for _, c := range s.cases {
		seen[[3]string{c.RunID.String(), c.File, c.Name}] = true
	}
	for _, c := range cases {
		k := [3]string{c.RunID.String(), c.File, c.Name}
		if seen[k] {
			return db.ErrConflict
		}
		seen[k] = true
	}
	s.cases = append(s.cases, cases...)
	return nil
}

// ListCases implements testruns.Store.
func (s *Store) ListCases(_ context.Context, workspaceID, runID ids.ID) ([]testruns.CaseResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []testruns.CaseResult
	for _, c := range s.cases {
		if c.RunID == runID && c.WorkspaceID == workspaceID {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b testruns.CaseResult) int { return a.Seq - b.Seq })
	return out, nil
}

// CountCases implements testruns.Store.
func (s *Store) CountCases(ctx context.Context, workspaceID, runID ids.ID) (testruns.Counts, error) {
	cases, _ := s.ListCases(ctx, workspaceID, runID)
	var c testruns.Counts
	for _, x := range cases {
		c.Total++
		switch x.Status {
		case testruns.CasePassed:
			c.Passed++
		case testruns.CaseFailed:
			c.Failed++
		case testruns.CaseSkipped:
			c.Skipped++
		}
	}
	return c, nil
}

// FlakyCases implements testruns.Store.
func (s *Store) FlakyCases(_ context.Context, workspaceID, projectID ids.ID, level testruns.Level, commit string) ([]testruns.CaseKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	runs := map[ids.ID]bool{}
	for _, r := range s.runs {
		if r.WorkspaceID == workspaceID && r.ProjectID == projectID && r.Level == level && r.Commit == commit {
			runs[r.ID] = true
		}
	}
	type seen struct{ failed, passed bool }
	outcomes := map[testruns.CaseKey]*seen{}
	for _, c := range s.cases {
		if !runs[c.RunID] {
			continue
		}
		k := testruns.CaseKey{File: c.File, Name: c.Name}
		o := outcomes[k]
		if o == nil {
			o = &seen{}
			outcomes[k] = o
		}
		o.failed = o.failed || c.Status == testruns.CaseFailed
		o.passed = o.passed || c.Status == testruns.CasePassed
	}
	var out []testruns.CaseKey
	for k, o := range outcomes {
		if o.failed && o.passed {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b testruns.CaseKey) int {
		if a.File != b.File {
			if a.File < b.File {
				return -1
			}
			return 1
		}
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return out, nil
}

// QueuedForHost implements testruns.Store.
func (s *Store) QueuedForHost(_ context.Context, workspaceID, hostID ids.ID) ([]testruns.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []testruns.Run
	for _, r := range s.runs {
		if r.WorkspaceID == workspaceID && r.HostID == hostID && r.Status == testruns.StatusQueued {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b testruns.Run) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// InsertAttachment implements testruns.Store.
func (s *Store) InsertAttachment(_ context.Context, a testruns.RunAttachment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.attachments {
		if x.RunID == a.RunID && x.FileID == a.FileID {
			return db.ErrConflict
		}
	}
	s.attachments = append(s.attachments, a)
	return nil
}

// AttachmentFileIDs implements testruns.Store.
func (s *Store) AttachmentFileIDs(_ context.Context, workspaceID, runID ids.ID) ([]ids.ID, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []ids.ID
	for _, a := range s.attachments {
		if a.WorkspaceID == workspaceID && a.RunID == runID {
			out = append(out, a.FileID)
		}
	}
	return out, nil
}
