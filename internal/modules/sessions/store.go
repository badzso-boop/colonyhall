// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
)

// Store defines persistence operations for agent sessions.
type Store interface {
	CreateSession(ctx context.Context, sess Session) error
	UpdateSessionSummary(ctx context.Context, sess Session) error
	GetSessionByID(ctx context.Context, workspaceID, id ids.ID) (Session, error)
	GetOpenByThreadAndAgent(ctx context.Context, workspaceID, threadRootID, agentID ids.ID) (Session, error)
	GetLatestByThreadAndAgent(ctx context.Context, workspaceID, threadRootID, agentID ids.ID) (Session, error)
	GetOpenByName(ctx context.Context, workspaceID ids.ID, name string) (Session, error)
	ListSessions(ctx context.Context, workspaceID ids.ID, filter ListFilter) ([]Session, error)
	ListOpenByBlockerRef(ctx context.Context, workspaceID ids.ID, ref string) ([]Session, error)
	ListByThread(ctx context.Context, workspaceID, threadRootID ids.ID) ([]Session, error)

	InsertStateVersion(ctx context.Context, v StateVersion) error
	GetLatestState(ctx context.Context, workspaceID, sessionID ids.ID) (StateVersion, error)
	ListStateVersions(ctx context.Context, workspaceID, sessionID ids.ID) ([]StateVersion, error)

	InsertLogEntry(ctx context.Context, entry LogEntry) error
	ListLogEntries(ctx context.Context, workspaceID, sessionID ids.ID, since *time.Time, limit int) ([]LogEntry, error)
	GetLogEntryByID(ctx context.Context, workspaceID, entryID ids.ID) (LogEntry, error)
	CountLogEntries(ctx context.Context, workspaceID, sessionID ids.ID) (int, error)
	NextLogSeq(ctx context.Context, workspaceID, sessionID ids.ID) (int, error)

	UpsertLogPromotion(ctx context.Context, entryID, workspaceID ids.ID, state string, decisionID *ids.ID, decidedBy *ids.ID, decidedAt *time.Time) error

	InsertNameHistory(ctx context.Context, h NameHistory) error
	ListNameHistory(ctx context.Context, workspaceID, sessionID ids.ID) ([]NameHistory, error)
}
