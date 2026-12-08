// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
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

// Handover transfers a session to another agent (§19.9). Only humans (admin/owner) or orchestrators may call this.
func (s *Service) Handover(ctx context.Context, actor identity.Actor, sessionID *ids.ID, threadMsgID *ids.ID, toAgentID ids.ID, note string) (Session, Session, error) {
	if actor.Halted {
		return Session{}, Session{}, identity.ErrHalted
	}
	if actor.Kind != identity.KindHuman && actor.Role != "orchestrator" {
		return Session{}, Session{}, ErrForbidden
	}

	var oldSess Session
	var err error
	if sessionID != nil && *sessionID != ids.Nil {
		oldSess, err = s.Store.GetSessionByID(ctx, actor.WorkspaceID, *sessionID)
	} else if threadMsgID != nil && *threadMsgID != ids.Nil {
		var rootID ids.ID
		rootID, _, _, err = s.resolveThreadRoot(ctx, actor, *threadMsgID)
		if err != nil {
			return Session{}, Session{}, err
		}
		list, lerr := s.Store.ListByThread(ctx, actor.WorkspaceID, rootID)
		if lerr != nil {
			return Session{}, Session{}, lerr
		}
		for _, candidate := range list {
			if !candidate.IsClosed() {
				oldSess = candidate
				err = nil
				break
			}
		}
		if oldSess.ID == ids.Nil {
			err = db.ErrNotFound
		}
	} else {
		return Session{}, Session{}, ErrNotFound
	}
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Session{}, Session{}, ErrNotFound
		}
		return Session{}, Session{}, err
	}
	ok, err := s.canViewSession(ctx, actor, oldSess)
	if err != nil {
		return Session{}, Session{}, err
	}
	if !ok {
		return Session{}, Session{}, ErrNotFound
	}
	if oldSess.IsClosed() {
		return Session{}, Session{}, ErrSessionClosed
	}

	target, err := s.Actors.ActorByID(ctx, toAgentID)
	if err != nil || target.WorkspaceID != actor.WorkspaceID || target.Kind != identity.KindAgent {
		return Session{}, Session{}, ErrAgentNotFound
	}
	if oldSess.OwnerAgentID == target.ID {
		return Session{}, Session{}, &ValidationError{
			Code:    "invalid_field",
			Err:     ErrInvalidField,
			Message: "target agent already owns this session",
		}
	}

	trimmedNote := strings.TrimSpace(note)
	if trimmedNote == "" {
		trimmedNote = "Handed over to @" + target.Handle
	}
	if containsSecret(trimmedNote) {
		return Session{}, Session{}, ErrSecretDetected
	}

	prevState, err := s.Store.GetLatestState(ctx, actor.WorkspaceID, oldSess.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return Session{}, Session{}, err
	}
	prevLog, err := s.Store.ListLogEntries(ctx, actor.WorkspaceID, oldSess.ID, nil, 0)
	if err != nil {
		return Session{}, Session{}, err
	}

	now := s.Clock.Now()
	newID := s.IDs.New()
	fromHandle := s.actorHandle(ctx, oldSess.OwnerAgentID)
	decisionLine := textutil.OneLine(textutil.Clip(fmt.Sprintf("Handover @%s -> @%s: %s", fromHandle, target.Handle, trimmedNote), MaxLogDecisionLen))

	newSess := Session{
		ID:              newID,
		WorkspaceID:     actor.WorkspaceID,
		ThreadRootID:    oldSess.ThreadRootID,
		OwnerAgentID:    target.ID,
		Name:            oldSess.Name,
		Unnamed:         oldSess.Unnamed,
		PlanID:          oldSess.PlanID,
		WorkItemID:      oldSess.WorkItemID,
		ProjectID:       oldSess.ProjectID,
		Status:          StatusActive,
		Goal:            oldSess.Goal,
		CurrentVersion:  1,
		HandoverFromID:  &oldSess.ID,
		HandoverPending: true,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if oldSess.Status == StatusPlanning || oldSess.Status == StatusWaiting || oldSess.Status == StatusBlocked {
		newSess.Status = oldSess.Status
		newSess.BlockerWaitingFor = oldSess.BlockerWaitingFor
		newSess.BlockerRef = oldSess.BlockerRef
	}

	oldSess.Status = StatusAbandoned
	oldSess.HandoverToID = &newID
	oldSess.UpdatedAt = now

	newState := StateVersion{
		ID:              s.IDs.New(),
		WorkspaceID:     actor.WorkspaceID,
		SessionID:       newID,
		Version:         1,
		Goal:            newSess.Goal,
		Status:          newSess.Status,
		Progress:        append([]string(nil), prevState.Progress...),
		Blocker:         prevState.Blocker,
		Next:            append([]string(nil), prevState.Next...),
		Links:           append([]Link(nil), prevState.Links...),
		Notes:           prevState.Notes,
		UpdatedByID:     actor.ID,
		UpdatedByHandle: actor.Handle,
		CreatedAt:       now,
	}
	if newState.Progress == nil {
		newState.Progress = []string{}
	}
	if len(newState.Next) == 0 {
		newState.Next = []string{"Continue from handover"}
	}
	if newState.Links == nil {
		newState.Links = []Link{}
	}

	msg, _ := s.Conv.MessageByID(ctx, oldSess.ThreadRootID)
	var seq int64
	err = s.inTx(ctx, func(txCtx context.Context) error {
		// Abandon old session first so unique open name index frees up.
		if err := s.Store.UpdateSessionSummary(txCtx, oldSess); err != nil {
			return err
		}
		if err := s.Store.CreateSession(txCtx, newSess); err != nil {
			return err
		}
		if err := s.Store.InsertStateVersion(txCtx, newState); err != nil {
			return err
		}
		// Copy prior log entries + append handover entry to new session.
		logSeq := 0
		for _, oldE := range prevLog {
			logSeq++
			cloned := oldE
			cloned.ID = s.IDs.New()
			cloned.SessionID = newID
			cloned.Seq = logSeq
			if err := s.Store.InsertLogEntry(txCtx, cloned); err != nil {
				return err
			}
		}
		logSeq++
		handoverEntry := LogEntry{
			ID:           s.IDs.New(),
			WorkspaceID:  actor.WorkspaceID,
			SessionID:    newID,
			Seq:          logSeq,
			Kind:         LogHandover,
			Decision:     decisionLine,
			Rationale:    textutil.Clip(trimmedNote, MaxLogRationaleLen),
			Refs:         []string{},
			ByActorID:    &actor.ID,
			ByLabel:      "@" + actor.Handle,
			CreatedAt:    now,
		}
		if err := s.Store.InsertLogEntry(txCtx, handoverEntry); err != nil {
			return err
		}
		oldLogSeq, err := s.Store.NextLogSeq(txCtx, actor.WorkspaceID, oldSess.ID)
		if err != nil {
			return err
		}
		oldEntry := handoverEntry
		oldEntry.ID = s.IDs.New()
		oldEntry.SessionID = oldSess.ID
		oldEntry.Seq = oldLogSeq
		if err := s.Store.InsertLogEntry(txCtx, oldEntry); err != nil {
			return err
		}
		seq, err = s.emitEvent(txCtx, actor.WorkspaceID, actor.ID, msg.ChannelID, newSess.ID, EventHandover, HandoverEvent{
			OldSessionID: oldSess.ID.String(),
			NewSessionID: newSess.ID.String(),
			ThreadRootID: newSess.ThreadRootID.String(),
			FromAgentID:  oldSess.OwnerAgentID.String(),
			ToAgentID:    newSess.OwnerAgentID.String(),
			Name:         newSess.Name,
			Note:         trimmedNote,
		}, now)
		return err
	})
	if err != nil {
		return Session{}, Session{}, err
	}
	s.notifyBus(seq)
	return oldSess, newSess, nil
}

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

