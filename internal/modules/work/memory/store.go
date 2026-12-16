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
	mu           sync.RWMutex
	runs         map[ids.ID]work.Run
	items        map[ids.ID]work.Item
	events       []work.Event
	wsBudgets    map[ids.ID]work.WorkspaceBudget
	acctBudgets  map[string]work.AccountBudget
	agentAccts   map[ids.ID]work.AgentAccount
	overrides    []work.BudgetOverride
	dailyMetrics map[string]work.BudgetDaily
	sigs         []work.Signal
	baselines    []work.ABBaseline
	reports      []work.TestReport
	acceptances  []work.Acceptance
}

var _ work.Store = (*Store)(nil)

// New returns an empty store.
func New() *Store {
	return &Store{
		runs:         map[ids.ID]work.Run{},
		items:        map[ids.ID]work.Item{},
		wsBudgets:    map[ids.ID]work.WorkspaceBudget{},
		acctBudgets:  map[string]work.AccountBudget{},
		agentAccts:   map[ids.ID]work.AgentAccount{},
		dailyMetrics: map[string]work.BudgetDaily{},
	}
}

func cloneRun(r work.Run) work.Run {
	r.WorkerIDs = slices.Clone(r.WorkerIDs)
	r.ReviewerIDs = slices.Clone(r.ReviewerIDs)
	if r.ReviewerIDs == nil {
		r.ReviewerIDs = []ids.ID{}
	}
	r.TesterIDs = slices.Clone(r.TesterIDs)
	if r.TesterIDs == nil {
		r.TesterIDs = []ids.ID{}
	}
	r.FinalPRs = slices.Clone(r.FinalPRs)
	if r.FinalPRs == nil {
		r.FinalPRs = []work.FinalPR{}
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
	r.Version = 0 // a new run starts at version 0, as in Postgres
	s.runs[r.PlanID] = cloneRun(r)
	return nil
}

// UpdateRun implements work.Store.
func (s *Store) UpdateRun(_ context.Context, r *work.Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.runs[r.PlanID]
	if !ok || o.WorkspaceID != r.WorkspaceID {
		return db.ErrNotFound
	}
	if o.Version != r.Version {
		return db.ErrConflict
	}
	o.RunsUsed, o.BudgetWarned, o.BreakdownState, o.BreakdownNote = r.RunsUsed, r.BudgetWarned, r.BreakdownState, r.BreakdownNote
	o.BreakdownProposedAt, o.BreakdownApprovedBy, o.BreakdownApprovedAt, o.UpdatedAt = r.BreakdownProposedAt, r.BreakdownApprovedBy, r.BreakdownApprovedAt, r.UpdatedAt
	o.FinalPRNumber, o.FinalPRURL, o.DigestAt = r.FinalPRNumber, r.FinalPRURL, r.DigestAt
	o.AcceptedAt, o.AcceptedBy, o.ClosedAt = r.AcceptedAt, r.AcceptedBy, r.ClosedAt
	o.APIBranch, o.APIPRNumber, o.APIPRURL, o.APIPRReported = r.APIBranch, r.APIPRNumber, r.APIPRURL, r.APIPRReported
	o.FinalPRs = slices.Clone(r.FinalPRs)
	if o.FinalPRs == nil {
		o.FinalPRs = []work.FinalPR{}
	}
	o.TesterIDs = slices.Clone(r.TesterIDs) // a human may replace the testers (SetTesters)
	if o.TesterIDs == nil {
		o.TesterIDs = []ids.ID{}
	}
	o.Version++
	r.Version = o.Version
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
	it.Version = 0 // a new item starts at version 0, as in Postgres
	s.items[it.ID] = cloneItem(it)
	return nil
}

// UpdateItem implements work.Store.
func (s *Store) UpdateItem(_ context.Context, it *work.Item) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateItem(it, nil)
}

// MoveItem implements work.Store.
func (s *Store) MoveItem(_ context.Context, it *work.Item, from string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateItem(it, &from)
}

