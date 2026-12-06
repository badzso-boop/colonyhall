// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package conversation

import (
	"context"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

// enrichOrigins fills the origin channel name and the answered message for
// the viewer, and hides both when the viewer cannot read that channel: a DM
// reader must not learn about a private channel, nor a channel reader about
// a DM.
func (s *Service) enrichOrigins(ctx context.Context, by identity.Actor, msgs []Message) {
	readable := map[ids.ID]bool{}
	canRead := func(channelID ids.ID) bool {
		if ok, seen := readable[channelID]; seen {
			return ok
		}
		ok, err := s.CanRead(ctx, by, channelID)
		readable[channelID] = err == nil && ok
		return readable[channelID]
	}
	for i := range msgs {
		if msgs[i].AnswersMessageID != ids.Nil {
			ref, err := s.Store.MessageByID(ctx, msgs[i].AnswersMessageID)
			if err == nil && ref.DeletedAt == nil && canRead(ref.ChannelID) {
				msgs[i].AnswersChannelID = ref.ChannelID
				msgs[i].AnswersAuthorID = ref.AuthorID
			} else {
				msgs[i].AnswersMessageID = ids.Nil
			}
		}
		if msgs[i].ForwardedFromID != ids.Nil {
			// The forward's mark names its source only to those who can read it.
			src, err := s.Store.MessageByID(ctx, msgs[i].ForwardedFromID)
			if err != nil || !canRead(src.ChannelID) {
				msgs[i].ForwardedFromID = ids.Nil
			}
		}
		if msgs[i].OriginChannelID != ids.Nil {
			ch, err := s.Store.ChannelByID(ctx, msgs[i].OriginChannelID)
			if err == nil && canRead(ch.ID) {
				msgs[i].OriginChannel = ch.Name
			} else {
				msgs[i].OriginChannelID = ids.Nil
				msgs[i].OriginThreadID = ids.Nil
			}
		}
	}
}

// LatestTopLevelMessageByAuthor returns the newest top-level message in the channel by the author.
func (s *Service) LatestTopLevelMessageByAuthor(ctx context.Context, channelID, authorID ids.ID) (Message, error) {
	return s.Store.LatestTopLevelMessageByAuthor(ctx, channelID, authorID)
}

func (s *Service) enrichLinkCards(ctx context.Context, msgs []Message) {
	if s.LinkCards == nil || len(msgs) == 0 {
		return
	}
	cardsMap, err := s.LinkCards.LinkCardsForMessages(ctx, msgs)
	if err != nil {
		return
	}
	for i := range msgs {
		msgs[i].LinkCards = cardsMap[msgs[i].ID]
	}
}

// ListMessages returns a page of messages, oldest first.
func (s *Service) ListMessages(ctx context.Context, by identity.Actor, channelID, before ids.ID, limit int) ([]Message, error) {
	ok, err := s.CanRead(ctx, by, channelID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrForbidden
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}
	msgs, err := s.Store.ListMessages(ctx, channelID, before, limit)
	if err != nil {
		return nil, err
	}
	msgs, err = s.withReplyParticipants(ctx, msgs)
	if err != nil {
		return nil, err
	}
	msgs, err = s.withReactions(ctx, msgs)
	if err != nil {
		return nil, err
	}
	msgs, err = s.withAttachments(ctx, msgs)
	if err != nil {
		return nil, err
	}
	if msgs, err = s.withPins(ctx, msgs); err != nil {
		return nil, err
	}
	s.enrichOrigins(ctx, by, msgs)
	return s.withCompactions(ctx, maskRetracted(msgs))
}

// withAttachments fills Message.Attachments for a slice of messages.
func (s *Service) withAttachments(ctx context.Context, msgs []Message) ([]Message, error) {
	if len(msgs) == 0 || s.Attachments == nil {
		return msgs, nil
	}
	idList := make([]ids.ID, len(msgs))
	for i, m := range msgs {
		idList[i] = m.ID
	}
	byMsg, err := s.Attachments.AttachmentsForMessages(ctx, idList)
	if err != nil {
		return nil, err
	}
	for i := range msgs {
		if atts, ok := byMsg[msgs[i].ID]; ok {
			msgs[i].Attachments = atts
		}
	}
	return msgs, nil
}

func (s *Service) withCompactions(ctx context.Context, msgs []Message) ([]Message, error) {
	if len(msgs) == 0 || s.Compactions == nil {
		return msgs, nil
	}
	idList := make([]ids.ID, len(msgs))
	for i, m := range msgs {
		idList[i] = m.ID
	}
	byMsg, err := s.Compactions.CompactionIDsBySystemMessageIDs(ctx, idList)
	if err != nil {
		return msgs, nil
	}
	for i := range msgs {
		if cid, ok := byMsg[msgs[i].ID]; ok {
			msgs[i].CompactionID = cid
		}
	}
	return msgs, nil
}

// MessagesInUnit returns messages in a unit (thread or main stream), oldest first,
// excluding retracted messages.
func (s *Service) MessagesInUnit(ctx context.Context, channelID, threadRootID ids.ID) ([]Message, error) {
	var msgs []Message
	var err error
	if threadRootID != ids.Nil {
		msgs, err = s.Store.ThreadMessages(ctx, threadRootID)
	} else {
		msgs, err = s.Store.MainStreamMessages(ctx, channelID)
	}
	if err != nil {
		return nil, err
	}
	active := msgs[:0]
	for _, m := range msgs {
		if m.DeletedAt == nil {
			active = append(active, m)
		}
	}
	msgs = active
	msgs, err = s.withAttachments(ctx, msgs)
	if err != nil {
		return nil, err
	}
	return s.withCompactions(ctx, msgs)
}

// MarkRead marks every message in the channel as seen by the actor.
func (s *Service) MarkRead(ctx context.Context, by identity.Actor, channelID ids.ID) error {
	return s.Tx.InTx(ctx, func(ctx context.Context) error {
		c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
		if err != nil {
			return err
		}
		if _, err := s.Store.Member(ctx, channelID, by.ID); err != nil {
			return err
		}
		return s.Store.SetSeen(ctx, channelID, by.ID, c.MsgCount)
	})
}

// MessageByID implements Reader.
func (s *Service) MessageByID(ctx context.Context, id ids.ID) (Message, error) {
	m, err := s.Store.MessageByID(ctx, id)
	if err != nil {
		return Message{}, err
	}
	return maskRetracted([]Message{m})[0], nil
}

// MessagesByIDs implements Reader.
func (s *Service) MessagesByIDs(ctx context.Context, idList []ids.ID) ([]Message, error) {
	msgs, err := s.Store.MessagesByIDs(ctx, idList)
	if err != nil {
		return nil, err
	}
	return maskRetracted(msgs), nil
}

// ThreadAuthorIDs implements Reader.
func (s *Service) ThreadAuthorIDs(ctx context.Context, rootID ids.ID) ([]ids.ID, error) {
	msgs, err := s.Store.ThreadMessages(ctx, rootID)
	if err != nil {
		return nil, err
	}
	seen := map[ids.ID]bool{}
	var out []ids.ID
	for _, m := range msgs {
		if !seen[m.AuthorID] {
			seen[m.AuthorID] = true
			out = append(out, m.AuthorID)
		}
	}
	return out, nil
}

// maskRetracted drops what a retracted message said, for every reader
// (the page, the API, agents' MCP tools); the row itself stays unchanged.
func maskRetracted(msgs []Message) []Message {
	for i := range msgs {
		if msgs[i].DeletedAt != nil {
			msgs[i].Body = ""
			msgs[i].Mentions = nil
			msgs[i].Reactions = nil
			msgs[i].Attachments = nil
			msgs[i].LinkCards = nil
		}
	}
	return msgs
}
