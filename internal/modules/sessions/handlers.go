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

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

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
