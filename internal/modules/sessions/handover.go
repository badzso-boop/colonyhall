// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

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
			ID:          s.IDs.New(),
			WorkspaceID: actor.WorkspaceID,
			SessionID:   newID,
			Seq:         logSeq,
			Kind:        LogHandover,
			Decision:    decisionLine,
			Rationale:   textutil.Clip(trimmedNote, MaxLogRationaleLen),
			Refs:        []string{},
			ByActorID:   &actor.ID,
			ByLabel:     "@" + actor.Handle,
			CreatedAt:   now,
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
