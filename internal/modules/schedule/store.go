// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package schedule

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
)

// Store persists schedules. Implementations: postgres, memory. Lookups
// return db.ErrNotFound when nothing matches.
type Store interface {
	Create(ctx context.Context, s Schedule) error
	ByID(ctx context.Context, id ids.ID) (Schedule, error)
	List(ctx context.Context, workspaceID ids.ID) ([]Schedule, error)
	// Due lists active schedules whose next run is at or before now.
	// Due lists the active schedules due at now, oldest first, except the
	// skipped workspaces' (round 51: suspended).
	Due(ctx context.Context, now time.Time, limit int, skip []ids.ID) ([]Schedule, error)
	// Claim moves an active schedule from the run it was due for to its
	// next run (or to done); false when someone else already did.
	Claim(ctx context.Context, id ids.ID, dueAt time.Time, next time.Time, state string, at time.Time) (bool, error)
	// Record stores the outcome of a run.
	Record(ctx context.Context, id ids.ID, messageID ids.ID, runErr string) error
	// RecordManualRun stores the outcome of a manual run-now without changing next_run_at or state.
	RecordManualRun(ctx context.Context, id ids.ID, at time.Time, messageID ids.ID, runErr string) error
	// SetFailureState updates consecutive failure count and whether the creator was notified.
	SetFailureState(ctx context.Context, id ids.ID, consecutive int, notified bool) error
	// Update changes editable fields and the recalculated next_run_at.
	Update(ctx context.Context, s Schedule) error
	// Resume moves a paused schedule back to active with a newly calculated next_run_at.
	Resume(ctx context.Context, id ids.ID, next time.Time) error
	SetState(ctx context.Context, id ids.ID, state string) error
	// CreateRun inserts a schedule run history row (called in the same tx as Claim).
	CreateRun(ctx context.Context, r Run) error
	// FinishRun updates a run's terminal state, finish time, message, and error.
	FinishRun(ctx context.Context, id ids.ID, state string, finishedAt time.Time, messageID ids.ID, runErr string) error
	// ListRuns returns up to limit runs for a schedule, newest first.
	ListRuns(ctx context.Context, scheduleID ids.ID, limit int) ([]Run, error)
	// DeleteRunsBefore removes run history rows older than cutoff (retention).
	DeleteRunsBefore(ctx context.Context, cutoff time.Time) (int64, error)
}
