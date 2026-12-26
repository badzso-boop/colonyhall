// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package conversation

import (
	"context"
	"errors"
	"strings"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/policy"
)

// SendInput is a message to send.
type SendInput struct {
	ChannelID    ids.ID
	ThreadRootID ids.ID
	ClientMsgID  string
	Body         string
	FileIDs      []ids.ID
	// CopyFilesFrom (a forward) copies that message's attachments to the
	// new one; the caller has checked that it may read the source.
	CopyFilesFrom ids.ID
	// Elaborate lets an agent exceed AgentMaxBody; set only when someone
	// asked for a detailed answer.
	Elaborate bool
	// NoThreadFollow keeps a thread reply from reaching the thread's agents
	// as a plain reply; set when the sender delivers it another way (a
	// question's answer reaches the asker as its own answer item).
	NoThreadFollow bool
	// Silent posts the message without delivery to any actor (no inbox items, no wake).
	Silent bool
	// OriginChannelID and OriginThreadID record where an agent request came from.
	// Set by agents through MCP send when target differs from origin.
	OriginChannelID ids.ID
	OriginThreadID  ids.ID // Nil: the main stream of a DM
	// AnswersMessageID links an agent's answer to the message it responds
	// to in another channel; kept only if the agent can read that message.
	AnswersMessageID ids.ID
	// Important (agents only, round 55): the message is a result, a decision
	// or something a human must act on; it is pinned when sent.
	Important bool
	// AlsoInChannel shows a thread reply in the channel too (round 55).
	AlsoInChannel bool
	// Blocks make it interactive (round 56c, agents and extension bots);
	// already validated with ParseBlocks. An empty body gets their text.
	Blocks []Block
	// ForwardedFromID is set by ForwardMessage only (checked there).
	ForwardedFromID ids.ID
}

// SendResult is the outcome of SendMessage: either a posted message, or
// (for an agent's bare acknowledgement) the 👍 reaction it became.
type SendResult struct {
	Message             *Message
	ConvertedToReaction *Reaction
}

