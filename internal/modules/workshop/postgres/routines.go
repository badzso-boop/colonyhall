// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package postgres

import (
	"context"
	"time"

	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/modules/workshop/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

func routineState(r sqlcgen.RoutineState) workshop.RoutineState {
	st := workshop.RoutineState{ID: r.ID, WorkspaceID: r.WorkspaceID, Routine: r.Routine,
		NextRunAt: r.NextRunAt, LastRunAt: r.LastRunAt, WebhookTokenHash: r.WebhookTokenHash}
	if r.ExtensionID != nil {
		st.ExtensionID = *r.ExtensionID
	}
	if r.AutomationID != nil {
		st.AutomationID = *r.AutomationID
	}
	return st
}

func routineRun(r sqlcgen.RoutineRun) workshop.RoutineRun {
	out := workshop.RoutineRun{ID: r.ID, WorkspaceID: r.WorkspaceID, Routine: r.Routine, Trigger: r.Trigger,
		Input: r.Input, State: r.State, Error: r.Error, DueAt: r.DueAt, Skipped: r.Skipped, Manual: r.Manual,
		CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt}
	if r.ExtensionID != nil {
		out.ExtensionID = *r.ExtensionID
	}
	if r.AutomationID != nil {
		out.AutomationID = *r.AutomationID
	}
	if r.MessageID != nil {
		out.MessageID = *r.MessageID
	}
	return out
}

// UpsertRoutineState implements workshop.Store.
func (s *Store) UpsertRoutineState(ctx context.Context, st workshop.RoutineState) error {
	return s.q(ctx).UpsertRoutineState(ctx, sqlcgen.UpsertRoutineStateParams{ID: st.ID, WorkspaceID: st.WorkspaceID,
		ExtensionID: ids.NilAsNull(st.ExtensionID), Routine: st.Routine, NextRunAt: st.NextRunAt})
}

// UpsertAutomationRoutineState implements workshop.Store.
func (s *Store) UpsertAutomationRoutineState(ctx context.Context, st workshop.RoutineState) error {
	return s.q(ctx).UpsertAutomationRoutineState(ctx, sqlcgen.UpsertAutomationRoutineStateParams{
		ID: st.ID, WorkspaceID: st.WorkspaceID, AutomationID: ids.NilAsNull(st.AutomationID),
		Routine: st.Routine, NextRunAt: st.NextRunAt, WebhookTokenHash: st.WebhookTokenHash,
	})
}

// ListRoutineStates implements workshop.Store.
func (s *Store) ListRoutineStates(ctx context.Context, workspaceID, extensionID ids.ID) ([]workshop.RoutineState, error) {
	rs, err := s.q(ctx).ListRoutineStates(ctx, sqlcgen.ListRoutineStatesParams{WorkspaceID: workspaceID, ExtensionID: ids.NilAsNull(extensionID)})
	if err != nil {
		return nil, err
	}
	out := make([]workshop.RoutineState, len(rs))
	for i, r := range rs {
		out[i] = routineState(r)
	}
	return out, nil
}

// GetRoutineState implements workshop.Store.
func (s *Store) GetRoutineState(ctx context.Context, workspaceID, id ids.ID) (workshop.RoutineState, error) {
	r, err := s.q(ctx).GetRoutineState(ctx, sqlcgen.GetRoutineStateParams{WorkspaceID: workspaceID, ID: id})
	if err != nil {
		return workshop.RoutineState{}, db.NotFound(err)
	}
	return routineState(r), nil
}

// GetRoutineStateByAutomation implements workshop.Store.
func (s *Store) GetRoutineStateByAutomation(ctx context.Context, workspaceID, automationID ids.ID) (workshop.RoutineState, error) {
	r, err := s.q(ctx).GetRoutineStateByAutomation(ctx, sqlcgen.GetRoutineStateByAutomationParams{
		WorkspaceID: workspaceID, AutomationID: ids.NilAsNull(automationID),
	})
	if err != nil {
		return workshop.RoutineState{}, db.NotFound(err)
	}
	return routineState(r), nil
}

// SetRoutineNext implements workshop.Store.
func (s *Store) SetRoutineNext(ctx context.Context, workspaceID, id ids.ID, next, last *time.Time) error {
	return s.q(ctx).SetRoutineNext(ctx, sqlcgen.SetRoutineNextParams{WorkspaceID: workspaceID, ID: id, NextRunAt: next, LastRunAt: last})
}

// ClaimRoutineState implements workshop.Store.
func (s *Store) ClaimRoutineState(ctx context.Context, workspaceID, id ids.ID, dueAt time.Time, next *time.Time, last time.Time) (bool, error) {
	n, err := s.q(ctx).ClaimRoutineState(ctx, sqlcgen.ClaimRoutineStateParams{
		NextRunAt: next, LastRunAt: &last, WorkspaceID: workspaceID, ID: id, DueAt: &dueAt,
	})
	return n == 1, err
}

// SetRoutineWebhook implements workshop.Store.
func (s *Store) SetRoutineWebhook(ctx context.Context, workspaceID, id ids.ID, hash []byte) error {
	return s.q(ctx).SetRoutineWebhook(ctx, sqlcgen.SetRoutineWebhookParams{WorkspaceID: workspaceID, ID: id, WebhookTokenHash: hash})
}

// DueRoutines implements workshop.Store.
func (s *Store) DueRoutines(ctx context.Context, now time.Time, limit int) ([]workshop.RoutineState, error) {
	rs, err := s.q(ctx).DueRoutines(ctx, sqlcgen.DueRoutinesParams{NextRunAt: &now, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]workshop.RoutineState, len(rs))
	for i, r := range rs {
		out[i] = routineState(r)
	}
	return out, nil
}

// InsertRoutineRun implements workshop.Store.
func (s *Store) InsertRoutineRun(ctx context.Context, r workshop.RoutineRun) error {
	state := r.State
	if state == "" {
		state = workshop.RunPending
	}
	in := r.Input
	if len(in) == 0 {
		in = []byte(`{}`)
	}
	return s.q(ctx).InsertRoutineRun(ctx, sqlcgen.InsertRoutineRunParams{
		ID: r.ID, WorkspaceID: r.WorkspaceID,
		ExtensionID: ids.NilAsNull(r.ExtensionID), AutomationID: ids.NilAsNull(r.AutomationID),
		Routine: r.Routine, Trigger: r.Trigger, Input: in, State: state, Error: r.Error,
		DueAt: r.DueAt, MessageID: ids.NilAsNull(r.MessageID), Skipped: r.Skipped, Manual: r.Manual,
		CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	})
}

// ClaimRoutineRuns implements workshop.Store.
func (s *Store) ClaimRoutineRuns(ctx context.Context, now time.Time, limit int) ([]workshop.RoutineRun, error) {
	rs, err := s.q(ctx).ClaimRoutineRuns(ctx, sqlcgen.ClaimRoutineRunsParams{StartedAt: &now, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]workshop.RoutineRun, len(rs))
	for i, r := range rs {
		out[i] = routineRun(r)
	}
	return out, nil
}

// SetRoutineRunState implements workshop.Store.
func (s *Store) SetRoutineRunState(ctx context.Context, workspaceID, id ids.ID, state string) error {
	return s.q(ctx).SetRoutineRunState(ctx, sqlcgen.SetRoutineRunStateParams{WorkspaceID: workspaceID, ID: id, State: state})
}

// FinishRoutineRun implements workshop.Store.
func (s *Store) FinishRoutineRun(ctx context.Context, workspaceID, id ids.ID, state, errText string, messageID ids.ID, at time.Time) error {
	return s.q(ctx).FinishRoutineRun(ctx, sqlcgen.FinishRoutineRunParams{
		WorkspaceID: workspaceID, ID: id, State: state, Error: errText,
		MessageID: ids.NilAsNull(messageID), FinishedAt: &at,
	})
}

// ListRoutineRuns implements workshop.Store.
func (s *Store) ListRoutineRuns(ctx context.Context, workspaceID, extensionID ids.ID, limit int) ([]workshop.RoutineRun, error) {
	rs, err := s.q(ctx).ListRoutineRuns(ctx, sqlcgen.ListRoutineRunsParams{
		WorkspaceID: workspaceID, ExtensionID: ids.NilAsNull(extensionID), Limit: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]workshop.RoutineRun, len(rs))
	for i, r := range rs {
		out[i] = routineRun(r)
	}
	return out, nil
}

// ListAutomationRuns implements workshop.Store.
func (s *Store) ListAutomationRuns(ctx context.Context, workspaceID, automationID ids.ID, limit int) ([]workshop.RoutineRun, error) {
	rs, err := s.q(ctx).ListAutomationRuns(ctx, sqlcgen.ListAutomationRunsParams{
		WorkspaceID: workspaceID, AutomationID: ids.NilAsNull(automationID), Limit: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]workshop.RoutineRun, len(rs))
	for i, r := range rs {
		out[i] = routineRun(r)
	}
	return out, nil
}

// DeleteRoutineRunsBefore implements workshop.Store.
func (s *Store) DeleteRoutineRunsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.q(ctx).DeleteRoutineRunsBefore(ctx, cutoff)
}
