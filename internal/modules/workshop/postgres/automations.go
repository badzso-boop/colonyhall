// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package postgres

import (
	"context"
	"encoding/json"
	"time"

	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/modules/workshop/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

func toAutomation(r sqlcgen.Automation) workshop.Automation {
	a := workshop.Automation{
		ID:                  r.ID,
		WorkspaceID:         r.WorkspaceID,
		CreatedBy:           r.CreatedBy,
		Title:               r.Title,
		State:               r.State,
		RunCount:            int(r.RunCount),
		LastRunAt:           r.LastRunAt,
		LastError:           r.LastError,
		ConsecutiveFailures: int(r.ConsecutiveFailures),
		FailureNotified:     r.FailureNotified,
		DraftOp:             r.DraftOp,
		ExpiresAt:           r.ExpiresAt,
		CreatedAt:           r.CreatedAt,
		UpdatedAt:           r.UpdatedAt,
		DeletedAt:           r.DeletedAt,
	}
	if r.DraftedBy != nil {
		a.DraftedBy = *r.DraftedBy
	}
	if r.LastMessageID != nil {
		a.LastMessageID = *r.LastMessageID
	}
	if r.TargetAutomationID != nil {
		a.TargetAutomationID = *r.TargetAutomationID
	}
	if r.ApprovalID != nil {
		a.ApprovalID = *r.ApprovalID
	}
	_ = json.Unmarshal(r.Trigger, &a.Trigger)
	_ = json.Unmarshal(r.Action, &a.Action)
	_ = json.Unmarshal(r.Output, &a.Output)
	return a
}

// InsertAutomation implements workshop.Store.
func (s *Store) InsertAutomation(ctx context.Context, a workshop.Automation) error {
	tr, err := json.Marshal(a.Trigger)
	if err != nil {
		return err
	}
	ac, err := json.Marshal(a.Action)
	if err != nil {
		return err
	}
	out, err := json.Marshal(a.Output)
	if err != nil {
		return err
	}
	return s.q(ctx).InsertAutomation(ctx, sqlcgen.InsertAutomationParams{
		ID: a.ID, WorkspaceID: a.WorkspaceID, CreatedBy: a.CreatedBy,
		DraftedBy: ids.NilAsNull(a.DraftedBy), Title: a.Title, State: a.State,
		Trigger: tr, Action: ac, Output: out, DraftOp: a.DraftOp,
		TargetAutomationID: ids.NilAsNull(a.TargetAutomationID),
		ApprovalID:         ids.NilAsNull(a.ApprovalID),
		ExpiresAt:          a.ExpiresAt,
		CreatedAt:          a.CreatedAt, UpdatedAt: a.UpdatedAt,
	})
}

// UpdateAutomation implements workshop.Store.
func (s *Store) UpdateAutomation(ctx context.Context, a workshop.Automation) error {
	tr, err := json.Marshal(a.Trigger)
	if err != nil {
		return err
	}
	ac, err := json.Marshal(a.Action)
	if err != nil {
		return err
	}
	out, err := json.Marshal(a.Output)
	if err != nil {
		return err
	}
	n, err := s.q(ctx).UpdateAutomation(ctx, sqlcgen.UpdateAutomationParams{
		WorkspaceID: a.WorkspaceID, ID: a.ID, Title: a.Title,
		Trigger: tr, Action: ac, Output: out, UpdatedAt: a.UpdatedAt,
	})
	return db.Affected(n, err)
}

// GetAutomation implements workshop.Store.
func (s *Store) GetAutomation(ctx context.Context, workspaceID, id ids.ID) (workshop.Automation, error) {
	r, err := s.q(ctx).GetAutomation(ctx, sqlcgen.GetAutomationParams{WorkspaceID: workspaceID, ID: id})
	if err != nil {
		return workshop.Automation{}, db.NotFound(err)
	}
	return toAutomation(r), nil
}

// ListAutomations implements workshop.Store.
func (s *Store) ListAutomations(ctx context.Context, workspaceID ids.ID) ([]workshop.Automation, error) {
	rs, err := s.q(ctx).ListAutomations(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]workshop.Automation, len(rs))
	for i, r := range rs {
		out[i] = toAutomation(r)
	}
	return out, nil
}

