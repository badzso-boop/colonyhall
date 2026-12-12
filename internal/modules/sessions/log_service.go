// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// AddLog appends a decision log entry to the caller's open session on the thread (§19.6).
func (s *Service) AddLog(ctx context.Context, actor identity.Actor, threadMsgID ids.ID, in LogInput) (LogEntry, error) {
	if actor.Halted {
		return LogEntry{}, identity.ErrHalted
	}
	kind := strings.TrimSpace(in.Kind)
	if !AgentLogKinds[kind] {
		return LogEntry{}, &ValidationError{
			Code:    "invalid_log",
			Err:     ErrInvalidLog,
			Message: "kind must be one of decision, goal_changed, scope_cut, rule_exception",
		}
	}
	decision := strings.TrimSpace(in.Decision)
	if decision == "" || strings.ContainsAny(decision, "\r\n") {
		return LogEntry{}, &ValidationError{
			Code:    "invalid_log",
			Err:     ErrInvalidLog,
			Message: "decision must be a single non-empty line",
		}
	}
	if utf8.RuneCountInString(decision) > MaxLogDecisionLen {
		return LogEntry{}, &ValidationError{
			Code:    "invalid_log",
			Err:     ErrInvalidLog,
			Message: fmt.Sprintf("decision must be at most %d characters", MaxLogDecisionLen),
		}
	}
	rationale := strings.TrimSpace(in.Rationale)
	if rationale == "" {
		return LogEntry{}, &ValidationError{
			Code:    "invalid_log",
			Err:     ErrInvalidLog,
			Message: "rationale is required",
		}
	}
	if utf8.RuneCountInString(rationale) > MaxLogRationaleLen {
		return LogEntry{}, &ValidationError{
			Code:    "invalid_log",
			Err:     ErrInvalidLog,
			Message: fmt.Sprintf("rationale must be at most %d characters", MaxLogRationaleLen),
		}
	}
	alternatives := strings.TrimSpace(in.Alternatives)
	if utf8.RuneCountInString(alternatives) > MaxLogAltLen {
		return LogEntry{}, &ValidationError{
			Code:    "invalid_log",
			Err:     ErrInvalidLog,
			Message: fmt.Sprintf("alternatives must be at most %d characters", MaxLogAltLen),
		}
	}
	if containsSecret(decision) || containsSecret(rationale) || containsSecret(alternatives) {
		return LogEntry{}, &ValidationError{
			Code:    "secret_detected",
			Err:     ErrSecretDetected,
			Message: "secrets are forbidden in session log entries",
		}
	}
	for _, r := range in.Refs {
		if containsSecret(r) {
			return LogEntry{}, &ValidationError{
				Code:    "secret_detected",
				Err:     ErrSecretDetected,
				Message: "secrets are forbidden in session log entries",
			}
		}
	}

	sess, _, err := s.EnsureForThread(ctx, actor, threadMsgID, "")
	if err != nil {
		return LogEntry{}, err
	}
	msg, _ := s.Conv.MessageByID(ctx, sess.ThreadRootID)
	now := s.Clock.Now()

	refs := append([]string(nil), in.Refs...)
	if refs == nil {
		refs = []string{}
	}
	promoState := PromotionNone
	if in.Promote {
		promoState = PromotionPending
	}

	var entry LogEntry
	var seq int64
	err = s.inTx(ctx, func(txCtx context.Context) error {
		logSeq, err := s.Store.NextLogSeq(txCtx, actor.WorkspaceID, sess.ID)
		if err != nil {
			return err
		}
		entry = LogEntry{
			ID:             s.IDs.New(),
			WorkspaceID:    actor.WorkspaceID,
			SessionID:      sess.ID,
			Seq:            logSeq,
			Kind:           kind,
			Decision:       decision,
			Rationale:      rationale,
			Alternatives:   alternatives,
			Refs:           refs,
			ByActorID:      &actor.ID,
			ByLabel:        "@" + actor.Handle,
			Promote:        in.Promote,
			PromotionState: promoState,
			CreatedAt:      now,
		}
		if err := s.Store.InsertLogEntry(txCtx, entry); err != nil {
			return err
		}
		if in.Promote {
			if err := s.Store.UpsertLogPromotion(txCtx, entry.ID, actor.WorkspaceID, PromotionPending, nil, nil, nil); err != nil {
				return err
			}
		}
		seq, err = s.emitEvent(txCtx, actor.WorkspaceID, actor.ID, msg.ChannelID, sess.ID, EventLogAdded, LogAddedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			EntryID:      entry.ID.String(),
			Seq:          entry.Seq,
			Kind:         entry.Kind,
			Decision:     entry.Decision,
			By:           entry.ByLabel,
			Promote:      entry.Promote,
		}, now)
		return err
	})
	if err != nil {
		return LogEntry{}, err
	}
	s.notifyBus(seq)
	return entry, nil
}

