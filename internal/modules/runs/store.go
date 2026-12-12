// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package runs

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
)

// Store persists run errors, runs, and daily usage. Implementations: postgres, memory.
// Lookups return db.ErrNotFound when nothing matches.
type Store interface {
	InsertError(ctx context.Context, e Error) error
	ErrorByID(ctx context.Context, id ids.ID) (Error, error)

	InsertRun(ctx context.Context, r Run) error
	ListRuns(ctx context.Context, workspaceID ids.ID, agentID ids.ID, limit int) ([]Run, error)
	Usage(ctx context.Context, workspaceID ids.ID, since time.Time) ([]DayUsage, error)
	TokensSince(ctx context.Context, workspaceID, agentID ids.ID, since time.Time) (int64, error)

	// SearchRuns lists runs by filter, newest first.
	SearchRuns(ctx context.Context, workspaceID ids.ID, f RunFilter) ([]Run, error)
	// UsageRuns lists what usage needs of every run since a time.
	UsageRuns(ctx context.Context, workspaceID ids.ID, since time.Time) ([]UsageRun, error)
	// MeasuredRunsSince lists runs with a measured weekly quota delta since a time.
	MeasuredRunsSince(ctx context.Context, workspaceID ids.ID, since time.Time) ([]MeasuredRun, error)

	// InsertPrice adds a row to the append-only price table.
	InsertPrice(ctx context.Context, p Price) error
	// Prices lists the workspace's price rows, by model and valid_from.
	Prices(ctx context.Context, workspaceID ids.ID) ([]Price, error)
	// Currency returns the workspace's exchange rate (db.ErrNotFound if unset).
	Currency(ctx context.Context, workspaceID ids.ID) (Currency, error)
	PutCurrency(ctx context.Context, c Currency) error
}
