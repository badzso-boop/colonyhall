// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// Pause pauses or resumes a session (§19.5: any <-> paused).
func (s *Service) Pause(ctx context.Context, actor identity.Actor, sessionID ids.ID, pause bool) (Session, error) {
	if actor.Halted {
		return Session{}, identity.ErrHalted
	}
	if actor.Kind != identity.KindHuman {
		return Session{}, ErrForbidden
	}
	sess, err := s.Store.GetSessionByID(ctx, actor.WorkspaceID, sessionID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Session{}, ErrNotFound
		}
		return Session{}, err
	}
	ok, err := s.canViewSession(ctx, actor, sess)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, ErrNotFound
	}
	if !actor.IsAdmin() {
		owner, err := s.Actors.ActorByID(ctx, sess.OwnerAgentID)
		if err != nil || owner.OwnerID != actor.ID {
			return Session{}, ErrForbidden
		}
	}
	return s.setPaused(ctx, actor.ID, actor.Handle, sess, pause, "")
}

// TakeOver pauses the session for a human and returns a copyable Markdown bundle (§19.9).
func (s *Service) TakeOver(ctx context.Context, actor identity.Actor, sessionID ids.ID) (TakeoverBundle, error) {
	sess, err := s.Pause(ctx, actor, sessionID, true)
	if err != nil {
		return TakeoverBundle{}, err
	}
	st, err := s.Store.GetLatestState(ctx, actor.WorkspaceID, sess.ID)
	var stPtr *StateVersion
	if err == nil {
		stPtr = &st
	}
	entries, err := s.Store.ListLogEntries(ctx, actor.WorkspaceID, sess.ID, nil, 0)
	if err != nil {
		return TakeoverBundle{}, err
	}
	return TakeoverBundle{
		Session:  sess,
		Markdown: FormatReadOnlyMirror(sess, stPtr, entries),
	}, nil
}

func (s *Service) setPaused(ctx context.Context, actorID ids.ID, actorHandle string, sess Session, pause bool, reason string) (Session, error) {
	if sess.IsClosed() {
		return Session{}, ErrInvalidTransition
	}
	oldStatus := sess.Status
	var targetStatus string
	if pause {
		if sess.Status == StatusPaused {
			return sess, nil
		}
		targetStatus = StatusPaused
		sess.PreviousStatus = oldStatus
	} else {
		if sess.Status != StatusPaused {
			return sess, nil
		}
		targetStatus = sess.PreviousStatus
		if targetStatus == "" {
			targetStatus = StatusActive
		}
		sess.PreviousStatus = ""
	}
	now := s.Clock.Now()
	prev, _ := s.Store.GetLatestState(ctx, sess.WorkspaceID, sess.ID)
	sess.Status = targetStatus
	sess.CurrentVersion++
	sess.UpdatedAt = now
	nextState := prev
	nextState.ID = s.IDs.New()
	nextState.WorkspaceID = sess.WorkspaceID
	nextState.SessionID = sess.ID
	nextState.Version = sess.CurrentVersion
	nextState.Goal = sess.Goal
	nextState.Status = targetStatus
	nextState.UpdatedByID = actorID
	nextState.UpdatedByHandle = actorHandle
	nextState.CreatedAt = now
	if nextState.Progress == nil {
		nextState.Progress = []string{}
	}
	if nextState.Next == nil {
		nextState.Next = []string{}
	}
	if nextState.Links == nil {
		nextState.Links = []Link{}
	}

	decisionText := fmt.Sprintf("%s → %s", oldStatus, targetStatus)
	if reason != "" {
		decisionText = textutil.Clip(fmt.Sprintf("%s (%s)", decisionText, reason), MaxLogDecisionLen)
	}
	byLabel := "@" + actorHandle
	if actorHandle == "system" {
		byLabel = "system"
	}

	msg, _ := s.Conv.MessageByID(ctx, sess.ThreadRootID)
	var seq1, seq2 int64
	err := s.inTx(ctx, func(txCtx context.Context) error {
		if err := s.Store.UpdateSessionSummary(txCtx, sess); err != nil {
			return err
		}
		if err := s.Store.InsertStateVersion(txCtx, nextState); err != nil {
			return err
		}
		logSeq, err := s.Store.NextLogSeq(txCtx, sess.WorkspaceID, sess.ID)
		if err != nil {
			return err
		}
		entry := LogEntry{
			ID:          s.IDs.New(),
			WorkspaceID: sess.WorkspaceID,
			SessionID:   sess.ID,
			Seq:         logSeq,
			Kind:        LogStatusChange,
			Decision:    decisionText,
			Refs:        []string{},
			ByLabel:     byLabel,
			CreatedAt:   now,
		}
		if err := s.Store.InsertLogEntry(txCtx, entry); err != nil {
			return err
		}
		seq1, err = s.emitEvent(txCtx, sess.WorkspaceID, actorID, msg.ChannelID, sess.ID, EventStateChanged, StateChangedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			OwnerAgentID: sess.OwnerAgentID.String(),
			Name:         sess.Name,
			OldStatus:    oldStatus,
			NewStatus:    targetStatus,
			Version:      sess.CurrentVersion,
			UpdatedBy:    byLabel,
		}, now)
		if err != nil {
			return err
		}
		seq2, err = s.emitEvent(txCtx, sess.WorkspaceID, actorID, msg.ChannelID, sess.ID, EventLogAdded, LogAddedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			EntryID:      entry.ID.String(),
			Seq:          entry.Seq,
			Kind:         entry.Kind,
			Decision:     entry.Decision,
			By:           entry.ByLabel,
		}, now)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	s.notifyBus(seq1)
	s.notifyBus(seq2)
	return sess, nil
}

