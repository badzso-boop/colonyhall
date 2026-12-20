// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres implements schedule.Store on Postgres. SQL lives in
// queries.sql; sqlcgen is generated from it by sqlc.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"colonyhall/internal/modules/schedule"
	"colonyhall/internal/modules/schedule/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements schedule.Store.
type Store struct{ DB *db.Postgres }

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

func toSchedule(r sqlcgen.Schedule) schedule.Schedule {
	sc := schedule.Schedule{ID: r.ID, WorkspaceID: r.WorkspaceID, CreatedBy: r.CreatedBy, ChannelID: r.ChannelID, Body: r.Body,
		Cron: r.Cron, Timezone: r.Timezone, CatchUp: r.CatchUp, State: r.State, NextRunAt: r.NextRunAt, LastRunAt: r.LastRunAt,
		LastError: r.LastError, RunCount: int(r.RunCount), ConsecutiveFailures: int(r.ConsecutiveFailures),
		FailureNotified: r.FailureNotified, CreatedAt: r.CreatedAt}
	if r.ThreadRootID != nil {
		sc.ThreadRootID = *r.ThreadRootID
	}
	if r.LastMessageID != nil {
		sc.LastMessageID = *r.LastMessageID
	}
	return sc
}

func toRun(r sqlcgen.ScheduleRun) schedule.Run {
	out := schedule.Run{
		ID: r.ID, WorkspaceID: r.WorkspaceID, ScheduleID: r.ScheduleID,
		DueAt: r.DueAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		State: r.State, Late: r.Late, Manual: r.Manual, Error: r.Error,
	}
	if r.MessageID != nil {
		out.MessageID = *r.MessageID
	}
	return out
}

func list(rows []sqlcgen.Schedule, err error) ([]schedule.Schedule, error) {
	if err != nil {
		return nil, err
	}
	out := make([]schedule.Schedule, 0, len(rows))
	for _, r := range rows {
		out = append(out, toSchedule(r))
	}
	return out, nil
}

// Create stores a schedule.
func (s *Store) Create(ctx context.Context, sc schedule.Schedule) error {
	return s.q(ctx).CreateSchedule(ctx, sqlcgen.CreateScheduleParams{ID: sc.ID, WorkspaceID: sc.WorkspaceID, CreatedBy: sc.CreatedBy,
		ChannelID: sc.ChannelID, ThreadRootID: ids.NilAsNull(sc.ThreadRootID), Body: sc.Body, Cron: sc.Cron, Timezone: sc.Timezone,
		CatchUp: sc.CatchUp, State: sc.State, NextRunAt: sc.NextRunAt, CreatedAt: sc.CreatedAt})
}

// ByID loads a schedule.
func (s *Store) ByID(ctx context.Context, id ids.ID) (schedule.Schedule, error) {
	r, err := s.q(ctx).ScheduleByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return schedule.Schedule{}, db.ErrNotFound
	}
	if err != nil {
		return schedule.Schedule{}, err
	}
	return toSchedule(r), nil
}

// List lists a workspace's schedules by next run.
func (s *Store) List(ctx context.Context, workspaceID ids.ID) ([]schedule.Schedule, error) {
	return list(s.q(ctx).ListSchedules(ctx, workspaceID))
}

// Due lists active schedules due at now, outside the skipped workspaces.
func (s *Store) Due(ctx context.Context, now time.Time, limit int, skip []ids.ID) ([]schedule.Schedule, error) {
	if skip == nil {
		skip = []ids.ID{}
	}
	return list(s.q(ctx).DueSchedules(ctx, sqlcgen.DueSchedulesParams{Now: now, Lim: int32(limit), Skip: skip}))
}

// Claim moves a due run on, once.
func (s *Store) Claim(ctx context.Context, id ids.ID, dueAt, next time.Time, state string, at time.Time) (bool, error) {
	n, err := s.q(ctx).ClaimSchedule(ctx, sqlcgen.ClaimScheduleParams{Next: next, State: state, At: &at, ID: id, DueAt: dueAt})
	return n == 1, err
}