// SendMessage posts a message. Sending again with the same ClientMsgID
// returns the original message instead of creating a duplicate. For agents
// the shared agent rules apply: bare acknowledgements become a 👍 reaction,
// and length and mention limits are enforced.
func (s *Service) SendMessage(ctx context.Context, by identity.Actor, in SendInput) (SendResult, error) {
	if by.Halted {
		return SendResult{}, identity.ErrHalted
	}
	if len(in.Blocks) > 0 && strings.TrimSpace(in.Body) == "" {
		in.Body = BlocksText(in.Blocks)
	}
	if len(in.Blocks) > 0 && by.Kind != identity.KindAgent {
		return SendResult{}, ErrBadBlocks
	}
	body, err := ValidateBody(in.Body)
	if err != nil {
		return SendResult{}, err
	}
	if len(in.ClientMsgID) > MaxClientMsgID {
		return SendResult{}, ErrInvalidClientID
	}
	if in.Important && by.Kind != identity.KindAgent {
		return SendResult{}, ErrImportantHumans
	}
	if by.Kind == identity.KindAgent && IsAcknowledgement(body) {
		return s.ackAsReaction(ctx, by, in)
	}
	if in.ClientMsgID != "" {
		existing, err := s.Store.MessageByClientID(ctx, by.ID, in.ClientMsgID)
		if err == nil {
			if s.Attachments != nil {
				atts, err := s.Attachments.AttachmentsForMessages(ctx, []ids.ID{existing.ID})
				if err == nil {
					existing.Attachments = atts[existing.ID]
				}
			}
			msgs := []Message{existing}
			s.enrichLinkCards(ctx, msgs)
			s.enrichOrigins(ctx, by, msgs)
			return SendResult{Message: &msgs[0]}, nil
		}
		if !errors.Is(err, db.ErrNotFound) {
			return SendResult{}, err
		}
	}
	c, err := s.channelFor(ctx, by.WorkspaceID, in.ChannelID)
	if err != nil {
		return SendResult{}, err
	}
	mem, err := s.membership(ctx, c.ID, by.ID)
	if err != nil {
		return SendResult{}, err
	}
	if !policy.CanWriteChannel(subject(by), mem) {
		return SendResult{}, ErrForbidden
	}
	// After the permission check: an outsider must not learn the state of a
	// private channel.
	if c.Archived() {
		return SendResult{}, ErrChannelArchived
	}
	if by.Kind == identity.KindAgent && c.AgentLocked() {
		return SendResult{}, ErrChannelLocked
	}
	if in.ThreadRootID != ids.Nil {
		root, err := s.Store.MessageByID(ctx, in.ThreadRootID)
		if err != nil || root.ChannelID != c.ID || root.ThreadRootID != ids.Nil {
			return SendResult{}, ErrBadThread
		}
	}
	// A DM shows its replies in the main stream anyway.
	if in.AlsoInChannel && (in.ThreadRootID == ids.Nil || c.Kind == KindDM) {
		return SendResult{}, ErrAlsoNeedsThread
	}
	if by.Kind == identity.KindAgent {
		if err := s.checkAndEnforceRateLimit(ctx, by, c, in.ThreadRootID); err != nil {
			return SendResult{}, err
		}
		if err := checkAgentMessage(body, len(MentionedHandles(body)), in.Elaborate); err != nil {
			return SendResult{}, err
		}
	}
	var originChannelID, originThreadID ids.ID
	if by.Kind == identity.KindAgent && in.OriginChannelID != ids.Nil && in.OriginThreadID == ids.Nil && c.ID != in.OriginChannelID {
		// A run for a DM's main stream has no thread; only a DM may be
		// named without one, and only by its member.
		if orig, err := s.channelFor(ctx, by.WorkspaceID, in.OriginChannelID); err == nil && orig.Kind == KindDM {
			if origMem, err := s.membership(ctx, orig.ID, by.ID); err == nil && origMem.IsMember {
				originChannelID = orig.ID
			}
		}
	}
	if by.Kind == identity.KindAgent && in.OriginChannelID != ids.Nil && in.OriginThreadID != ids.Nil {
		// Store origin only when target differs from origin.
		if c.ID != in.OriginChannelID || in.ThreadRootID != in.OriginThreadID {
			// Ignore origin if agent is not a member of the origin channel or thread does not exist.
			if origMem, err := s.membership(ctx, in.OriginChannelID, by.ID); err == nil && origMem.IsMember {
				if origThread, err := s.Store.MessageByID(ctx, in.OriginThreadID); err == nil && origThread.ChannelID == in.OriginChannelID {
					originChannelID = in.OriginChannelID
					originThreadID = in.OriginThreadID
				}
			}
		}
	}
	var answersID ids.ID
	if by.Kind == identity.KindAgent && in.AnswersMessageID != ids.Nil && (in.ThreadRootID != ids.Nil || c.Kind == KindDM) {
		answersID = s.checkedAnswers(ctx, by, c.ID, in.ThreadRootID, in.AnswersMessageID)
	}
	var msg Message
	var seq int64
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if in.ClientMsgID != "" {
			existing, err := s.Store.MessageByClientID(ctx, by.ID, in.ClientMsgID)
			if err == nil {
				if s.Attachments != nil {
					atts, err := s.Attachments.AttachmentsForMessages(ctx, []ids.ID{existing.ID})
					if err == nil {
						existing.Attachments = atts[existing.ID]
					}
				}
				msg = existing
				return nil
			}
			if !errors.Is(err, db.ErrNotFound) {
				return err
			}
		}
		mentions, err := s.resolveMentions(ctx, by, c.ID, body)
		if err != nil {
			return err
		}
		if in.Important {
			// Checked before the first write: the memory store cannot roll back.
			if err := s.checkAgentPinLimit(ctx, by, c.ID); err != nil {
				return err
			}
			if n, err := s.Store.CountActivePins(ctx, c.ID); err != nil {
				return err
			} else if n >= MaxPins {
				return ErrPinLimit
			}
		}
		now := s.Clock.Now()
		msg = Message{
			ID: s.IDs.New(), WorkspaceID: by.WorkspaceID, ChannelID: c.ID, ThreadRootID: in.ThreadRootID,
			AuthorID: by.ID, ClientMsgID: in.ClientMsgID, Kind: "text", Body: body,
			Mentions: mentions, CreatedAt: now,
			OriginChannelID: originChannelID, OriginThreadID: originThreadID,
			AnswersMessageID: answersID, Important: in.Important, AlsoInChannel: in.AlsoInChannel,
			ForwardedFromID: in.ForwardedFromID, Blocks: in.Blocks,
		}
		if err := s.Store.InsertMessage(ctx, msg); err != nil {
			return err
		}
		if len(in.FileIDs) > 0 || in.CopyFilesFrom != ids.Nil {
			if s.Attachments == nil {
				return errors.New("file attachments not supported")
			}
			if err := s.Attachments.ValidateAndAttach(ctx, by, c.ID, msg.ID, in.FileIDs); err != nil {
				return err
			}
			if in.CopyFilesFrom != ids.Nil {
				if err := s.Attachments.CopyToMessage(ctx, by, in.CopyFilesFrom, c.ID, msg.ID); err != nil {
					return err
				}
			}
			atts, err := s.Attachments.AttachmentsForMessages(ctx, []ids.ID{msg.ID})
			if err != nil {
				return err
			}
			msg.Attachments = atts[msg.ID]
		}
		count, err := s.Store.IncrementMsgCount(ctx, c.ID)
		if err != nil {
			return err
		}
		if mem.IsMember {
			if err := s.Store.SetSeen(ctx, c.ID, by.ID, count); err != nil {
				return err
			}
		}
		if err := s.Store.IncrementMentions(ctx, c.ID, mentions); err != nil {
			return err
		}
		if in.ThreadRootID != ids.Nil {
			if err := s.Store.BumpThread(ctx, in.ThreadRootID, now); err != nil {
				return err
			}
		}
		payload := MessageCreatedPayload(msg)
		payload.NoThreadFollow = in.NoThreadFollow
		payload.Silent = in.Silent
		seq, err = s.appendEvent(ctx, by, c.ID, EventMessageCreated, "message", msg.ID, payload)
		if err != nil || !in.Important {
			return err
		}
		pinSeq, err := s.pinInTx(ctx, by, c, msg)
		if pinSeq > 0 {
			seq = pinSeq
			msg.Pinned = true
		}
		return err
	})
	if err != nil {
		return SendResult{}, err
	}
	if seq > 0 {
		s.Bus.Notify(seq)
	}
	msgs := []Message{msg}
	s.enrichLinkCards(ctx, msgs)
	s.enrichOrigins(ctx, by, msgs)
	msg = msgs[0]
	return SendResult{Message: &msg}, nil
}