// SetAutomationState implements workshop.Store.
func (s *Store) SetAutomationState(ctx context.Context, workspaceID, id ids.ID, state string, updatedAt time.Time) error {
	n, err := s.q(ctx).SetAutomationState(ctx, sqlcgen.SetAutomationStateParams{
		WorkspaceID: workspaceID, ID: id, State: state, UpdatedAt: updatedAt,
	})
	return db.Affected(n, err)
}

// RecordAutomationRun implements workshop.Store.
func (s *Store) RecordAutomationRun(ctx context.Context, workspaceID, id ids.ID, at time.Time, messageID ids.ID, runErr string) error {
	n, err := s.q(ctx).RecordAutomationRun(ctx, sqlcgen.RecordAutomationRunParams{
		WorkspaceID: workspaceID, ID: id, LastRunAt: &at, MessageID: ids.NilAsNull(messageID), LastError: runErr,
	})
	return db.Affected(n, err)
}

// SetAutomationFailureState implements workshop.Store.
func (s *Store) SetAutomationFailureState(ctx context.Context, workspaceID, id ids.ID, consecutive int, notified bool) error {
	n, err := s.q(ctx).SetAutomationFailureState(ctx, sqlcgen.SetAutomationFailureStateParams{
		WorkspaceID: workspaceID, ID: id, ConsecutiveFailures: int32(consecutive), FailureNotified: notified,
	})
	return db.Affected(n, err)
}

// DeleteAutomation implements workshop.Store.
func (s *Store) DeleteAutomation(ctx context.Context, workspaceID, id ids.ID, at time.Time) error {
	n, err := s.q(ctx).DeleteAutomation(ctx, sqlcgen.DeleteAutomationParams{
		WorkspaceID: workspaceID, ID: id, DeletedAt: &at,
	})
	return db.Affected(n, err)
}

// GetAutomationByApproval implements workshop.Store.
func (s *Store) GetAutomationByApproval(ctx context.Context, workspaceID, approvalID ids.ID) (workshop.Automation, error) {
	r, err := s.q(ctx).GetAutomationByApproval(ctx, sqlcgen.GetAutomationByApprovalParams{
		WorkspaceID: workspaceID, ApprovalID: ids.NilAsNull(approvalID),
	})
	if err != nil {
		return workshop.Automation{}, db.NotFound(err)
	}
	return toAutomation(r), nil
}

// CountOpenDraftsByAgent implements workshop.Store.
func (s *Store) CountOpenDraftsByAgent(ctx context.Context, workspaceID, agentID ids.ID, now time.Time) (int, error) {
	n, err := s.q(ctx).CountOpenDraftsByAgent(ctx, sqlcgen.CountOpenDraftsByAgentParams{
		WorkspaceID: workspaceID, DraftedBy: ids.NilAsNull(agentID), ExpiresAt: &now,
	})
	return int(n), err
}

// ListAutomationsByDrafter implements workshop.Store.
func (s *Store) ListAutomationsByDrafter(ctx context.Context, workspaceID, agentID ids.ID) ([]workshop.Automation, error) {
	rs, err := s.q(ctx).ListAutomationsByDrafter(ctx, sqlcgen.ListAutomationsByDrafterParams{
		WorkspaceID: workspaceID, DraftedBy: ids.NilAsNull(agentID),
	})
	if err != nil {
		return nil, err
	}
	out := make([]workshop.Automation, len(rs))
	for i, r := range rs {
		out[i] = toAutomation(r)
	}
	return out, nil
}

// ActivateDraftAutomation implements workshop.Store.
func (s *Store) ActivateDraftAutomation(ctx context.Context, workspaceID, id, createdBy ids.ID, updatedAt time.Time) error {
	n, err := s.q(ctx).ActivateDraftAutomation(ctx, sqlcgen.ActivateDraftAutomationParams{
		WorkspaceID: workspaceID, ID: id, CreatedBy: createdBy, UpdatedAt: updatedAt,
	})
	return db.Affected(n, err)
}

// ExpireDraftAutomations implements workshop.Store.
func (s *Store) ExpireDraftAutomations(ctx context.Context, now time.Time) (int64, error) {
	return s.q(ctx).ExpireDraftAutomations(ctx, &now)
}
