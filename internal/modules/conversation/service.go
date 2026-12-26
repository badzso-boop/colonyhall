// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package conversation

import (
	"context"
	"errors"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/policy"
)

// Attachments handles file attachment validation and loading.
type Attachments interface {
	ValidateAndAttach(ctx context.Context, by identity.Actor, channelID ids.ID, messageID ids.ID, fileIDs []ids.ID) error
	// CopyToMessage attaches copies of a source message's live attachments
	// (those the caller may read) to a new message in another channel: a
	// forward (round 55). The copies belong to the caller and the target
	// channel; the content is shared, not stored again.
	CopyToMessage(ctx context.Context, by identity.Actor, sourceMessageID, channelID, messageID ids.ID) error
	AttachmentsForMessages(ctx context.Context, messageIDs []ids.ID) (map[ids.ID][]Attachment, error)
}

type CompactionReader interface {
	CompactionIDsBySystemMessageIDs(ctx context.Context, messageIDs []ids.ID) (map[ids.ID]ids.ID, error)
}

// Service holds the conversation use cases.
type Service struct {
	Store       Store
	Directory   identity.Directory
	Events      eventlog.Store
	Bus         bus.Bus
	Tx          db.TxRunner
	IDs         ids.Generator
	Clock       clock.Clock
	Attachments Attachments
	LinkCards   LinkCardProvider
	Compactions CompactionReader
	// Owned lists a person's agents: the agents' DMs they may read.
	Owned AgentOwners
}

// AgentOwners tells which agents a person owns (the identity service).
type AgentOwners interface {
	AgentIDsOwnedBy(ctx context.Context, workspaceID, ownerID ids.ID) ([]ids.ID, error)
}

// breakGlassSees: the operator's break-glass access (round 51b) sees the
// public channels only, never a DM or a private channel; everyone else is
// not limited here.
func breakGlassSees(a identity.Actor, kind ChannelKind) bool {
	return a.BreakGlass == nil || kind == KindPublic
}

func subject(a identity.Actor) policy.Subject {
	return policy.Subject{IsAdmin: a.IsAdmin(), IsAgent: a.Kind == identity.KindAgent, Halted: a.Halted}
}

func (s *Service) membership(ctx context.Context, channelID, actorID ids.ID) (policy.Membership, error) {
	m, err := s.Store.Member(ctx, channelID, actorID)
	if errors.Is(err, db.ErrNotFound) {
		return policy.Membership{}, nil
	}
	if err != nil {
		return policy.Membership{}, err
	}
	return policy.Membership{IsMember: true, CanWrite: m.CanWrite}, nil
}

// MaxBatchMembers bounds one batch add.
const MaxBatchMembers = 100

// CanRead implements Reader. Channels outside the actor's workspace are
// never readable, not even by an admin.
func (s *Service) CanRead(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error) {
	c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if !breakGlassSees(by, c.Kind) {
		return false, nil
	}
	mem, err := s.membership(ctx, channelID, by.ID)
	if err != nil {
		return false, err
	}
	if policy.CanReadChannel(subject(by), mem) {
		return true, nil
	}
	return s.observesAgentDM(ctx, by, c)
}

// observesAgentDM reports whether by owns an agent in a DM of agents alone.
// It is asked live, so the reading ends when the agent gets another owner.
func (s *Service) observesAgentDM(ctx context.Context, by identity.Actor, c Channel) (bool, error) {
	if c.Kind != KindDM || by.Kind != identity.KindHuman {
		return false, nil
	}
	memberIDs, err := s.Store.MemberIDs(ctx, c.ID)
	if err != nil {
		return false, err
	}
	members, err := s.Directory.ActorsByIDs(ctx, memberIDs)
	if err != nil || len(members) != len(memberIDs) {
		return false, err
	}
	isAgent, isOwn := make([]bool, len(members)), make([]bool, len(members))
	for i, m := range members {
		isAgent[i] = m.Kind == identity.KindAgent
		isOwn[i] = by.SeesAgent(m)
	}
	return policy.CanObserveAgentDM(subject(by), isAgent, isOwn), nil
}

// CanWrite implements Reader.
func (s *Service) CanWrite(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error) {
	if _, err := s.channelFor(ctx, by.WorkspaceID, channelID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	mem, err := s.membership(ctx, channelID, by.ID)
	if err != nil {
		return false, err
	}
	return policy.CanWriteChannel(subject(by), mem), nil
}

func (s *Service) appendEvent(ctx context.Context, by identity.Actor, channelID ids.ID, typ, aggType string, aggID ids.ID, payload any) (int64, error) {
	ev, err := eventlog.NewEvent(s.IDs.New(), by.WorkspaceID, typ, by.ID, channelID, aggType, aggID, payload, s.Clock.Now())
	if err != nil {
		return 0, err
	}
	if err := s.Events.Append(ctx, &ev); err != nil {
		return 0, err
	}
	return ev.Seq, nil
}