// checkedAnswers returns refID only if it is another actor's message, in a
// DM the agent belongs to, that was sent from exactly this channel and thread
// (another agent's request answered there), or that replies to the agent's
// own request sent from there (the reply-routing case). Anything else is
// dropped, so an agent cannot attach a link to an unrelated message.
func (s *Service) checkedAnswers(ctx context.Context, by identity.Actor, channelID, threadRootID, refID ids.ID) ids.ID {
	ref, err := s.Store.MessageByID(ctx, refID)
	if err != nil || ref.DeletedAt != nil || ref.AuthorID == by.ID {
		return ids.Nil
	}
	refCh, err := s.Store.ChannelByID(ctx, ref.ChannelID)
	if err != nil || refCh.Kind != KindDM {
		return ids.Nil
	}
	if mem, err := s.membership(ctx, ref.ChannelID, by.ID); err != nil || !mem.IsMember {
		return ids.Nil
	}
	// The request-origin case: ref is another agent's request to this agent,
	// sent from exactly this channel and thread; the answer goes there.
	if ref.OriginChannelID == channelID && ref.OriginThreadID == threadRootID {
		return ref.ID
	}
	var req Message
	if ref.ThreadRootID != ids.Nil {
		req, err = s.Store.MessageByID(ctx, ref.ThreadRootID)
	} else {
		req, err = s.Store.LatestTopLevelMessageByAuthor(ctx, ref.ChannelID, by.ID)
		if err == nil && req.CreatedAt.After(ref.CreatedAt) {
			return ids.Nil
		}
	}
	if err != nil || req.AuthorID != by.ID || req.OriginChannelID != channelID || req.OriginThreadID != threadRootID {
		return ids.Nil
	}
	return ref.ID
}

