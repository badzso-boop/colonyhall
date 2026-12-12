// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

import (
	"context"
	"errors"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// GuardContextForThread builds the <colonyhall_session> context block for an agent run (§19.7).
func (s *Service) GuardContextForThread(ctx context.Context, actor identity.Actor, threadMsgID ids.ID, runRef string) (GuardContext, error) {
	rootID, _, _, err := s.resolveThreadRoot(ctx, actor, threadMsgID)
	if err != nil {
		return GuardContext{}, err
	}
	sess, err := s.Store.GetOpenByThreadAndAgent(ctx, actor.WorkspaceID, rootID, actor.ID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return GuardContext{}, ErrNotFound
		}
		return GuardContext{}, err
	}
	var stPtr *StateVersion
	if st, err := s.Store.GetLatestState(ctx, actor.WorkspaceID, sess.ID); err == nil {
		stPtr = &st
	}
	total, err := s.Store.CountLogEntries(ctx, actor.WorkspaceID, sess.ID)
	if err != nil {
		return GuardContext{}, err
	}
	limit := 5
	if sess.HandoverPending {
		limit = 0 // full log on first run after handover (§19.9)
	}
	allLog, err := s.Store.ListLogEntries(ctx, actor.WorkspaceID, sess.ID, nil, 0)
	if err != nil {
		return GuardContext{}, err
	}
	recent := allLog
	if limit > 0 && len(allLog) > limit {
		recent = allLog[len(allLog)-limit:]
	}
	since, _ := s.Since(ctx, actor, sess.ID, runRef)
	block := FormatSessionBlock(sess, stPtr, recent, total, since, sess.HandoverPending)
	mirror := FormatReadOnlyMirror(sess, stPtr, recent)
	return GuardContext{
		Session:     sess,
		LatestState: stPtr,
		RecentLog:   recent,
		TotalLog:    total,
		Since:       since,
		PromptBlock: block,
		ReadOnlyMD:  mirror,
	}, nil
}

// SyncFromNote keeps legacy note_set working on the session's notes field (§19.8, §19.12).
func (s *Service) SyncFromNote(ctx context.Context, actor identity.Actor, threadRootID ids.ID, text string) error {
	sess, _, err := s.EnsureForThread(ctx, actor, threadRootID, "")
	if err != nil {
		return err
	}
	prev, _ := s.Store.GetLatestState(ctx, actor.WorkspaceID, sess.ID)
	now := s.Clock.Now()
	sess.CurrentVersion++
	sess.UpdatedAt = now
	next := prev
	next.ID = s.IDs.New()
	next.WorkspaceID = actor.WorkspaceID
	next.SessionID = sess.ID
	next.Version = sess.CurrentVersion
	if next.Goal == "" {
		next.Goal = sess.Goal
	}
	if next.Status == "" {
		next.Status = sess.Status
	}
	if next.Progress == nil {
		next.Progress = []string{}
	}
	if next.Next == nil {
		next.Next = []string{}
	}
	if next.Links == nil {
		next.Links = []Link{}
	}
	next.Notes = textutil.Clip(text, MaxLegacyNoteLen)
	next.UpdatedByID = actor.ID
	next.UpdatedByHandle = actor.Handle
	next.CreatedAt = now

	return s.inTx(ctx, func(txCtx context.Context) error {
		if err := s.Store.UpdateSessionSummary(txCtx, sess); err != nil {
			return err
		}
		return s.Store.InsertStateVersion(txCtx, next)
	})
}

// LatestNoteText returns the session's notes field for legacy note_get (§19.8).
func (s *Service) LatestNoteText(ctx context.Context, actor identity.Actor, threadRootID ids.ID) (string, bool, error) {
	sess, err := s.Store.GetOpenByThreadAndAgent(ctx, actor.WorkspaceID, threadRootID, actor.ID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	st, err := s.Store.GetLatestState(ctx, actor.WorkspaceID, sess.ID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if st.Notes == "" {
		return "", false, nil
	}
	return st.Notes, true, nil
}