// HandleEvent reacts to question events for automatic blocked <-> active transitions (§19.5).
func (s *Service) HandleEvent(ctx context.Context, e eventlog.Event) error {
	switch e.Type {
	case question.EventAsked:
		var p question.Event
		if json.Unmarshal(e.Payload, &p) != nil {
			return nil
		}
		return s.onQuestionAsked(ctx, e, p)
	case question.EventAnswered, question.EventWithdrawn, question.EventExpired:
		var p question.Event
		if json.Unmarshal(e.Payload, &p) != nil {
			return nil
		}
		return s.onQuestionResolved(ctx, e, p)
	case question.EventEscalated:
		var p question.Event
		if json.Unmarshal(e.Payload, &p) != nil {
			return nil
		}
		return s.onQuestionEscalated(ctx, e, p)
	}
	return nil
}

func (s *Service) onQuestionAsked(ctx context.Context, e eventlog.Event, p question.Event) error {
	askedBy, err := ids.Parse(p.AskedBy)
	if err != nil {
		return nil
	}
	rootID, err := ids.Parse(p.ThreadRootID)
	if err != nil {
		return nil
	}
	sess, err := s.Store.GetOpenByThreadAndAgent(ctx, e.WorkspaceID, rootID, askedBy)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil
		}
		return err
	}
	if sess.IsClosed() || sess.Status == StatusPaused || sess.Status == StatusBlocked {
		return nil
	}
	waitingFor := "@human"
	if !p.ToHuman && p.ToActorID != "" {
		waitingFor = "@" + s.actorHandle(ctx, parseIDOrNil(p.ToActorID))
	}
	return s.applySystemTransition(ctx, sess, StatusBlocked, &Blocker{
		Text:       textutil.Clip(p.Text, MaxBlockerLen),
		WaitingFor: waitingFor,
		Ref:        p.FormattedNumber,
	}, fmt.Sprintf("%s → blocked (%s)", sess.Status, p.FormattedNumber))
}