// PromoteLogEntry approves or dismisses a promoted session log entry into the workspace D-NN log (§19.6).
func (s *Service) PromoteLogEntry(ctx context.Context, actor identity.Actor, sessionID, entryID ids.ID, approve bool) (LogEntry, error) {
	if actor.Halted {
		return LogEntry{}, identity.ErrHalted
	}
	if actor.Kind != identity.KindHuman || !actor.IsAdmin() {
		return LogEntry{}, ErrForbidden
	}
	sess, err := s.Store.GetSessionByID(ctx, actor.WorkspaceID, sessionID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return LogEntry{}, ErrNotFound
		}
		return LogEntry{}, err
	}
	ok, err := s.canViewSession(ctx, actor, sess)
	if err != nil {
		return LogEntry{}, err
	}
	if !ok {
		return LogEntry{}, ErrNotFound
	}
	entry, err := s.Store.GetLogEntryByID(ctx, actor.WorkspaceID, entryID)
	if err != nil || entry.SessionID != sess.ID {
		return LogEntry{}, ErrNotFound
	}
	if !entry.Promote || entry.PromotionState != PromotionPending {
		return LogEntry{}, ErrPromotionHandled
	}

	now := s.Clock.Now()
	newState := PromotionRejected
	var decisionID *ids.ID
	if approve {
		newState = PromotionApproved
		if s.Decisions != nil {
			did, err := s.Decisions.Promote(ctx, actor, entry.Decision, entry.Rationale, sess.ThreadRootID)
			if err != nil {
				return LogEntry{}, err
			}
			decisionID = &did
		}
	}
	if err := s.Store.UpsertLogPromotion(ctx, entry.ID, actor.WorkspaceID, newState, decisionID, &actor.ID, &now); err != nil {
		return LogEntry{}, err
	}
	entry.PromotionState = newState
	entry.PromotedDecisionID = decisionID
	return entry, nil
}

// ReadLog returns chronological log entries for a session or thread.
func (s *Service) ReadLog(ctx context.Context, actor identity.Actor, sessionID *ids.ID, threadMsgID *ids.ID, since *time.Time, limit int) ([]LogEntry, error) {
	var sess Session
	var err error
	if sessionID != nil && *sessionID != ids.Nil {
		sess, err = s.Store.GetSessionByID(ctx, actor.WorkspaceID, *sessionID)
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
	} else if threadMsgID != nil && *threadMsgID != ids.Nil {
		rootID, _, _, err := s.resolveThreadRoot(ctx, actor, *threadMsgID)
		if err != nil {
			return nil, err
		}
		sess, err = s.Store.GetLatestByThreadAndAgent(ctx, actor.WorkspaceID, rootID, actor.ID)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return nil, ErrNotFound
			}
			return nil, err
		}
	} else {
		return nil, ErrThreadNotFound
	}
	return s.Store.ListLogEntries(ctx, actor.WorkspaceID, sess.ID, since, limit)
}

// ListSessions lists visible sessions for the table view and session_list MCP tool (§19.11).
func (s *Service) ListSessions(ctx context.Context, actor identity.Actor, filter ListFilter) ([]Session, error) {
	if filter.Limit <= 0 || filter.Limit > 200 {
		filter.Limit = 100
	}
	all, err := s.Store.ListSessions(ctx, actor.WorkspaceID, filter)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, sess := range all {
		ok, err := s.canViewSession(ctx, actor, sess)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if filter.Query != "" {
			q := strings.ToLower(strings.TrimSpace(filter.Query))
			match := strings.Contains(strings.ToLower(sess.Name), q) ||
				strings.Contains(strings.ToLower(sess.Goal), q)
			if !match {
				hist, _ := s.Store.ListNameHistory(ctx, actor.WorkspaceID, sess.ID)
				for _, h := range hist {
					if strings.Contains(strings.ToLower(h.OldName), q) {
						match = true
						break
					}
				}
			}
			if !match {
				continue
			}
		}
		out = append(out, sess)
	}
	return out, nil
}

// ListByThread returns all visible sessions attached to a thread (§19.2, §19.11).
func (s *Service) ListByThread(ctx context.Context, actor identity.Actor, threadMsgID ids.ID) ([]Session, error) {
	rootID, _, _, err := s.resolveThreadRoot(ctx, actor, threadMsgID)
	if err != nil {
		return nil, err
	}
	all, err := s.Store.ListByThread(ctx, actor.WorkspaceID, rootID)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, sess := range all {
		ok, err := s.canViewSession(ctx, actor, sess)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, sess)
		}
	}
	return out, nil
}
