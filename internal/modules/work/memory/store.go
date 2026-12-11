// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package memory is the in-memory work.Store (tests, make run-mem).
package memory

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store keeps the work items in memory.
type Store struct {
	mu     sync.RWMutex
	runs   map[ids.ID]work.Run
	items  map[ids.ID]work.Item
	events []work.Event
	sigs   []work.Signal
}

var _ work.Store = (*Store)(nil)

// New returns an empty store.
func New() *Store {
	return &Store{runs: map[ids.ID]work.Run{}, items: map[ids.ID]work.Item{}}
}

func cloneRun(r work.Run) work.Run {
	r.WorkerIDs = slices.Clone(r.WorkerIDs)
	r.ReviewerIDs = slices.Clone(r.ReviewerIDs)
	if r.ReviewerIDs == nil {
		r.ReviewerIDs = []ids.ID{}
	}
	return r
}

func cloneItem(it work.Item) work.Item {
	if it.Kind == "" {
		it.Kind = work.ItemCode
	}
	it.Refs, it.Areas, it.RuleSections = slices.Clone(it.Refs), slices.Clone(it.Areas), slices.Clone(it.RuleSections)
	it.DependsOn, it.Checklist, it.Findings = slices.Clone(it.DependsOn), slices.Clone(it.Checklist), slices.Clone(it.Findings)
	for _, l := range []*[]string{&it.Refs, &it.Areas, &it.RuleSections} {
		if *l == nil {
			*l = []string{}
		}
	}
	if it.DependsOn == nil {
		it.DependsOn = []ids.ID{}
	}
	if it.Checklist == nil {
		it.Checklist = []work.CheckItem{}
	}
	if it.Findings == nil {
		it.Findings = []work.Finding{}
	}
	return it
}

// InsertRun implements work.Store.
func (s *Store) InsertRun(_ context.Context, r work.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.runs[r.PlanID]; ok {
		return db.ErrConflict
	}
	s.runs[r.PlanID] = cloneRun(r)
	return nil
}

// UpdateRun implements work.Store.
func (s *Store) UpdateRun(_ context.Context, r work.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.runs[r.PlanID]
	if !ok || o.WorkspaceID != r.WorkspaceID {
		return db.ErrNotFound
	}
	o.RunsUsed, o.BudgetWarned, o.BreakdownState, o.BreakdownNote = r.RunsUsed, r.BudgetWarned, r.BreakdownState, r.BreakdownNote
	o.BreakdownProposedAt, o.BreakdownApprovedBy, o.BreakdownApprovedAt, o.UpdatedAt = r.BreakdownProposedAt, r.BreakdownApprovedBy, r.BreakdownApprovedAt, r.UpdatedAt
	o.FinalPRNumber, o.FinalPRURL, o.DigestAt = r.FinalPRNumber, r.FinalPRURL, r.DigestAt
	s.runs[r.PlanID] = o
	return nil
}

// GetRun implements work.Store.
func (s *Store) GetRun(_ context.Context, ws, planID ids.ID) (work.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.runs[planID]
	if !ok || r.WorkspaceID != ws {
		return work.Run{}, db.ErrNotFound
	}
	return cloneRun(r), nil
}

// RunsWithAgent implements work.Store.
func (s *Store) RunsWithAgent(_ context.Context, ws, agentID ids.ID) ([]work.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Run{}
	for _, r := range s.runs {
		if r.WorkspaceID == ws && r.Participant(agentID) {
			out = append(out, cloneRun(r))
		}
	}
	slices.SortFunc(out, func(a, b work.Run) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// InsertItem implements work.Store.
func (s *Store) InsertItem(_ context.Context, it work.Item) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.items {
		if o.ID == it.ID || (o.PlanID == it.PlanID && o.Number == it.Number) {
			return db.ErrConflict
		}
	}
	s.items[it.ID] = cloneItem(it)
	return nil
}

// UpdateItem implements work.Store.
func (s *Store) UpdateItem(_ context.Context, it work.Item) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.items[it.ID]
	if !ok || o.WorkspaceID != it.WorkspaceID {
		return db.ErrNotFound
	}
	it.PlanID, it.Number, it.CreatedBy, it.CreatedAt, it.Kind = o.PlanID, o.Number, o.CreatedBy, o.CreatedAt, o.Kind
	s.items[it.ID] = cloneItem(it)
	return nil
}