// Record stores a run's outcome.
func (s *Store) Record(ctx context.Context, id, messageID ids.ID, runErr string) error {
	return s.q(ctx).RecordRun(ctx, sqlcgen.RecordRunParams{MessageID: ids.NilAsNull(messageID), RunError: runErr, ID: id})
}

// RecordManualRun stores a manual run's outcome without changing next_run_at or state.
func (s *Store) RecordManualRun(ctx context.Context, id ids.ID, at time.Time, messageID ids.ID, runErr string) error {
	return s.q(ctx).RecordManualScheduleRun(ctx, sqlcgen.RecordManualScheduleRunParams{
		At: &at, MessageID: ids.NilAsNull(messageID), RunError: runErr, ID: id,
	})
}

// Update updates a schedule's editable fields and next_run_at.
func (s *Store) Update(ctx context.Context, sc schedule.Schedule) error {
	return s.q(ctx).UpdateSchedule(ctx, sqlcgen.UpdateScheduleParams{
		ChannelID: sc.ChannelID, ThreadRootID: ids.NilAsNull(sc.ThreadRootID),
		Body: sc.Body, Cron: sc.Cron, Timezone: sc.Timezone, CatchUp: sc.CatchUp,
		NextRunAt: sc.NextRunAt, ID: sc.ID,
	})
}

// Resume activates a paused schedule with a newly calculated next_run_at.
func (s *Store) Resume(ctx context.Context, id ids.ID, next time.Time) error {
	return s.q(ctx).ResumeSchedule(ctx, sqlcgen.ResumeScheduleParams{NextRunAt: next, ID: id})
}

// SetFailureState updates consecutive failure tracking.
func (s *Store) SetFailureState(ctx context.Context, id ids.ID, consecutive int, notified bool) error {
	return s.q(ctx).SetScheduleFailureState(ctx, sqlcgen.SetScheduleFailureStateParams{
		ConsecutiveFailures: int32(consecutive), FailureNotified: notified, ID: id,
	})
}

// SetState changes a schedule's state.
func (s *Store) SetState(ctx context.Context, id ids.ID, state string) error {
	return s.q(ctx).SetScheduleState(ctx, sqlcgen.SetScheduleStateParams{ID: id, State: state})
}

// CreateRun stores a run history row.
func (s *Store) CreateRun(ctx context.Context, r schedule.Run) error {
	return s.q(ctx).CreateScheduleRun(ctx, sqlcgen.CreateScheduleRunParams{
		ID: r.ID, WorkspaceID: r.WorkspaceID, ScheduleID: r.ScheduleID,
		DueAt: r.DueAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		State: r.State, Late: r.Late, Manual: r.Manual, Error: r.Error,
		MessageID: ids.NilAsNull(r.MessageID),
	})
}

// FinishRun marks a run finished with its state, message, and error.
func (s *Store) FinishRun(ctx context.Context, id ids.ID, state string, finishedAt time.Time, messageID ids.ID, runErr string) error {
	return s.q(ctx).FinishScheduleRun(ctx, sqlcgen.FinishScheduleRunParams{
		State: state, FinishedAt: &finishedAt, MessageID: ids.NilAsNull(messageID), RunError: runErr, ID: id,
	})
}

// ListRuns returns up to limit runs for a schedule, newest first.
func (s *Store) ListRuns(ctx context.Context, scheduleID ids.ID, limit int) ([]schedule.Run, error) {
	rows, err := s.q(ctx).ListScheduleRuns(ctx, sqlcgen.ListScheduleRunsParams{ScheduleID: scheduleID, Lim: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]schedule.Run, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRun(r))
	}
	return out, nil
}

// DeleteRunsBefore deletes runs started before cutoff.
func (s *Store) DeleteRunsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.q(ctx).DeleteScheduleRunsBefore(ctx, cutoff)
}