// ackAsReaction turns an agent's "ok"/"thanks" into a 👍 on the message it
// answers: the thread root, or else the newest message by someone else.
func (s *Service) ackAsReaction(ctx context.Context, by identity.Actor, in SendInput) (SendResult, error) {
	var target ids.ID
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.channelFor(ctx, by.WorkspaceID, in.ChannelID); err != nil {
			return err
		}
		target = in.ThreadRootID
		if target == ids.Nil {
			last, err := s.Store.LastMessageNotBy(ctx, in.ChannelID, by.ID)
			if errors.Is(err, db.ErrNotFound) {
				return ErrNothingToAck
			}
			if err != nil {
				return err
			}
			target = last.ID
		}
		var err error
		seq, err = s.reactInTx(ctx, by, target, ThumbsUp, true)
		return err
	})
	if err != nil {
		return SendResult{}, err
	}
	if seq > 0 {
		s.Bus.Notify(seq)
	}
	return SendResult{ConvertedToReaction: &Reaction{MessageID: target, ActorID: by.ID, Emoji: ThumbsUp}}, nil
}

// resolveMentions keeps the @handles that are members of the channel,
// excluding the author.
func (s *Service) resolveMentions(ctx context.Context, by identity.Actor, channelID ids.ID, body string) ([]ids.ID, error) {
	var out []ids.ID
	for _, h := range MentionedHandles(body) {
		a, err := s.Directory.ActorByHandle(ctx, by.WorkspaceID, h)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if a.ID == by.ID {
			continue
		}
		if _, err := s.Store.Member(ctx, channelID, a.ID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, a.ID)
	}
	return out, nil
}

// MessageCreatedPayload builds the event payload for a message.
func MessageCreatedPayload(m Message) MessageCreated {
	p := MessageCreated{
		MessageID: m.ID.String(), ChannelID: m.ChannelID.String(), AuthorID: m.AuthorID.String(),
		ClientMsgID: m.ClientMsgID, Kind: m.Kind, Body: m.Body, CreatedAt: m.CreatedAt,
		Mentions:      make([]string, 0, len(m.Mentions)),
		Attachments:   m.Attachments,
		Important:     m.Important,
		AlsoInChannel: m.AlsoInChannel,
		Blocks:        m.Blocks,
	}
	if m.ThreadRootID != ids.Nil {
		p.ThreadRootID = m.ThreadRootID.String()
	}
	for _, id := range m.Mentions {
		p.Mentions = append(p.Mentions, id.String())
	}
	return p
}

// PostSystemMessage posts a system message to a unit with optional file attachments.
// A system message never reaches a thread's agents as a plain reply
// (NoThreadFollow): its poster wakes whom it means with its own inbox item
// (live test, 2026-12-16: a Focus note a human's action posted in an item's
// thread woke the orchestrator, the reviewer and the worker, who had all
// written there, and each ran only to say the note was not for it).
func (s *Service) PostSystemMessage(ctx context.Context, workspaceID, channelID, threadRootID, authorID ids.ID, body string, fileIDs []ids.ID) (Message, error) {
	return s.postSystem(ctx, workspaceID, channelID, threadRootID, authorID, body, fileIDs, false)
}