// InIntegration implements work.Store.
func (s *Store) InIntegration(_ context.Context, limit int) ([]work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Item{}
	for _, it := range s.items {
		if it.State == work.StateIntegration {
			out = append(out, cloneItem(it))
		}
	}
	slices.SortFunc(out, func(a, b work.Item) int {
		if c := a.UpdatedAt.Compare(b.UpdatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Watched implements work.Store.
func (s *Store) Watched(_ context.Context, limit int) ([]work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Item{}
	for _, it := range s.items {
		if work.WatchedState(it.State) {
			out = append(out, cloneItem(it))
		}
	}
	slices.SortFunc(out, func(a, b work.Item) int {
		if c := a.UpdatedAt.Compare(b.UpdatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// InsertSignal implements work.Store.
func (s *Store) InsertSignal(_ context.Context, sg work.Signal) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.sigs {
		if o.ID == sg.ID {
			return false, db.ErrConflict
		}
		if o.WorkspaceID == sg.WorkspaceID && o.PlanID == sg.PlanID && o.DedupeKey == sg.DedupeKey {
			return false, nil
		}
	}
	s.sigs = append(s.sigs, sg)
	return true, nil
}

// ListSignals implements work.Store.
func (s *Store) ListSignals(_ context.Context, ws, planID ids.ID) ([]work.Signal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Signal{}
	for _, sg := range s.sigs {
		if sg.WorkspaceID == ws && sg.PlanID == planID {
			out = append(out, sg)
		}
	}
	slices.SortStableFunc(out, func(a, b work.Signal) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// DigestDue implements work.Store.
func (s *Store) DigestDue(_ context.Context, before time.Time, limit int) ([]work.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Run{}
	for _, r := range s.runs {
		if r.DigestAt != nil && !r.DigestAt.Before(before) {
			continue
		}
		for _, sg := range s.sigs {
			if sg.WorkspaceID == r.WorkspaceID && sg.PlanID == r.PlanID && sg.Target == work.TargetHuman &&
				(r.DigestAt == nil || sg.CreatedAt.After(*r.DigestAt)) {
				out = append(out, cloneRun(r))
				break
			}
		}
	}
	slices.SortFunc(out, func(a, b work.Run) int { return strings.Compare(a.PlanID.String(), b.PlanID.String()) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// GetItem implements work.Store.
func (s *Store) GetItem(_ context.Context, ws, id ids.ID) (work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it, ok := s.items[id]
	if !ok || it.WorkspaceID != ws {
		return work.Item{}, db.ErrNotFound
	}
	return cloneItem(it), nil
}

func (s *Store) find(ws ids.ID, f func(work.Item) bool) []work.Item {
	out := []work.Item{}
	for _, it := range s.items {
		if it.WorkspaceID == ws && f(it) {
			out = append(out, cloneItem(it))
		}
	}
	slices.SortFunc(out, func(a, b work.Item) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Number, b.Number))
	})
	return out
}

// GetItemByNumber implements work.Store.
func (s *Store) GetItemByNumber(_ context.Context, ws, planID ids.ID, number int) (work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if l := s.find(ws, func(it work.Item) bool { return it.PlanID == planID && it.Number == number }); len(l) > 0 {
		return l[0], nil
	}
	return work.Item{}, db.ErrNotFound
}

// GetItemByThread implements work.Store.
func (s *Store) GetItemByThread(_ context.Context, ws, root ids.ID) (work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if l := s.find(ws, func(it work.Item) bool { return it.ThreadRootID != nil && *it.ThreadRootID == root }); len(l) > 0 {
		return l[0], nil
	}
	return work.Item{}, db.ErrNotFound
}

// ListItems implements work.Store.
func (s *Store) ListItems(_ context.Context, ws, planID ids.ID) ([]work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	l := s.find(ws, func(it work.Item) bool { return it.PlanID == planID })
	slices.SortFunc(l, func(a, b work.Item) int { return cmp.Compare(a.Number, b.Number) })
	return l, nil
}

// ActiveItems implements work.Store.
func (s *Store) ActiveItems(_ context.Context, ws ids.ID) ([]work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.find(ws, func(it work.Item) bool { return it.HoldsAreas() }), nil
}

// ItemsOf implements work.Store.
func (s *Store) ItemsOf(_ context.Context, ws, agentID ids.ID) ([]work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.find(ws, func(it work.Item) bool {
		return it.AssigneeID != nil && *it.AssigneeID == agentID && !it.Done() && it.State != work.StateNew
	}), nil
}

// NextNumber implements work.Store.
func (s *Store) NextNumber(_ context.Context, ws, planID ids.ID) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, it := range s.items {
		if it.WorkspaceID == ws && it.PlanID == planID {
			n = max(n, it.Number)
		}
	}
	return n + 1, nil
}

// InsertEvent implements work.Store.
func (s *Store) InsertEvent(_ context.Context, e work.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.Details = maps.Clone(e.Details)
	s.events = append(s.events, e)
	return nil
}

// ListEvents implements work.Store.
func (s *Store) ListEvents(_ context.Context, ws, itemID ids.ID) ([]work.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Event{}
	for _, e := range s.events {
		if e.WorkspaceID == ws && e.ItemID == itemID {
			e.Details = maps.Clone(e.Details)
			if e.Details == nil {
				e.Details = map[string]any{}
			}
			out = append(out, e)
		}
	}
	return out, nil
}
