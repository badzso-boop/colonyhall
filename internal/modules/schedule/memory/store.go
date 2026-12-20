// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package memory is the in-memory reference implementation of schedule.Store.
package memory

import (
	"bytes"
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"colonyhall/internal/modules/schedule"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements schedule.Store in memory.
type Store struct {
	mu   sync.Mutex
	all  map[ids.ID]schedule.Schedule
	runs map[ids.ID]schedule.Run
}

// New returns an empty store.
func New() *Store {
	return &Store{all: map[ids.ID]schedule.Schedule{}, runs: map[ids.ID]schedule.Run{}}
}

// Create stores a schedule.
func (s *Store) Create(_ context.Context, sc schedule.Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all[sc.ID] = sc
	return nil
}

// ByID loads a schedule.
func (s *Store) ByID(_ context.Context, id ids.ID) (schedule.Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.all[id]
	if !ok {
		return sc, db.ErrNotFound
	}
	return sc, nil
}

func sorted(list []schedule.Schedule) {
	sort.Slice(list, func(i, j int) bool {
		if !list[i].NextRunAt.Equal(list[j].NextRunAt) {
			return list[i].NextRunAt.Before(list[j].NextRunAt)
		}
		return bytes.Compare(list[i].ID[:], list[j].ID[:]) < 0
	})
}

// List lists a workspace's schedules by next run.
func (s *Store) List(_ context.Context, workspaceID ids.ID) ([]schedule.Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []schedule.Schedule
	for _, sc := range s.all {
		if sc.WorkspaceID == workspaceID {
			out = append(out, sc)
		}
	}
	sorted(out)
	return out, nil
}

// Due lists active schedules due at now.
func (s *Store) Due(_ context.Context, now time.Time, limit int, skip []ids.ID) ([]schedule.Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []schedule.Schedule
	for _, sc := range s.all {
		if sc.State == schedule.StateActive && !sc.NextRunAt.After(now) && !slices.Contains(skip, sc.WorkspaceID) {
			out = append(out, sc)
		}
	}
	sorted(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Claim moves a due run on, once.
func (s *Store) Claim(_ context.Context, id ids.ID, dueAt, next time.Time, state string, at time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.all[id]
	if !ok || sc.State != schedule.StateActive || !sc.NextRunAt.Equal(dueAt) {
		return false, nil
	}
	sc.NextRunAt, sc.State, sc.LastRunAt = next, state, &at
	sc.RunCount++
	s.all[id] = sc
	return true, nil
}

// Record stores a run's outcome.
func (s *Store) Record(_ context.Context, id, messageID ids.ID, runErr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.all[id]
	if !ok {
		return db.ErrNotFound
	}
	sc.LastMessageID, sc.LastError = messageID, runErr
	s.all[id] = sc
	return nil
}

// RecordManualRun stores a run-now outcome without changing next_run_at or state.
func (s *Store) RecordManualRun(_ context.Context, id ids.ID, at time.Time, messageID ids.ID, runErr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.all[id]
	if !ok {
		return db.ErrNotFound
	}
	sc.LastRunAt = &at
	sc.LastMessageID = messageID
	sc.LastError = runErr
	sc.RunCount++
	s.all[id] = sc
	return nil
}

// Update replaces editable schedule fields and next_run_at.
func (s *Store) Update(_ context.Context, upd schedule.Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.all[upd.ID]
	if !ok {
		return db.ErrNotFound
	}
	sc.ChannelID = upd.ChannelID
	sc.ThreadRootID = upd.ThreadRootID
	sc.Body = upd.Body
	sc.Cron = upd.Cron
	sc.Timezone = upd.Timezone
	sc.CatchUp = upd.CatchUp
	sc.NextRunAt = upd.NextRunAt
	s.all[upd.ID] = sc
	return nil
}

// Resume moves a paused schedule back to active with a freshly computed next_run_at.
func (s *Store) Resume(_ context.Context, id ids.ID, next time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.all[id]
	if !ok {
		return db.ErrNotFound
	}
	sc.State = schedule.StateActive
	sc.NextRunAt = next
	s.all[id] = sc
	return nil
}

// SetFailureState updates consecutive failure tracking.
func (s *Store) SetFailureState(_ context.Context, id ids.ID, consecutive int, notified bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.all[id]
	if !ok {
		return db.ErrNotFound
	}
	sc.ConsecutiveFailures = consecutive
	sc.FailureNotified = notified
	s.all[id] = sc
	return nil
}

// SetState changes a schedule's state.
func (s *Store) SetState(_ context.Context, id ids.ID, state string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.all[id]
	if !ok {
		return db.ErrNotFound
	}
	sc.State = state
	s.all[id] = sc
	return nil
}

// CreateRun stores a run history row.
func (s *Store) CreateRun(_ context.Context, r schedule.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs[r.ID] = r
	return nil
}

// FinishRun marks a run finished with its state, message, and error.
func (s *Store) FinishRun(_ context.Context, id ids.ID, state string, finishedAt time.Time, messageID ids.ID, runErr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok {
		return db.ErrNotFound
	}
	r.State = state
	r.FinishedAt = &finishedAt
	r.MessageID = messageID
	r.Error = runErr
	s.runs[id] = r
	return nil
}

// ListRuns returns up to limit runs for a schedule, newest first.
func (s *Store) ListRuns(_ context.Context, scheduleID ids.ID, limit int) ([]schedule.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []schedule.Run
	for _, r := range s.runs {
		if r.ScheduleID == scheduleID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.After(out[j].StartedAt)
		}
		return bytes.Compare(out[i].ID[:], out[j].ID[:]) > 0
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// DeleteRunsBefore deletes runs started before cutoff.
func (s *Store) DeleteRunsBefore(_ context.Context, cutoff time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for id, r := range s.runs {
		if r.StartedAt.Before(cutoff) {
			delete(s.runs, id)
			n++
		}
	}
	return n, nil
}
