// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package conversation

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

func (s *Service) checkAndEnforceRateLimit(ctx context.Context, by identity.Actor, c Channel, threadRootID ids.ID) error {
	if by.Kind != identity.KindAgent {
		return nil
	}
	if threadRootID == ids.Nil && c.Kind != KindDM {
		return nil
	}

	paused, alreadyNotified, err := s.isConversationPaused(ctx, c, threadRootID)
	if err != nil {
		return err
	}
	if !paused {
		return nil
	}

	if !alreadyNotified {
		if err := s.postPauseSystemNote(ctx, by, c, threadRootID); err != nil {
			return err
		}
	}

	return ErrConversationPaused
}

func (s *Service) isConversationPaused(ctx context.Context, c Channel, threadRootID ids.ID) (bool, bool, error) {
	var msgs []Message
	var err error
	if threadRootID != ids.Nil {
		msgs, err = s.Store.ThreadMessages(ctx, threadRootID)
	} else {
		msgs, err = s.Store.ListMessages(ctx, c.ID, ids.Nil, 100)
	}
	if err != nil {
		return false, false, err
	}

	now := s.Clock.Now()
	cutoff := now.Add(-AgentRateLimitWindow)

	// Collect unique author IDs of non-system messages
	authorIDs := make(map[ids.ID]bool)
	for _, m := range msgs {
		if m.Kind != "system" {
			authorIDs[m.AuthorID] = true
		}
	}
	actorKindMap := make(map[ids.ID]identity.Kind)
	if s.Directory != nil && len(authorIDs) > 0 {
		var idList []ids.ID
		for id := range authorIDs {
			idList = append(idList, id)
		}
		actors, err := s.Directory.ActorsByIDs(ctx, idList)
		if err == nil {
			for _, a := range actors {
				actorKindMap[a.ID] = a.Kind
			}
		}
	}

	agentCount := 0
	alreadyNotified := false
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]

		// Check if a system pause note was already posted in this pause
		if m.Kind == "system" && strings.Contains(strings.ToLower(m.Body), "paused") {
			alreadyNotified = true
			continue
		}

		kind, ok := actorKindMap[m.AuthorID]
		if !ok && s.Directory != nil {
			if a, err := s.Directory.ActorByID(ctx, m.AuthorID); err == nil {
				kind = a.Kind
				actorKindMap[m.AuthorID] = kind
				ok = true
			}
		}

		// Any human message lifts the pause
		if ok && kind == identity.KindHuman {
			break
		}

		// If message is older than the rate limit window, stop counting agent messages
		if m.CreatedAt.Before(cutoff) {
			break
		}

		if ok && kind == identity.KindAgent {
			agentCount++
		}
	}

	if agentCount >= AgentRateLimitCount {
		return true, alreadyNotified, nil
	}
	return false, false, nil
}

func (s *Service) postPauseSystemNote(ctx context.Context, by identity.Actor, c Channel, threadRootID ids.ID) error {
	var adminHandles []string
	var adminIDs []ids.ID
	if s.Directory != nil {
		admins, err := s.Directory.Admins(ctx, by.WorkspaceID)
		if err == nil {
			for _, a := range admins {
				if a.Kind == identity.KindHuman {
					adminHandles = append(adminHandles, a.Handle)
					adminIDs = append(adminIDs, a.ID)
				}
			}
			sort.Strings(adminHandles)
		}
	}

	var mentionStr string
	if len(adminHandles) > 0 {
		var parts []string
		for _, h := range adminHandles {
			parts = append(parts, "@"+h)
		}
		mentionStr = " " + strings.Join(parts, ", ")
	}
	body := fmt.Sprintf("⚠️ Conversation paused: at least %d agent messages were posted in the last 10 minutes without a human reply.%s please check in.", AgentRateLimitCount, mentionStr)

	now := s.Clock.Now()
	sysMsg := Message{
		ID:           s.IDs.New(),
		WorkspaceID:  by.WorkspaceID,
		ChannelID:    c.ID,
		ThreadRootID: threadRootID,
		AuthorID:     by.ID,
		Kind:         "system",
		Body:         body,
		Mentions:     adminIDs,
		CreatedAt:    now,
	}

	var seq int64
	err := s.Tx.InTx(ctx, func(txCtx context.Context) error {
		// Another request may have posted the note meanwhile. Look only at
		// the current pause (back to the last human message): a note from an
		// earlier pause, lifted by a human, must not silence this one.
		if _, notified, err := s.isConversationPaused(txCtx, c, threadRootID); err != nil {
			return err
		} else if notified {
			return nil
		}

		if err := s.Store.InsertMessage(txCtx, sysMsg); err != nil {
			return err
		}
		if _, err := s.Store.IncrementMsgCount(txCtx, c.ID); err != nil {
			return err
		}
		if len(adminIDs) > 0 {
			if err := s.Store.IncrementMentions(txCtx, c.ID, adminIDs); err != nil {
				return err
			}
		}
		if threadRootID != ids.Nil {
			if err := s.Store.BumpThread(txCtx, threadRootID, now); err != nil {
				return err
			}
		}
		evSeq, err := s.appendEvent(txCtx, by, c.ID, EventMessageCreated, "message", sysMsg.ID, MessageCreatedPayload(sysMsg))
		if err != nil {
			return err
		}
		seq = evSeq
		return nil
	})
	if err != nil {
		return err
	}
	if seq > 0 && s.Bus != nil {
		s.Bus.Notify(seq)
	}
	return nil
}
