// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testruns

import (
	"context"

	"colonyhall/internal/platform/ids"
)

// Store persists test runs and case results. Case results are append-only;
// of a run only the state fields change (UpdateRun).
type Store interface {
	InsertRun(ctx context.Context, r Run) error
	// UpdateRun writes the run's status, exit code, counts, duration and
	// start and end times; nothing else changes.
	UpdateRun(ctx context.Context, r Run) error
	GetRun(ctx context.Context, workspaceID, id ids.ID) (Run, error)
	// GetRunForUpdate is GetRun with a row lock, inside a transaction.
	GetRunForUpdate(ctx context.Context, workspaceID, id ids.ID) (Run, error)
	ListRuns(ctx context.Context, workspaceID ids.ID, f ListFilter) ([]Run, error)
	// InsertCases appends results; a case (file, name) already reported
	// for the run is db.ErrConflict.
	InsertCases(ctx context.Context, cases []CaseResult) error
	ListCases(ctx context.Context, workspaceID, runID ids.ID) ([]CaseResult, error)
	CountCases(ctx context.Context, workspaceID, runID ids.ID) (Counts, error)
	// FlakyCases returns the cases that both failed and passed on the
	// same commit, project and level across runs (docs/27 §10.5).
	FlakyCases(ctx context.Context, workspaceID, projectID ids.ID, level Level, commit string) ([]CaseKey, error)
	// QueuedForHost returns the queued runs a host was asked to run,
	// oldest first.
	QueuedForHost(ctx context.Context, workspaceID, hostID ids.ID) ([]Run, error)
	// InsertAttachment links an uploaded artifact to its run (append-only);
	// a file linked twice is db.ErrConflict.
	InsertAttachment(ctx context.Context, a RunAttachment) error
	// AttachmentFileIDs lists the files uploaded for a run, oldest first.
	AttachmentFileIDs(ctx context.Context, workspaceID, runID ids.ID) ([]ids.ID, error)
}
