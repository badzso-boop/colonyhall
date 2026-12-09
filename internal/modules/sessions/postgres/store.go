// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package postgres implements sessions.Store on PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/modules/sessions/postgres/sqlcgen"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Store implements sessions.Store on PostgreSQL.
type Store struct{ DB *db.Postgres }

func (s *Store) q(ctx context.Context) *sqlcgen.Queries { return sqlcgen.New(s.DB.Q(ctx)) }

func toUUIDPtr(id *ids.ID) *uuid.UUID {
	if id == nil || *id == ids.Nil {
		return nil
	}
	u := uuid.UUID(*id)
	return &u
}

func fromUUIDPtr(u *uuid.UUID) *ids.ID {
	if u == nil {
		return nil
	}
	id := ids.ID(*u)
	return &id
}

func toModelSession(r sqlcgen.AgentSession) sessions.Session {
	return sessions.Session{
		ID:                r.ID,
		WorkspaceID:       r.WorkspaceID,
		ThreadRootID:      r.ThreadRootID,
		OwnerAgentID:      r.OwnerAgentID,
		Name:              r.Name,
		Unnamed:           r.Unnamed,
		PlanID:            fromUUIDPtr(r.PlanID),
		WorkItemID:        fromUUIDPtr(r.WorkItemID),
		ProjectID:         fromUUIDPtr(r.ProjectID),
		Status:            r.Status,
		PreviousStatus:    r.PreviousStatus,
		BlockerWaitingFor: r.BlockerWaitingFor,
		BlockerRef:        r.BlockerRef,
		Goal:              r.Goal,
		CurrentVersion:    int(r.CurrentVersion),
		Stale:             r.Stale,
		HandoverFromID:    fromUUIDPtr(r.HandoverFromID),
		HandoverToID:      fromUUIDPtr(r.HandoverToID),
		HandoverPending:   r.HandoverPending,
		CreatedAt:         r.CreatedAt,
		UpdatedAt:         r.UpdatedAt,
	}
}

func toModelState(r sqlcgen.AgentSessionStateVersion) (sessions.StateVersion, error) {
	var progress []string
	if len(r.Progress) > 0 {
		if err := json.Unmarshal(r.Progress, &progress); err != nil {
			return sessions.StateVersion{}, err
		}
	}
	if progress == nil {
		progress = []string{}
	}
	var blocker *sessions.Blocker
	if len(r.Blocker) > 0 && string(r.Blocker) != "null" {
		var b sessions.Blocker
		if err := json.Unmarshal(r.Blocker, &b); err != nil {
			return sessions.StateVersion{}, err
		}
		blocker = &b
	}
	var next []string
	if len(r.Next) > 0 {
		if err := json.Unmarshal(r.Next, &next); err != nil {
			return sessions.StateVersion{}, err
		}
	}
	if next == nil {
		next = []string{}
	}
	var links []sessions.Link
	if len(r.Links) > 0 {
		if err := json.Unmarshal(r.Links, &links); err != nil {
			return sessions.StateVersion{}, err
		}
	}
	if links == nil {
		links = []sessions.Link{}
	}
	return sessions.StateVersion{
		ID:              r.ID,
		WorkspaceID:     r.WorkspaceID,
		SessionID:       r.SessionID,
		Version:         int(r.Version),
		Goal:            r.Goal,
		Status:          r.Status,
		Progress:        progress,
		Blocker:         blocker,
		Next:            next,
		Links:           links,
		Notes:           r.Notes,
		RunID:           r.RunID,
		UpdatedByID:     r.UpdatedByID,
		UpdatedByHandle: r.UpdatedByHandle,
		CreatedAt:       r.CreatedAt,
	}, nil
}

func toModelLog(id, wsID, sessID uuid.UUID, seq int32, kind, decision, rationale, alternatives string, refsRaw []byte, byActorID *uuid.UUID, byLabel string, promote bool, createdAt time.Time, promoState *string, promoDecisionID *uuid.UUID) (sessions.LogEntry, error) {
	var refs []string
	if len(refsRaw) > 0 {
		if err := json.Unmarshal(refsRaw, &refs); err != nil {
			return sessions.LogEntry{}, err
		}
	}
	if refs == nil {
		refs = []string{}
	}
	ps := sessions.PromotionNone
	if promoState != nil {
		ps = *promoState
	} else if promote {
		ps = sessions.PromotionPending
	}
	return sessions.LogEntry{
		ID:                 id,
		WorkspaceID:        wsID,
		SessionID:          sessID,
		Seq:                int(seq),
		Kind:               kind,
		Decision:           decision,
		Rationale:          rationale,
		Alternatives:       alternatives,
		Refs:               refs,
		ByActorID:          fromUUIDPtr(byActorID),
		ByLabel:            byLabel,
		Promote:            promote,
		PromotionState:     ps,
		PromotedDecisionID: fromUUIDPtr(promoDecisionID),
		CreatedAt:          createdAt,
	}, nil
}