// MarkStale marks the caller agent's session as stale after a run did not update state (§19.7).
func (s *Service) MarkStale(ctx context.Context, actor identity.Actor, sessionID ids.ID) (Session, error) {
	if actor.Halted {
		return Session{}, identity.ErrHalted
	}
	sess, err := s.Store.GetSessionByID(ctx, actor.WorkspaceID, sessionID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Session{}, ErrNotFound
		}
		return Session{}, err
	}
	if actor.Kind == identity.KindAgent && sess.OwnerAgentID != actor.ID {
		return Session{}, ErrForbidden
	}
	if actor.Kind == identity.KindHuman {
		ok, err := s.canViewSession(ctx, actor, sess)
		if err != nil || !ok {
			return Session{}, ErrNotFound
		}
	}
	if sess.Stale {
		return sess, nil
	}
	now := s.Clock.Now()
	sess.Stale = true
	sess.UpdatedAt = now
	msg, _ := s.Conv.MessageByID(ctx, sess.ThreadRootID)
	var seq int64
	err = s.inTx(ctx, func(txCtx context.Context) error {
		if err := s.Store.UpdateSessionSummary(txCtx, sess); err != nil {
			return err
		}
		var err error
		seq, err = s.emitEvent(txCtx, sess.WorkspaceID, actor.ID, msg.ChannelID, sess.ID, EventStale, StaleEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			OwnerAgentID: sess.OwnerAgentID.String(),
			Name:         sess.Name,
			Stale:        true,
		}, now)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	s.notifyBus(seq)
	return sess, nil
}

// RecordRunFailed appends a status_change entry for a failed run without inventing progress (§19.7).
func (s *Service) RecordRunFailed(ctx context.Context, actor identity.Actor, sessionID ids.ID, errorID string) (LogEntry, error) {
	sess, err := s.Store.GetSessionByID(ctx, actor.WorkspaceID, sessionID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return LogEntry{}, ErrNotFound
		}
		return LogEntry{}, err
	}
	if actor.Kind == identity.KindAgent && sess.OwnerAgentID != actor.ID {
		return LogEntry{}, ErrForbidden
	}
	decision := "run failed"
	if strings.TrimSpace(errorID) != "" {
		decision = fmt.Sprintf("run failed [error:%s]", strings.TrimSpace(errorID))
	}
	decision = textutil.Clip(decision, MaxLogDecisionLen)
	now := s.Clock.Now()
	msg, _ := s.Conv.MessageByID(ctx, sess.ThreadRootID)
	var entry LogEntry
	var seq int64
	err = s.inTx(ctx, func(txCtx context.Context) error {
		logSeq, err := s.Store.NextLogSeq(txCtx, sess.WorkspaceID, sess.ID)
		if err != nil {
			return err
		}
		entry = LogEntry{
			ID:          s.IDs.New(),
			WorkspaceID: sess.WorkspaceID,
			SessionID:   sess.ID,
			Seq:         logSeq,
			Kind:        LogStatusChange,
			Decision:    decision,
			Refs:        []string{},
			ByLabel:     "system",
			CreatedAt:   now,
		}
		if err := s.Store.InsertLogEntry(txCtx, entry); err != nil {
			return err
		}
		seq, err = s.emitEvent(txCtx, sess.WorkspaceID, actor.ID, msg.ChannelID, sess.ID, EventLogAdded, LogAddedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			EntryID:      entry.ID.String(),
			Seq:          entry.Seq,
			Kind:         entry.Kind,
			Decision:     entry.Decision,
			By:           entry.ByLabel,
		}, now)
		return err
	})
	if err != nil {
		return LogEntry{}, err
	}
	s.notifyBus(seq)
	return entry, nil
}

// Since summarizes what happened in the session/thread since runRef (and not done by the owner agent).
func (s *Service) Since(ctx context.Context, actor identity.Actor, sessionID ids.ID, runRef string) ([]string, error) {
	sess, err := s.Store.GetSessionByID(ctx, actor.WorkspaceID, sessionID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	ok, err := s.canViewSession(ctx, actor, sess)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}

	var sinceTime time.Time
	if s.Runs != nil {
		if ts, err := s.Runs.RunCreatedAt(ctx, actor.WorkspaceID, sess.OwnerAgentID, sess.ThreadRootID, runRef); err == nil {
			sinceTime = ts
		}
	}
	if sinceTime.IsZero() {
		if st, err := s.Store.GetLatestState(ctx, actor.WorkspaceID, sess.ID); err == nil {
			sinceTime = st.CreatedAt
		}
	}

	var lines []string
	entries, err := s.Store.ListLogEntries(ctx, actor.WorkspaceID, sess.ID, &sinceTime, 20)
	if err == nil {
		for _, e := range entries {
			if e.ByActorID != nil && *e.ByActorID == sess.OwnerAgentID {
				continue
			}
			if !e.CreatedAt.After(sinceTime) {
				continue
			}
			lines = append(lines, fmt.Sprintf("[%s] %s (%s)", e.Kind, e.Decision, e.ByLabel))
		}
	}

	if _, replies, err := s.Conv.Thread(ctx, actor, sess.ThreadRootID); err == nil {
		for _, m := range replies {
			if m.DeletedAt != nil || m.AuthorID == sess.OwnerAgentID {
				continue
			}
			if !sinceTime.IsZero() && !m.CreatedAt.After(sinceTime) {
				continue
			}
			h := s.actorHandle(ctx, m.AuthorID)
			lines = append(lines, fmt.Sprintf("Message from @%s: %q", h, textutil.OneLine(textutil.Clip(m.Body, 160))))
		}
	}
	return lines, nil
}