// PostSilentSystemMessage posts a system message that is delivered to
// nobody (no inbox items, no wake): a note for whoever reads the chat.
func (s *Service) PostSilentSystemMessage(ctx context.Context, workspaceID, channelID, threadRootID, authorID ids.ID, body string) (Message, error) {
	return s.postSystem(ctx, workspaceID, channelID, threadRootID, authorID, body, nil, true)
}

func (s *Service) postSystem(ctx context.Context, workspaceID, channelID, threadRootID, authorID ids.ID, body string, fileIDs []ids.ID, silent bool) (Message, error) {
	now := s.Clock.Now()
	sysMsg := Message{
		ID:           s.IDs.New(),
		WorkspaceID:  workspaceID,
		ChannelID:    channelID,
		ThreadRootID: threadRootID,
		AuthorID:     authorID,
		Kind:         "system",
		Body:         body,
		CreatedAt:    now,
	}
	err := s.Tx.InTx(ctx, func(txCtx context.Context) error {
		if err := s.Store.InsertMessage(txCtx, sysMsg); err != nil {
			return err
		}
		if len(fileIDs) > 0 && s.Attachments != nil {
			by := identity.Actor{ID: authorID, WorkspaceID: workspaceID}
			if err := s.Attachments.ValidateAndAttach(txCtx, by, channelID, sysMsg.ID, fileIDs); err != nil {
				return err
			}
		}
		if _, err := s.Store.IncrementMsgCount(txCtx, channelID); err != nil {
			return err
		}
		if threadRootID != ids.Nil {
			if err := s.Store.BumpThread(txCtx, threadRootID, now); err != nil {
				return err
			}
		}
		by, err := s.Directory.ActorByID(txCtx, authorID)
		if err != nil {
			by = identity.Actor{ID: authorID, WorkspaceID: workspaceID}
		}
		payload := MessageCreatedPayload(sysMsg)
		payload.NoThreadFollow = true
		payload.Silent = silent
		_, err = s.appendEvent(txCtx, by, channelID, EventMessageCreated, "message", sysMsg.ID, payload)
		return err
	})
	if err != nil {
		return Message{}, err
	}
	return sysMsg, nil
}

// RetractMessage allows a human author to retract their own message.
func (s *Service) RetractMessage(ctx context.Context, by identity.Actor, messageID ids.ID) error {
	if by.Halted {
		return ErrForbidden
	}
	if by.Kind != identity.KindHuman {
		return ErrForbidden
	}
	m, err := s.Store.MessageByID(ctx, messageID)
	if err != nil {
		return err
	}
	if m.AuthorID != by.ID {
		return ErrForbidden
	}
	// Retracting changes the channel: a read-only member may not.
	if ok, err := s.CanWrite(ctx, by, m.ChannelID); err != nil {
		return err
	} else if !ok {
		return ErrForbidden
	}
	if m.DeletedAt != nil {
		return nil
	}
	now := s.Clock.Now()
	payload := MessageRetracted{
		MessageID:    m.ID.String(),
		ChannelID:    m.ChannelID.String(),
		ThreadRootID: m.ThreadRootID.String(),
		AuthorID:     m.AuthorID.String(),
		RetractedBy:  by.ID.String(),
		At:           now,
	}
	var seq int64
	err = s.Tx.InTx(ctx, func(txCtx context.Context) error {
		if err := s.Store.RetractMessage(txCtx, m.ID, by.ID, now); err != nil {
			return err
		}
		var err error
		seq, err = s.appendEvent(txCtx, by, m.ChannelID, EventMessageRetracted, "message", m.ID, payload)
		return err
	})
	if err != nil {
		return err
	}
	if seq > 0 && s.Bus != nil {
		s.Bus.Notify(seq)
	}
	return nil
}