func (s *Service) onQuestionResolved(ctx context.Context, e eventlog.Event, p question.Event) error {
	list, err := s.Store.ListOpenByBlockerRef(ctx, e.WorkspaceID, p.FormattedNumber)
	if err != nil {
		return err
	}
	reason := p.FormattedNumber + " " + strings.TrimPrefix(e.Type, "question.")
	for _, sess := range list {
		if sess.Status != StatusBlocked {
			continue
		}
		if err := s.applySystemTransition(ctx, sess, StatusActive, nil, fmt.Sprintf("blocked → active (%s)", reason)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) onQuestionEscalated(ctx context.Context, e eventlog.Event, p question.Event) error {
	list, err := s.Store.ListOpenByBlockerRef(ctx, e.WorkspaceID, p.FormattedNumber)
	if err != nil {
		return err
	}
	for _, sess := range list {
		if sess.Status != StatusBlocked {
			continue
		}
		prev, _ := s.Store.GetLatestState(ctx, sess.WorkspaceID, sess.ID)
		b := Blocker{Text: textutil.Clip(p.Text, MaxBlockerLen), WaitingFor: "@human", Ref: p.FormattedNumber}
		if prev.Blocker != nil && prev.Blocker.Text != "" {
			b.Text = prev.Blocker.Text
		}
		if err := s.applySystemTransition(ctx, sess, StatusBlocked, &b, fmt.Sprintf("%s escalated to @human", p.FormattedNumber)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) applySystemTransition(ctx context.Context, sess Session, newStatus string, blocker *Blocker, logDecision string) error {
	oldStatus := sess.Status
	now := s.Clock.Now()
	prev, _ := s.Store.GetLatestState(ctx, sess.WorkspaceID, sess.ID)
	sess.Status = newStatus
	sess.CurrentVersion++
	sess.UpdatedAt = now
	if blocker != nil {
		sess.BlockerWaitingFor = blocker.WaitingFor
		sess.BlockerRef = blocker.Ref
	} else {
		sess.BlockerWaitingFor = ""
		sess.BlockerRef = ""
	}
	nextState := prev
	nextState.ID = s.IDs.New()
	nextState.WorkspaceID = sess.WorkspaceID
	nextState.SessionID = sess.ID
	nextState.Version = sess.CurrentVersion
	nextState.Goal = sess.Goal
	nextState.Status = newStatus
	nextState.Blocker = blocker
	nextState.UpdatedByID = sess.OwnerAgentID
	nextState.UpdatedByHandle = "system"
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
			Decision:    textutil.Clip(logDecision, MaxLogDecisionLen),
			Refs:        []string{},
			ByLabel:     "system",
			CreatedAt:   now,
		}
		if err := s.Store.InsertLogEntry(txCtx, entry); err != nil {
			return err
		}
		seq1, err = s.emitEvent(txCtx, sess.WorkspaceID, sess.OwnerAgentID, msg.ChannelID, sess.ID, EventStateChanged, StateChangedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			OwnerAgentID: sess.OwnerAgentID.String(),
			Name:         sess.Name,
			OldStatus:    oldStatus,
			NewStatus:    newStatus,
			Version:      sess.CurrentVersion,
			WaitingFor:   sess.BlockerWaitingFor,
			BlockerRef:   sess.BlockerRef,
			UpdatedBy:    "system",
		}, now)
		if err != nil {
			return err
		}
		seq2, err = s.emitEvent(txCtx, sess.WorkspaceID, sess.OwnerAgentID, msg.ChannelID, sess.ID, EventLogAdded, LogAddedEvent{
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
		return err
	}
	s.notifyBus(seq1)
	s.notifyBus(seq2)
	return nil
}

func parseIDOrNil(s string) ids.ID {
	id, err := ids.Parse(s)
	if err != nil {
		return ids.Nil
	}
	return id
}

// ValidateStatusFilter checks if a status filter string is valid.
func ValidateStatusFilter(status string) bool {
	if status == "" {
		return true
	}
	return slices.Contains([]string{
		StatusPlanning, StatusActive, StatusWaiting, StatusBlocked,
		StatusPaused, StatusDone, StatusAbandoned,
	}, status)
}