// updateItem writes it under s.mu while the stored version is it.Version
// (and, with from, the stored state is from), and bumps the version.
func (s *Store) updateItem(it *work.Item, from *string) error {
	o, ok := s.items[it.ID]
	if !ok || o.WorkspaceID != it.WorkspaceID {
		return db.ErrNotFound
	}
	if o.Version != it.Version || (from != nil && o.State != *from) {
		return db.ErrConflict
	}
	w := *it
	w.PlanID, w.Number, w.CreatedBy, w.CreatedAt, w.Kind, w.Version = o.PlanID, o.Number, o.CreatedBy, o.CreatedAt, o.Kind, o.Version+1
	s.items[w.ID] = cloneItem(w)
	it.Version = w.Version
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

func clonePtrTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

func clonePtrID(id *ids.ID) *ids.ID {
	if id == nil {
		return nil
	}
	cp := *id
	return &cp
}

func cloneAccountBudget(a work.AccountBudget) work.AccountBudget {
	a.HostID = clonePtrID(a.HostID)
	a.FiveHourResetsAt = clonePtrTime(a.FiveHourResetsAt)
	a.SevenDayResetsAt = clonePtrTime(a.SevenDayResetsAt)
	return a
}

func acctMapKey(ws ids.ID, accountKey string) string {
	return ws.String() + "|" + accountKey
}

func dailyMapKey(ws ids.ID, day, accountKey string, planKey ids.ID) string {
	return ws.String() + "|" + day + "|" + accountKey + "|" + planKey.String()
}

// GetWorkspaceBudget implements work.Store.
func (s *Store) GetWorkspaceBudget(_ context.Context, ws ids.ID) (work.WorkspaceBudget, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.wsBudgets[ws]
	if !ok {
		return work.WorkspaceBudget{}, db.ErrNotFound
	}
	b.UpdatedBy = clonePtrID(b.UpdatedBy)
	return b, nil
}

// UpsertWorkspaceBudget implements work.Store.
func (s *Store) UpsertWorkspaceBudget(_ context.Context, b work.WorkspaceBudget) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b.UpdatedBy = clonePtrID(b.UpdatedBy)
	s.wsBudgets[b.WorkspaceID] = b
	return nil
}

// ListAccountBudgets implements work.Store.
func (s *Store) ListAccountBudgets(_ context.Context, ws ids.ID) ([]work.AccountBudget, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.AccountBudget{}
	for _, a := range s.acctBudgets {
		if a.WorkspaceID == ws {
			out = append(out, cloneAccountBudget(a))
		}
	}
	slices.SortFunc(out, func(a, b work.AccountBudget) int {
		return cmp.Or(strings.Compare(a.Label, b.Label), strings.Compare(a.AccountKey, b.AccountKey))
	})
	return out, nil
}

// ListAllAccountBudgets implements work.Store.
func (s *Store) ListAllAccountBudgets(_ context.Context) ([]work.AccountBudget, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]work.AccountBudget, 0, len(s.acctBudgets))
	for _, a := range s.acctBudgets {
		out = append(out, cloneAccountBudget(a))
	}
	slices.SortFunc(out, func(a, b work.AccountBudget) int {
		return cmp.Or(strings.Compare(a.WorkspaceID.String(), b.WorkspaceID.String()), strings.Compare(a.AccountKey, b.AccountKey))
	})
	return out, nil
}

// GetAccountBudget implements work.Store.
func (s *Store) GetAccountBudget(_ context.Context, ws ids.ID, accountKey string) (work.AccountBudget, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.acctBudgets[acctMapKey(ws, accountKey)]
	if !ok {
		return work.AccountBudget{}, db.ErrNotFound
	}
	return cloneAccountBudget(a), nil
}

// UpsertAccountBudget implements work.Store.
func (s *Store) UpsertAccountBudget(_ context.Context, a work.AccountBudget) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acctBudgets[acctMapKey(a.WorkspaceID, a.AccountKey)] = cloneAccountBudget(a)
	return nil
}

// ListAgentAccounts implements work.Store.
func (s *Store) ListAgentAccounts(_ context.Context, ws ids.ID) ([]work.AgentAccount, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.AgentAccount{}
	for _, a := range s.agentAccts {
		if a.WorkspaceID == ws {
			a.UpdatedBy = clonePtrID(a.UpdatedBy)
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b work.AgentAccount) int { return strings.Compare(a.AgentID.String(), b.AgentID.String()) })
	return out, nil
}

// UpsertAgentAccount implements work.Store.
func (s *Store) UpsertAgentAccount(_ context.Context, a work.AgentAccount) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a.UpdatedBy = clonePtrID(a.UpdatedBy)
	s.agentAccts[a.AgentID] = a
	return nil
}

// DeleteAgentAccount implements work.Store.
func (s *Store) DeleteAgentAccount(_ context.Context, ws, agentID ids.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.agentAccts[agentID]; ok && cur.WorkspaceID == ws {
		delete(s.agentAccts, agentID)
	}
	return nil
}