func (s *Store) CreateSession(ctx context.Context, sess sessions.Session) error {
	err := s.q(ctx).CreateSession(ctx, sqlcgen.CreateSessionParams{
		ID:                sess.ID,
		WorkspaceID:       sess.WorkspaceID,
		ThreadRootID:      sess.ThreadRootID,
		OwnerAgentID:      sess.OwnerAgentID,
		Name:              sess.Name,
		Unnamed:           sess.Unnamed,
		PlanID:            toUUIDPtr(sess.PlanID),
		WorkItemID:        toUUIDPtr(sess.WorkItemID),
		ProjectID:         toUUIDPtr(sess.ProjectID),
		Status:            sess.Status,
		PreviousStatus:    sess.PreviousStatus,
		BlockerWaitingFor: sess.BlockerWaitingFor,
		BlockerRef:        sess.BlockerRef,
		Goal:              sess.Goal,
		CurrentVersion:    int32(sess.CurrentVersion),
		Stale:             sess.Stale,
		HandoverFromID:    toUUIDPtr(sess.HandoverFromID),
		HandoverToID:      toUUIDPtr(sess.HandoverToID),
		HandoverPending:   sess.HandoverPending,
		CreatedAt:         sess.CreatedAt,
		UpdatedAt:         sess.UpdatedAt,
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

func (s *Store) UpdateSessionSummary(ctx context.Context, sess sessions.Session) error {
	n, err := s.q(ctx).UpdateSessionSummary(ctx, sqlcgen.UpdateSessionSummaryParams{
		WorkspaceID:       sess.WorkspaceID,
		ID:                sess.ID,
		Name:              sess.Name,
		Unnamed:           sess.Unnamed,
		PlanID:            toUUIDPtr(sess.PlanID),
		WorkItemID:        toUUIDPtr(sess.WorkItemID),
		ProjectID:         toUUIDPtr(sess.ProjectID),
		Status:            sess.Status,
		PreviousStatus:    sess.PreviousStatus,
		BlockerWaitingFor: sess.BlockerWaitingFor,
		BlockerRef:        sess.BlockerRef,
		Goal:              sess.Goal,
		CurrentVersion:    int32(sess.CurrentVersion),
		Stale:             sess.Stale,
		HandoverFromID:    toUUIDPtr(sess.HandoverFromID),
		HandoverToID:      toUUIDPtr(sess.HandoverToID),
		HandoverPending:   sess.HandoverPending,
		UpdatedAt:         sess.UpdatedAt,
	})
	if err != nil && db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return db.Affected(n, err)
}

func (s *Store) GetSessionByID(ctx context.Context, workspaceID, id ids.ID) (sessions.Session, error) {
	row, err := s.q(ctx).GetSessionByID(ctx, sqlcgen.GetSessionByIDParams{WorkspaceID: workspaceID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return sessions.Session{}, db.ErrNotFound
	}
	if err != nil {
		return sessions.Session{}, err
	}
	return toModelSession(row), nil
}

func (s *Store) GetOpenByThreadAndAgent(ctx context.Context, workspaceID, threadRootID, agentID ids.ID) (sessions.Session, error) {
	row, err := s.q(ctx).GetOpenByThreadAndAgent(ctx, sqlcgen.GetOpenByThreadAndAgentParams{
		WorkspaceID:  workspaceID,
		ThreadRootID: threadRootID,
		OwnerAgentID: agentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sessions.Session{}, db.ErrNotFound
	}
	if err != nil {
		return sessions.Session{}, err
	}
	return toModelSession(row), nil
}

func (s *Store) GetLatestByThreadAndAgent(ctx context.Context, workspaceID, threadRootID, agentID ids.ID) (sessions.Session, error) {
	row, err := s.q(ctx).GetLatestByThreadAndAgent(ctx, sqlcgen.GetLatestByThreadAndAgentParams{
		WorkspaceID:  workspaceID,
		ThreadRootID: threadRootID,
		OwnerAgentID: agentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sessions.Session{}, db.ErrNotFound
	}
	if err != nil {
		return sessions.Session{}, err
	}
	return toModelSession(row), nil
}

func (s *Store) GetOpenByName(ctx context.Context, workspaceID ids.ID, name string) (sessions.Session, error) {
	row, err := s.q(ctx).GetOpenByName(ctx, sqlcgen.GetOpenByNameParams{
		WorkspaceID: workspaceID,
		Name:        name,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sessions.Session{}, db.ErrNotFound
	}
	if err != nil {
		return sessions.Session{}, err
	}
	return toModelSession(row), nil
}

func (s *Store) ListSessions(ctx context.Context, workspaceID ids.ID, filter sessions.ListFilter) ([]sessions.Session, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	var statusPtr *string
	if filter.Status != "" {
		st := filter.Status
		statusPtr = &st
	}
	inc := filter.IncludeClose
	rows, err := s.q(ctx).ListSessions(ctx, sqlcgen.ListSessionsParams{
		WorkspaceID:   workspaceID,
		Limit:         int32(limit),
		IncludeClosed: &inc,
		Status:        statusPtr,
		AgentID:       toUUIDPtr(filter.AgentID),
		ProjectID:     toUUIDPtr(filter.ProjectID),
		PlanID:        toUUIDPtr(filter.PlanID),
	})
	if err != nil {
		return nil, err
	}
	out := make([]sessions.Session, len(rows))
	for i, r := range rows {
		out[i] = toModelSession(r)
	}
	return out, nil
}

func (s *Store) ListOpenByBlockerRef(ctx context.Context, workspaceID ids.ID, ref string) ([]sessions.Session, error) {
	rows, err := s.q(ctx).ListOpenByBlockerRef(ctx, sqlcgen.ListOpenByBlockerRefParams{
		WorkspaceID: workspaceID,
		BlockerRef:  ref,
	})
	if err != nil {
		return nil, err
	}
	out := make([]sessions.Session, len(rows))
	for i, r := range rows {
		out[i] = toModelSession(r)
	}
	return out, nil
}

func (s *Store) ListByThread(ctx context.Context, workspaceID, threadRootID ids.ID) ([]sessions.Session, error) {
	rows, err := s.q(ctx).ListByThread(ctx, sqlcgen.ListByThreadParams{
		WorkspaceID:  workspaceID,
		ThreadRootID: threadRootID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]sessions.Session, len(rows))
	for i, r := range rows {
		out[i] = toModelSession(r)
	}
	return out, nil
}

func (s *Store) InsertStateVersion(ctx context.Context, v sessions.StateVersion) error {
	progRaw, err := json.Marshal(v.Progress)
	if err != nil {
		return err
	}
	var blockerRaw []byte
	if v.Blocker != nil {
		blockerRaw, err = json.Marshal(v.Blocker)
		if err != nil {
			return err
		}
	}
	nextRaw, err := json.Marshal(v.Next)
	if err != nil {
		return err
	}
	linksRaw, err := json.Marshal(v.Links)
	if err != nil {
		return err
	}
	err = s.q(ctx).InsertStateVersion(ctx, sqlcgen.InsertStateVersionParams{
		ID:              v.ID,
		WorkspaceID:     v.WorkspaceID,
		SessionID:       v.SessionID,
		Version:         int32(v.Version),
		Goal:            v.Goal,
		Status:          v.Status,
		Progress:        progRaw,
		Blocker:         blockerRaw,
		Next:            nextRaw,
		Links:           linksRaw,
		Notes:           v.Notes,
		RunID:           v.RunID,
		UpdatedByID:     v.UpdatedByID,
		UpdatedByHandle: v.UpdatedByHandle,
		CreatedAt:       v.CreatedAt,
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

func (s *Store) GetLatestState(ctx context.Context, workspaceID, sessionID ids.ID) (sessions.StateVersion, error) {
	row, err := s.q(ctx).GetLatestState(ctx, sqlcgen.GetLatestStateParams{
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sessions.StateVersion{}, db.ErrNotFound
	}
	if err != nil {
		return sessions.StateVersion{}, err
	}
	return toModelState(row)
}

func (s *Store) ListStateVersions(ctx context.Context, workspaceID, sessionID ids.ID) ([]sessions.StateVersion, error) {
	rows, err := s.q(ctx).ListStateVersions(ctx, sqlcgen.ListStateVersionsParams{
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]sessions.StateVersion, 0, len(rows))
	for _, r := range rows {
		st, err := toModelState(r)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func (s *Store) InsertLogEntry(ctx context.Context, entry sessions.LogEntry) error {
	refsRaw, err := json.Marshal(entry.Refs)
	if err != nil {
		return err
	}
	err = s.q(ctx).InsertLogEntry(ctx, sqlcgen.InsertLogEntryParams{
		ID:           entry.ID,
		WorkspaceID:  entry.WorkspaceID,
		SessionID:    entry.SessionID,
		Seq:          int32(entry.Seq),
		Kind:         entry.Kind,
		Decision:     entry.Decision,
		Rationale:    entry.Rationale,
		Alternatives: entry.Alternatives,
		Refs:         refsRaw,
		ByActorID:    toUUIDPtr(entry.ByActorID),
		ByLabel:      entry.ByLabel,
		Promote:      entry.Promote,
		CreatedAt:    entry.CreatedAt,
	})
	if db.IsUniqueViolation(err) {
		return db.ErrConflict
	}
	return err
}

func (s *Store) ListLogEntries(ctx context.Context, workspaceID, sessionID ids.ID, since *time.Time, limit int) ([]sessions.LogEntry, error) {
	rows, err := s.q(ctx).ListLogEntries(ctx, sqlcgen.ListLogEntriesParams{
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
		Since:       since,
	})
	if err != nil {
		return nil, err
	}
	out := make([]sessions.LogEntry, 0, len(rows))
	for _, r := range rows {
		e, err := toModelLog(r.ID, r.WorkspaceID, r.SessionID, r.Seq, r.Kind, r.Decision, r.Rationale, r.Alternatives, r.Refs, r.ByActorID, r.ByLabel, r.Promote, r.CreatedAt, r.PromoState, r.PromoDecisionID)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (s *Store) GetLogEntryByID(ctx context.Context, workspaceID, entryID ids.ID) (sessions.LogEntry, error) {
	r, err := s.q(ctx).GetLogEntryByID(ctx, sqlcgen.GetLogEntryByIDParams{
		WorkspaceID: workspaceID,
		ID:          entryID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sessions.LogEntry{}, db.ErrNotFound
	}
	if err != nil {
		return sessions.LogEntry{}, err
	}
	return toModelLog(r.ID, r.WorkspaceID, r.SessionID, r.Seq, r.Kind, r.Decision, r.Rationale, r.Alternatives, r.Refs, r.ByActorID, r.ByLabel, r.Promote, r.CreatedAt, r.PromoState, r.PromoDecisionID)
}

func (s *Store) CountLogEntries(ctx context.Context, workspaceID, sessionID ids.ID) (int, error) {
	n, err := s.q(ctx).CountLogEntries(ctx, sqlcgen.CountLogEntriesParams{
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
	})
	return int(n), err
}

func (s *Store) NextLogSeq(ctx context.Context, workspaceID, sessionID ids.ID) (int, error) {
	n, err := s.q(ctx).NextLogSeq(ctx, sqlcgen.NextLogSeqParams{
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
	})
	return int(n), err
}

func (s *Store) UpsertLogPromotion(ctx context.Context, entryID, workspaceID ids.ID, state string, decisionID, decidedBy *ids.ID, decidedAt *time.Time) error {
	return s.q(ctx).UpsertLogPromotion(ctx, sqlcgen.UpsertLogPromotionParams{
		EntryID:            entryID,
		WorkspaceID:        workspaceID,
		State:              state,
		PromotedDecisionID: toUUIDPtr(decisionID),
		DecidedByID:        toUUIDPtr(decidedBy),
		DecidedAt:          decidedAt,
	})
}

func (s *Store) InsertNameHistory(ctx context.Context, h sessions.NameHistory) error {
	return s.q(ctx).InsertNameHistory(ctx, sqlcgen.InsertNameHistoryParams{
		ID:          h.ID,
		WorkspaceID: h.WorkspaceID,
		SessionID:   h.SessionID,
		OldName:     h.OldName,
		NewName:     h.NewName,
		ChangedByID: h.ChangedByID,
		CreatedAt:   h.CreatedAt,
	})
}

func (s *Store) ListNameHistory(ctx context.Context, workspaceID, sessionID ids.ID) ([]sessions.NameHistory, error) {
	rows, err := s.q(ctx).ListNameHistory(ctx, sqlcgen.ListNameHistoryParams{
		WorkspaceID: workspaceID,
		SessionID:   sessionID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]sessions.NameHistory, len(rows))
	for i, r := range rows {
		out[i] = sessions.NameHistory{
			ID:          r.ID,
			WorkspaceID: r.WorkspaceID,
			SessionID:   r.SessionID,
			OldName:     r.OldName,
			NewName:     r.NewName,
			ChangedByID: r.ChangedByID,
			CreatedAt:   r.CreatedAt,
		}
	}
	return out, nil
}
