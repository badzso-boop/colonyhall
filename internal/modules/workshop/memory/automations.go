// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package memory

import (
	"context"
	"sort"
	"time"

	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

func copyAutomation(a workshop.Automation) workshop.Automation {
	if a.Trigger.Message != nil {
		m := *a.Trigger.Message
		a.Trigger.Message = &m
	}
	if a.Trigger.At != nil {
		t := *a.Trigger.At
		a.Trigger.At = &t
	}
	if a.Action.Input != nil {
		a.Action.Input = append([]byte(nil), a.Action.Input...)
	}
	return a
}

// InsertAutomation implements workshop.Store.
func (s *Store) InsertAutomation(_ context.Context, a workshop.Automation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.automations[a.ID] = copyAutomation(a)
	return nil
}

// UpdateAutomation implements workshop.Store.
func (s *Store) UpdateAutomation(_ context.Context, a workshop.Automation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.automations[a.ID]
	if !ok || cur.WorkspaceID != a.WorkspaceID || cur.DeletedAt != nil {
		return db.ErrNotFound
	}
	cur.Title = a.Title
	cur.Trigger = a.Trigger
	cur.Action = a.Action
	cur.Output = a.Output
	cur.UpdatedAt = a.UpdatedAt
	s.automations[a.ID] = copyAutomation(cur)
	return nil
}

// GetAutomation implements workshop.Store.
func (s *Store) GetAutomation(_ context.Context, workspaceID, id ids.ID) (workshop.Automation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.automations[id]
	if !ok || a.WorkspaceID != workspaceID || a.DeletedAt != nil {
		return workshop.Automation{}, db.ErrNotFound
	}
	return copyAutomation(a), nil
}

// ListAutomations implements workshop.Store.
func (s *Store) ListAutomations(_ context.Context, workspaceID ids.ID) ([]workshop.Automation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workshop.Automation
	for _, a := range s.automations {
		if a.WorkspaceID == workspaceID && a.DeletedAt == nil {
			out = append(out, copyAutomation(a))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	return out, nil
}

// SetAutomationState implements workshop.Store.
func (s *Store) SetAutomationState(_ context.Context, workspaceID, id ids.ID, state string, updatedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.automations[id]
	if !ok || a.WorkspaceID != workspaceID || a.DeletedAt != nil {
		return db.ErrNotFound
	}
	a.State = state
	a.UpdatedAt = updatedAt
	s.automations[id] = a
	return nil
}

// RecordAutomationRun implements workshop.Store.
func (s *Store) RecordAutomationRun(_ context.Context, workspaceID, id ids.ID, at time.Time, messageID ids.ID, runErr string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.automations[id]
	if !ok || a.WorkspaceID != workspaceID || a.DeletedAt != nil {
		return db.ErrNotFound
	}
	t := at
	a.LastRunAt = &t
	a.LastMessageID = messageID
	a.LastError = runErr
	a.RunCount++
	s.automations[id] = a
	return nil
}

// SetAutomationFailureState implements workshop.Store.
func (s *Store) SetAutomationFailureState(_ context.Context, workspaceID, id ids.ID, consecutive int, notified bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.automations[id]
	if !ok || a.WorkspaceID != workspaceID || a.DeletedAt != nil {
		return db.ErrNotFound
	}
	a.ConsecutiveFailures = consecutive
	a.FailureNotified = notified
	s.automations[id] = a
	return nil
}

// DeleteAutomation implements workshop.Store.
func (s *Store) DeleteAutomation(_ context.Context, workspaceID, id ids.ID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.automations[id]
	if !ok || a.WorkspaceID != workspaceID || a.DeletedAt != nil {
		return db.ErrNotFound
	}
	t := at
	a.State = workshop.AutoDeleted
	a.DeletedAt = &t
	a.UpdatedAt = t
	s.automations[id] = a
	return nil
}

// GetAutomationByApproval implements workshop.Store.
func (s *Store) GetAutomationByApproval(_ context.Context, workspaceID, approvalID ids.ID) (workshop.Automation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.automations {
		if a.WorkspaceID == workspaceID && a.ApprovalID == approvalID && a.DeletedAt == nil {
			return copyAutomation(a), nil
		}
	}
	return workshop.Automation{}, db.ErrNotFound
}

// CountOpenDraftsByAgent implements workshop.Store.
func (s *Store) CountOpenDraftsByAgent(_ context.Context, workspaceID, agentID ids.ID, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, a := range s.automations {
		if a.WorkspaceID != workspaceID || a.DraftedBy != agentID || a.State != workshop.AutoDraft || a.DeletedAt != nil {
			continue
		}
		if a.ExpiresAt != nil && !a.ExpiresAt.After(now) {
			continue
		}
		n++
	}
	return n, nil
}

// ListAutomationsByDrafter implements workshop.Store.
func (s *Store) ListAutomationsByDrafter(_ context.Context, workspaceID, agentID ids.ID) ([]workshop.Automation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workshop.Automation
	for _, a := range s.automations {
		if a.WorkspaceID == workspaceID && a.DraftedBy == agentID && a.DeletedAt == nil {
			out = append(out, copyAutomation(a))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	return out, nil
}

// ActivateDraftAutomation implements workshop.Store.
func (s *Store) ActivateDraftAutomation(_ context.Context, workspaceID, id, createdBy ids.ID, updatedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.automations[id]
	if !ok || a.WorkspaceID != workspaceID || a.DeletedAt != nil || a.State != workshop.AutoDraft {
		return db.ErrNotFound
	}
	a.CreatedBy = createdBy
	a.State = workshop.AutoActive
	a.DraftOp = ""
	a.ExpiresAt = nil
	a.UpdatedAt = updatedAt
	s.automations[id] = a
	return nil
}

// ExpireDraftAutomations implements workshop.Store.
func (s *Store) ExpireDraftAutomations(_ context.Context, now time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for id, a := range s.automations {
		if a.State == workshop.AutoDraft && a.DeletedAt == nil && a.ExpiresAt != nil && !a.ExpiresAt.After(now) {
			t := now
			a.State = workshop.AutoDeleted
			a.DeletedAt = &t
			a.UpdatedAt = t
			s.automations[id] = a
			n++
		}
	}
	return n, nil
}