// InsertBudgetOverride implements work.Store.
func (s *Store) InsertBudgetOverride(_ context.Context, o work.BudgetOverride) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.overrides {
		if existing.ID == o.ID {
			return db.ErrConflict
		}
	}
	o.PlanID = clonePtrID(o.PlanID)
	o.Until = clonePtrTime(o.Until)
	o.DayShares = maps.Clone(o.DayShares)
	s.overrides = append(s.overrides, o)
	return nil
}

// ListBudgetOverrides implements work.Store.
func (s *Store) ListBudgetOverrides(_ context.Context, ws ids.ID, planID *ids.ID, limit int) ([]work.BudgetOverride, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.BudgetOverride{}
	for _, o := range s.overrides {
		if o.WorkspaceID != ws {
			continue
		}
		if planID != nil && o.PlanID != nil && *o.PlanID != *planID {
			continue
		}
		o.PlanID = clonePtrID(o.PlanID)
		o.Until = clonePtrTime(o.Until)
		o.DayShares = maps.Clone(o.DayShares)
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b work.BudgetOverride) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID.String(), a.ID.String())
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ListBudgetDaily implements work.Store.
func (s *Store) ListBudgetDaily(_ context.Context, ws ids.ID, sinceDay string, limit int) ([]work.BudgetDaily, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.BudgetDaily{}
	for _, d := range s.dailyMetrics {
		if d.WorkspaceID == ws && d.Day >= sinceDay {
			d.PlanID = clonePtrID(d.PlanID)
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b work.BudgetDaily) int {
		return cmp.Or(
			strings.Compare(b.Day, a.Day),
			strings.Compare(a.AccountKey, b.AccountKey),
			strings.Compare(a.PlanKey.String(), b.PlanKey.String()),
		)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// AddBudgetDaily implements work.Store.
func (s *Store) AddBudgetDaily(_ context.Context, d work.BudgetDaily) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := dailyMapKey(d.WorkspaceID, d.Day, d.AccountKey, d.PlanKey)
	if cur, ok := s.dailyMetrics[k]; ok {
		cur.UsedPct += d.UsedPct
		cur.OverrunPct += d.OverrunPct
		cur.WaitedItems += d.WaitedItems
		cur.OverrideCount += d.OverrideCount
		cur.UpdatedAt = d.UpdatedAt
		s.dailyMetrics[k] = cur
		return nil
	}
	d.PlanID = clonePtrID(d.PlanID)
	s.dailyMetrics[k] = d
	return nil
}

// ListActiveRuns implements work.Store.
func (s *Store) ListActiveRuns(_ context.Context, ws ids.ID) ([]work.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Run{}
	for _, r := range s.runs {
		if r.WorkspaceID == ws && r.BreakdownState == work.BreakdownApproved {
			out = append(out, cloneRun(r))
		}
	}
	slices.SortFunc(out, func(a, b work.Run) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// ListAllActiveRunWorkspaces implements work.Store.
func (s *Store) ListAllActiveRunWorkspaces(_ context.Context) ([]ids.ID, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[ids.ID]bool{}
	var out []ids.ID
	for _, r := range s.runs {
		if r.BreakdownState == work.BreakdownApproved && !seen[r.WorkspaceID] {
			seen[r.WorkspaceID] = true
			out = append(out, r.WorkspaceID)
		}
	}
	return out, nil
}

// ListRuns implements work.Store.
func (s *Store) ListRuns(_ context.Context, ws ids.ID) ([]work.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Run{}
	for _, r := range s.runs {
		if r.WorkspaceID == ws {
			out = append(out, cloneRun(r))
		}
	}
	slices.SortFunc(out, func(a, b work.Run) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

// ListWorkspaceItems implements work.Store.
func (s *Store) ListWorkspaceItems(_ context.Context, ws ids.ID) ([]work.Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Item{}
	for _, it := range s.items {
		if it.WorkspaceID == ws {
			out = append(out, cloneItem(it))
		}
	}
	slices.SortFunc(out, func(a, b work.Item) int {
		if c := strings.Compare(a.PlanID.String(), b.PlanID.String()); c != 0 {
			return c
		}
		return cmp.Compare(a.Number, b.Number)
	})
	return out, nil
}

// ListPlanEvents implements work.Store.
func (s *Store) ListPlanEvents(_ context.Context, ws, planID ids.ID) ([]work.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	itemIDs := map[ids.ID]bool{}
	for _, it := range s.items {
		if it.WorkspaceID == ws && it.PlanID == planID {
			itemIDs[it.ID] = true
		}
	}
	out := []work.Event{}
	for _, e := range s.events {
		if e.WorkspaceID == ws && itemIDs[e.ItemID] {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b work.Event) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return out, nil
}

// InsertABBaseline implements work.Store.
func (s *Store) InsertABBaseline(_ context.Context, b work.ABBaseline) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ex := range s.baselines {
		if ex.ID == b.ID {
			return db.ErrConflict
		}
	}
	b.ThreadRootID = clonePtrID(b.ThreadRootID)
	s.baselines = append(s.baselines, b)
	return nil
}

// ListABBaselines implements work.Store.
func (s *Store) ListABBaselines(_ context.Context, ws ids.ID) ([]work.ABBaseline, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.ABBaseline{}
	for _, b := range s.baselines {
		if b.WorkspaceID == ws {
			b.ThreadRootID = clonePtrID(b.ThreadRootID)
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b work.ABBaseline) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID.String(), a.ID.String())
	})
	return out, nil
}

func cloneReport(t work.TestReport) work.TestReport {
	t.Steps, t.FileIDs = slices.Clone(t.Steps), slices.Clone(t.FileIDs)
	if t.Steps == nil {
		t.Steps = []work.TestStep{}
	}
	if t.FileIDs == nil {
		t.FileIDs = []ids.ID{}
	}
	return t
}

// InsertTestReport implements work.Store.
func (s *Store) InsertTestReport(_ context.Context, t work.TestReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reports = append(s.reports, cloneReport(t))
	return nil
}

// ListTestReports implements work.Store.
func (s *Store) ListTestReports(_ context.Context, ws, planID ids.ID) ([]work.TestReport, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.TestReport{}
	for _, t := range s.reports {
		if t.WorkspaceID == ws && t.PlanID == planID {
			out = append(out, cloneReport(t))
		}
	}
	slices.SortStableFunc(out, func(a, b work.TestReport) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}

// InsertAcceptance implements work.Store.
func (s *Store) InsertAcceptance(_ context.Context, a work.Acceptance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a.Points = slices.Clone(a.Points)
	s.acceptances = append(s.acceptances, a)
	return nil
}

// ListAcceptances implements work.Store.
func (s *Store) ListAcceptances(_ context.Context, ws, planID ids.ID) ([]work.Acceptance, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Acceptance{}
	for _, a := range s.acceptances {
		if a.WorkspaceID == ws && a.PlanID == planID {
			a.Points = slices.Clone(a.Points)
			if a.Points == nil {
				a.Points = []work.AcceptancePoint{}
			}
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b work.Acceptance) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}

// AcceptedRuns implements work.Store.
func (s *Store) AcceptedRuns(_ context.Context, limit int) ([]work.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Run{}
	for _, r := range s.runs {
		if r.AcceptedAt != nil && r.ClosedAt == nil {
			out = append(out, cloneRun(r))
		}
	}
	slices.SortFunc(out, func(a, b work.Run) int {
		return cmp.Or(a.AcceptedAt.Compare(*b.AcceptedAt), strings.Compare(a.PlanID.String(), b.PlanID.String()))
	})
	return out[:min(len(out), limit)], nil
}

// APIPullRuns implements work.Store.
func (s *Store) APIPullRuns(_ context.Context, limit int) ([]work.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Run{}
	for _, r := range s.runs {
		if r.APIPRNumber > 0 {
			out = append(out, cloneRun(r))
		}
	}
	slices.SortFunc(out, func(a, b work.Run) int {
		return cmp.Or(a.UpdatedAt.Compare(b.UpdatedAt), strings.Compare(a.PlanID.String(), b.PlanID.String()))
	})
	return out[:min(len(out), limit)], nil
}

// FinalRetryRuns implements work.Store.
func (s *Store) FinalRetryRuns(_ context.Context, limit int) ([]work.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []work.Run{}
	for _, r := range s.runs {
		if slices.ContainsFunc(r.FinalPRs, func(f work.FinalPR) bool { return f.Number == 0 }) {
			out = append(out, cloneRun(r))
		}
	}
	slices.SortFunc(out, func(a, b work.Run) int {
		return cmp.Or(a.UpdatedAt.Compare(b.UpdatedAt), strings.Compare(a.PlanID.String(), b.PlanID.String()))
	})
	return out[:min(len(out), limit)], nil
}
