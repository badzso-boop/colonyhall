// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package plans

import (
	"context"

	"colonyhall/internal/platform/ids"
)

// Store persists plans. Missing rows are db.ErrNotFound, a taken plan
// number db.ErrConflict.
type Store interface {
	// NextNumber is the next free plan number of the workspace.
	NextNumber(ctx context.Context, workspaceID ids.ID) (int, error)
	Insert(ctx context.Context, p Plan) error
	// UpdateState writes the state columns (state, paused_from,
	// ready_proposed_at, ready_at, ready_by, updated_at).
	UpdateState(ctx context.Context, p Plan) error
	// SetProject writes the project column (project_id, updated_at).
	SetProject(ctx context.Context, p Plan) error
	Get(ctx context.Context, workspaceID, id ids.ID) (Plan, error)
	GetByNumber(ctx context.Context, workspaceID ids.ID, number int) (Plan, error)
	// ThreadTaken reports whether a plan already lives in this thread.
	ThreadTaken(ctx context.Context, workspaceID, threadRootID ids.ID) (bool, error)
	// List returns the newest plans first; state "" means every state.
	List(ctx context.Context, workspaceID ids.ID, state string, limit int) ([]Plan, error)

	// InsertRevision appends a revision (append-only).
	InsertRevision(ctx context.Context, r Revision) error
	// LatestRevision and LatestValidRevision are db.ErrNotFound when there
	// is none.
	LatestRevision(ctx context.Context, workspaceID, planID ids.ID) (Revision, error)
	LatestValidRevision(ctx context.Context, workspaceID, planID ids.ID) (Revision, error)
	GetRevision(ctx context.Context, workspaceID, planID ids.ID, revision int) (Revision, error)
	// ListRevisions returns the newest first, without their content.
	ListRevisions(ctx context.Context, workspaceID, planID ids.ID, limit int) ([]Revision, error)

	InsertDeleteRequest(ctx context.Context, r DeleteRequest) error
	// DecideDeleteRequest sets the decision of a pending request; it is
	// db.ErrConflict when the request is no longer pending.
	DecideDeleteRequest(ctx context.Context, r DeleteRequest) error
	GetDeleteRequest(ctx context.Context, workspaceID, id ids.ID) (DeleteRequest, error)
	// ListDeleteRequests returns a plan's requests, oldest first.
	ListDeleteRequests(ctx context.Context, workspaceID, planID ids.ID) ([]DeleteRequest, error)
	// ListPendingDeleteRequests returns the workspace's undecided requests
	// (every plan), oldest first.
	ListPendingDeleteRequests(ctx context.Context, workspaceID ids.ID) ([]DeleteRequest, error)
}
