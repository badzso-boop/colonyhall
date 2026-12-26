// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package conversation

import (
	"context"
	"errors"
	"fmt"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/policy"
)

// CreateChannel creates a channel; the creator becomes its first member.
func (s *Service) CreateChannel(ctx context.Context, by identity.Actor, name, description string, kind ChannelKind) (Channel, error) {
	if !policy.CanCreateChannel(subject(by)) {
		return Channel{}, ErrForbidden
	}
	if err := ValidateName(name); err != nil {
		return Channel{}, err
	}
	if err := ValidateDescription(description); err != nil {
		return Channel{}, err
	}
	if kind == "" {
		kind = KindPublic
	}
	// A "dm" made here would be a channel nobody can rename, archive or
	// manage, and an unknown kind failed in the database (round 40).
	if kind != KindPublic && kind != KindPrivate {
		return Channel{}, ErrBadChannelKind
	}
	now := s.Clock.Now()
	c := Channel{
		ID:          s.IDs.New(),
		WorkspaceID: by.WorkspaceID,
		Kind:        kind,
		Name:        name,
		Description: description,
		CreatedBy:   by.ID,
		CreatedAt:   now,
	}
	var lastSeq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.CreateChannel(ctx, c); err != nil {
			if errors.Is(err, db.ErrConflict) {
				return fmt.Errorf("channel #%s already exists: %w", name, err)
			}
			return err
		}
		seq, err := s.appendEvent(ctx, by, c.ID, EventChannelCreated, "channel", c.ID,
			ChannelCreated{ChannelID: c.ID.String(), Kind: kind, Name: name})
		if err != nil {
			return err
		}
		lastSeq = seq
		seq, err = s.addMember(ctx, by, c, by.ID, true)
		if err != nil {
			return err
		}
		lastSeq = seq
		return nil
	})
	if err != nil {
		return Channel{}, err
	}
	s.Bus.Notify(lastSeq)
	return c, nil
}

// ListChannels lists the channels the actor may see, with unread counts and
// the actor's own mutes. Archived channels are left out unless an admin asks
// for them; deleted channels and the caller's closed DMs always are (issue
// 131: ListDeletedChannels lists the deleted ones).
func (s *Service) ListChannels(ctx context.Context, by identity.Actor, archived bool) ([]ChannelView, error) {
	all, err := s.Store.ChannelsForActor(ctx, by.WorkspaceID, by.ID, by.IsAdmin())
	if err != nil {
		return nil, err
	}
	if all, err = s.withObservedDMs(ctx, by, all); err != nil {
		return nil, err
	}
	archived = archived && by.IsAdmin()
	views := all[:0]
	for _, v := range all {
		if (!v.Archived() || archived) && !v.Deleted() && !v.Closed() && breakGlassSees(by, v.Kind) {
			views = append(views, v)
		}
	}
	if err := s.withMutes(ctx, by.ID, views); err != nil {
		return nil, err
	}
	for i := range views {
		if views[i].Kind == KindDM {
			if views[i].MemberIDs, err = s.Store.MemberIDs(ctx, views[i].ID); err != nil {
				return nil, err
			}
		}
	}
	return views, nil
}

// withObservedDMs adds the DMs the caller reads as an agent's owner; like an
// admin's view of a foreign DM they are not theirs: no unread, no mentions.
func (s *Service) withObservedDMs(ctx context.Context, by identity.Actor, list []ChannelView) ([]ChannelView, error) {
	if by.Kind != identity.KindHuman || by.IsAdmin() || by.BreakGlass != nil || s.Owned == nil {
		return list, nil
	}
	owned, err := s.Owned.AgentIDsOwnedBy(ctx, by.WorkspaceID, by.ID)
	if err != nil {
		return nil, err
	}
	seen := make(map[ids.ID]bool, len(list))
	for _, v := range list {
		seen[v.ID] = true
	}
	for _, agentID := range owned {
		of, err := s.Store.ChannelsForActor(ctx, by.WorkspaceID, agentID, false)
		if err != nil {
			return nil, err
		}
		for _, v := range of {
			if seen[v.ID] || v.Kind != KindDM {
				continue
			}
			seen[v.ID] = true
			ok, err := s.observesAgentDM(ctx, by, v.Channel)
			if err != nil {
				return nil, err
			}
			if ok {
				list = append(list, ChannelView{Channel: v.Channel})
			}
		}
	}
	return list, nil
}

// ResolveChannel finds a channel by name (with or without '#') and checks read access.
func (s *Service) ResolveChannel(ctx context.Context, by identity.Actor, name string) (Channel, error) {
	if len(name) > 0 && name[0] == '#' {
		name = name[1:]
	}
	c, err := s.Store.ChannelByName(ctx, by.WorkspaceID, name)
	if err != nil {
		return Channel{}, err
	}
	ok, err := s.CanRead(ctx, by, c.ID)
	if err != nil {
		return Channel{}, err
	}
	if !ok {
		return Channel{}, ErrForbidden
	}
	return c, nil
}

// channelFor loads a channel and hides it unless it belongs to the caller's
// workspace, so IDs from another workspace behave as if they did not exist.
func (s *Service) channelFor(ctx context.Context, workspaceID, channelID ids.ID) (Channel, error) {
	c, err := s.Store.ChannelByID(ctx, channelID)
	if err != nil {
		return Channel{}, err
	}
	if c.WorkspaceID != workspaceID {
		return Channel{}, db.ErrNotFound
	}
	return c, nil
}

// ChannelInWorkspace reports whether a channel exists in the workspace.
func (s *Service) ChannelInWorkspace(ctx context.Context, workspaceID, channelID ids.ID) (bool, error) {
	c, err := s.Store.ChannelByID(ctx, channelID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return c.WorkspaceID == workspaceID, nil
}

// ChannelIDsOf lists the channels (and DMs) an actor belongs to, in the
// caller's workspace (archiving an agent removes its memberships).
func (s *Service) ChannelIDsOf(ctx context.Context, by identity.Actor, actorID ids.ID) ([]ids.ID, error) {
	views, err := s.Store.ChannelsForActor(ctx, by.WorkspaceID, actorID, false)
	if err != nil {
		return nil, err
	}
	out := make([]ids.ID, len(views))
	for i, v := range views {
		out[i] = v.ID
	}
	return out, nil
}

// ChannelByID implements Reader.
func (s *Service) ChannelByID(ctx context.Context, id ids.ID) (Channel, error) {
	return s.Store.ChannelByID(ctx, id)
}
