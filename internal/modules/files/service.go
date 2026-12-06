// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package files

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

type eventsAppender interface {
	Append(ctx context.Context, e *eventlog.Event) error
}

type busNotifier interface {
	Notify(seq int64)
}

// ConversationReader checks access and reads messages.
type ConversationReader interface {
	CanRead(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error)
	CanWrite(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error)
	MessageByID(ctx context.Context, id ids.ID) (conversation.Message, error)
	MemberIDs(ctx context.Context, channelID ids.ID) ([]ids.ID, error)
	ChannelByID(ctx context.Context, id ids.ID) (conversation.Channel, error)
}

// ChannelReader checks access to channels.
type ChannelReader = ConversationReader

// ActorReader loads actor metadata.
type ActorReader interface {
	ActorByID(ctx context.Context, id ids.ID) (identity.Actor, error)
}

// HostAssignee checks whether an agent has an assignment on a host.
type HostAssignee interface {
	Assignment(ctx context.Context, agentID ids.ID) (hosts.Assignment, error)
}

// FsPusher delivers an ephemeral fs.request frame to an agent's open connections.
type FsPusher interface {
	PushFsRequest(agentID ids.ID, requestID string) bool
}

// Service implements the business logic of the files module.
type Service struct {
	Store        Store
	Storage      StorageBackend
	Conversation ConversationReader
	Actors       ActorReader
	Hosts        HostAssignee
	Events       eventsAppender
	Bus          busNotifier
	Clock        clock.Clock
	IDs          ids.Generator
	Tx           db.TxRunner
	MaxUploadMB  int
	DetectMime   func(head []byte) string
	FsPusher     FsPusher
	FsRelay      *FsRelay
	FsTimeout    time.Duration
	Logger       *slog.Logger
	// Agents finds a person's agents for "My files" (round 54).
	Agents OwnedAgents
	// Notifier warns the owner at 80%, 95% and full (round 54); nil: none.
	Notifier StorageNotifier
}

// MaxUploadBytes returns the maximum allowed upload size in bytes.
func (s *Service) MaxUploadBytes() int64 {
	mb := s.MaxUploadMB
	if mb <= 0 {
		mb = DefaultMaxUploadMB
	}
	return int64(mb) * 1024 * 1024
}

// commit applies a state change and appends its event in one transaction
// (transactional outbox), then wakes the bus. A request that is no longer
// pending (the store reports a conflict) yields ErrInvalidRequestState.
func (s *Service) commit(ctx context.Context, change func(context.Context) error, workspaceID ids.ID, typ string, actorID, channelID, aggID ids.ID, payload any, at time.Time) error {
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := change(ctx); err != nil {
			return err
		}
		if s.Events == nil {
			return nil
		}
		ev, err := eventlog.NewEvent(s.IDs.New(), workspaceID, typ, actorID, channelID, "files", aggID, payload, at)
		if err != nil {
			return err
		}
		if err := s.Events.Append(ctx, &ev); err != nil {
			return err
		}
		seq = ev.Seq
		return nil
	})
	if errors.Is(err, db.ErrConflict) {
		return ErrInvalidRequestState
	}
	if err == nil && seq > 0 && s.Bus != nil {
		s.Bus.Notify(seq)
	}
	return err
}
