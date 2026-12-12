// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package deploy

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
)

// Store persists deploy requests and append-only deploy run logs.
// Missing rows return db.ErrNotFound.
type Store interface {
	Insert(ctx context.Context, r Request) error
	Update(ctx context.Context, r Request) error
	Get(ctx context.Context, workspaceID, id ids.ID) (Request, error)
	GetForUpdate(ctx context.Context, workspaceID, id ids.ID) (Request, error)
	List(ctx context.Context, workspaceID ids.ID, f ListFilter) ([]Request, error)
	ExistsApprovedPlanEnv(ctx context.Context, workspaceID, envID ids.ID, planID *ids.ID) (bool, error)
	ExistsActiveForEnv(ctx context.Context, workspaceID, envID ids.ID) (bool, error)
	QueuedForHost(ctx context.Context, workspaceID, hostID ids.ID) ([]Request, error)
	DueExpire(ctx context.Context, now time.Time) ([]Request, error)
	ListAwaitingApproval(ctx context.Context, workspaceID ids.ID) ([]Request, error)

	InsertLog(ctx context.Context, e LogEntry) error
	NextLogSeq(ctx context.Context, workspaceID, deployID ids.ID) (int, error)
	ListLogs(ctx context.Context, workspaceID, deployID ids.ID) ([]LogEntry, error)
}
