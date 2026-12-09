// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package conversation

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/systext"
	"colonyhall/internal/policy"
)

// ChannelMemberView is a channel member with actor details for clients.
type ChannelMemberView struct {
	ActorID     ids.ID
	Handle      string
	DisplayName string
	Kind        identity.Kind
	CanWrite    bool
}

// ListMembers lists members of channelID. Any actor who can read the channel may list its members.
func (s *Service) ListMembers(ctx context.Context, by identity.Actor, channelID ids.ID) ([]ChannelMemberView, error) {
	if _, err := s.channelFor(ctx, by.WorkspaceID, channelID); err != nil {
		return nil, err
	}
	canRead, err := s.CanRead(ctx, by, channelID)
	if err != nil {
		return nil, err
	}
	if !canRead {
		return nil, ErrForbidden
	}
	members, err := s.Store.ListMembers(ctx, channelID)
	if err != nil {
		return nil, err
	}
	out := make([]ChannelMemberView, 0, len(members))
	for _, m := range members {
		act, err := s.Directory.ActorByID(ctx, m.ActorID)
		if err != nil {
			continue
		}
		out = append(out, ChannelMemberView{
			ActorID:     m.ActorID,
			Handle:      act.Handle,
			DisplayName: act.DisplayName,
			Kind:        act.Kind,
			CanWrite:    m.CanWrite,
		})
	}
	return out, nil
}

// RemoveMember removes an actor from a channel or DM for another module
// (archiving an agent), without a note. Only admins may do this.
// Soft-removes the member. Removing the last human admin of a private
// channel is refused.
func (s *Service) RemoveMember(ctx context.Context, by identity.Actor, channelID, actorID ids.ID) error {
	return s.removeMember(ctx, by, channelID, actorID, false)
}

// RemoveChannelMember is RemoveMember for the channel editor: a DM's members
// are fixed, and the removal leaves a silent note in the channel.
func (s *Service) RemoveChannelMember(ctx context.Context, by identity.Actor, channelID, actorID ids.ID) error {
	return s.removeMember(ctx, by, channelID, actorID, true)
}

func (s *Service) removeMember(ctx context.Context, by identity.Actor, channelID, actorID ids.ID, editor bool) error {
	// The channel editor is for humans: agents never change a channel.
	if !policy.CanManageMembers(subject(by)) || (editor && by.Kind != identity.KindHuman) {
		return ErrForbidden
	}
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
		if err != nil {
			return err
		}
		if c.Kind == KindDM && editor {
			return ErrDMUnchangeable
		}
		target, err := s.Directory.ActorByID(ctx, actorID)
		if err != nil {
			return fmt.Errorf("actor: %w", err)
		}
		if target.WorkspaceID != by.WorkspaceID {
			return fmt.Errorf("actor: %w", db.ErrNotFound)
		}
		if _, err := s.Store.Member(ctx, c.ID, actorID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return ErrMemberNotFound
			}
			return err
		}
		if c.Kind == KindPrivate && target.Kind == identity.KindHuman && target.IsAdmin() {
			members, err := s.Store.ListMembers(ctx, c.ID)
			if err != nil {
				return err
			}
			hasOtherAdmin := false
			for _, m := range members {
				if m.ActorID == target.ID {
					continue
				}
				other, err := s.Directory.ActorByID(ctx, m.ActorID)
				if err != nil {
					continue
				}
				if other.Kind == identity.KindHuman && other.IsAdmin() {
					hasOtherAdmin = true
					break
				}
			}
			if !hasOtherAdmin {
				return ErrLastAdmin
			}
		}

		now := s.Clock.Now()
		if err := s.Store.RemoveMember(ctx, c.ID, actorID, now); err != nil {
			return err
		}
		seq, err = s.appendEvent(ctx, by, c.ID, EventMemberRemoved, "channel", c.ID,
			MemberRemoved{ChannelID: c.ID.String(), ActorID: actorID.String()})
		if err != nil || !editor {
			return err
		}
		seq, err = s.postChangeNote(ctx, by, c, s.text(ctx, by, systext.MemberRemoved, by.Handle, target.Handle))
		return err
	})
	if err != nil {
		return err
	}
	if seq > 0 {
		s.Bus.Notify(seq)
	}
	return nil
}

// AddMember adds an actor to a channel for another module (a new agent's
// channels, the dev seed), without a note. Only admins may do this. Adding
// an existing member is a no-op.
func (s *Service) AddMember(ctx context.Context, by identity.Actor, channelID, actorID ids.ID, canWrite bool) error {
	return s.addMembers(ctx, by, channelID, []ids.ID{actorID}, canWrite, false)
}

// AddMembers adds actors to a channel in one transaction for the channel
// editor (admins only) and writes one silent note naming the new members.
// Existing members are skipped; a DM's members are fixed.
func (s *Service) AddMembers(ctx context.Context, by identity.Actor, channelID ids.ID, actorIDs []ids.ID, canWrite bool) error {
	return s.addMembers(ctx, by, channelID, actorIDs, canWrite, true)
}

func (s *Service) addMembers(ctx context.Context, by identity.Actor, channelID ids.ID, actorIDs []ids.ID, canWrite, editor bool) error {
	if !policy.CanManageMembers(subject(by)) || (editor && by.Kind != identity.KindHuman) {
		return ErrForbidden
	}
	if len(actorIDs) == 0 || len(actorIDs) > MaxBatchMembers {
		return ErrMemberNotFound
	}
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
		if err != nil {
			return err
		}
		if c.Kind == KindDM && editor {
			return ErrDMUnchangeable
		}
		// Validate every target before the first write: the memory store
		// cannot roll back.
		targets := make([]identity.Actor, 0, len(actorIDs))
		seen := map[ids.ID]bool{}
		for _, id := range actorIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			target, err := s.Directory.ActorByID(ctx, id)
			if err != nil {
				return fmt.Errorf("actor: %w", err)
			}
			if target.WorkspaceID != by.WorkspaceID {
				return fmt.Errorf("actor: %w", db.ErrNotFound)
			}
			targets = append(targets, target)
		}
		var added []string
		for _, target := range targets {
			n, err := s.addMember(ctx, by, c, target.ID, canWrite)
			if err != nil {
				return err
			}
			if n > 0 {
				seq = n
				added = append(added, "@"+target.Handle)
			}
		}
		if len(added) == 0 || !editor {
			return nil
		}
		seq, err = s.postChangeNote(ctx, by, c, s.text(ctx, by, systext.MembersAdded, by.Handle, strings.Join(added, ", ")))
		return err
	})
	if err != nil {
		return err
	}
	if seq > 0 {
		s.Bus.Notify(seq)
	}
	return nil
}

// UpdateMember changes a member's write permission (admins, humans only,
// as the channel editor). It records channel.member_updated and leaves a
// silent note; setting the current value changes nothing. A DM's members
// are fixed.
func (s *Service) UpdateMember(ctx context.Context, by identity.Actor, channelID, actorID ids.ID, canWrite bool) (ChannelMemberView, error) {
	if !policy.CanManageMembers(subject(by)) || by.Kind != identity.KindHuman {
		return ChannelMemberView{}, ErrForbidden
	}
	var seq int64
	var view ChannelMemberView
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
		if err != nil {
			return err
		}
		if c.Kind == KindDM {
			return ErrDMUnchangeable
		}
		target, err := s.Directory.ActorByID(ctx, actorID)
		if err != nil {
			return fmt.Errorf("actor: %w", err)
		}
		if target.WorkspaceID != by.WorkspaceID {
			return fmt.Errorf("actor: %w", db.ErrNotFound)
		}
		m, err := s.Store.Member(ctx, c.ID, actorID)
		if errors.Is(err, db.ErrNotFound) {
			return ErrMemberNotFound
		}
		if err != nil {
			return err
		}
		view = ChannelMemberView{ActorID: target.ID, Handle: target.Handle, DisplayName: target.DisplayName,
			Kind: target.Kind, CanWrite: canWrite}
		if m.CanWrite == canWrite {
			return nil
		}
		if err := s.Store.SetMemberCanWrite(ctx, c.ID, actorID, canWrite); err != nil {
			return err
		}
		if _, err := s.appendEvent(ctx, by, c.ID, EventMemberUpdated, "channel", c.ID,
			MemberAdded{ChannelID: c.ID.String(), ActorID: actorID.String(), CanWrite: canWrite}); err != nil {
			return err
		}
		note := s.text(ctx, by, systext.MemberReadOnly, target.Handle)
		if canWrite {
			note = s.text(ctx, by, systext.MemberCanWrite, target.Handle)
		}
		seq, err = s.postChangeNote(ctx, by, c, note)
		return err
	})
	if err != nil {
		return ChannelMemberView{}, err
	}
	if seq > 0 {
		s.Bus.Notify(seq)
	}
	return view, nil
}

func (s *Service) addMember(ctx context.Context, by identity.Actor, c Channel, actorID ids.ID, canWrite bool) (int64, error) {
	if _, err := s.Store.Member(ctx, c.ID, actorID); err == nil {
		return 0, nil
	} else if !errors.Is(err, db.ErrNotFound) {
		return 0, err
	}
	m := Member{ChannelID: c.ID, ActorID: actorID, CanWrite: canWrite, MsgCount: c.MsgCount, JoinedAt: s.Clock.Now()}
	if err := s.Store.AddMember(ctx, m); err != nil {
		return 0, err
	}
	return s.appendEvent(ctx, by, c.ID, EventMemberAdded, "channel", c.ID,
		MemberAdded{ChannelID: c.ID.String(), ActorID: actorID.String(), CanWrite: canWrite})
}

// EnsureMember ensures that actorID is a member of channelID with write permission.
func (s *Service) EnsureMember(ctx context.Context, channelID, actorID ids.ID) error {
	m, err := s.Store.Member(ctx, channelID, actorID)
	if err == nil {
		if !m.CanWrite {
			// already a member, write is permitted
			return nil
		}
		return nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return err
	}
	mem := Member{
		ChannelID: channelID,
		ActorID:   actorID,
		CanWrite:  true,
		JoinedAt:  s.Clock.Now(),
	}
	return s.Store.AddMember(ctx, mem)
}

// MemberIDs implements Reader.
func (s *Service) MemberIDs(ctx context.Context, channelID ids.ID) ([]ids.ID, error) {
	return s.Store.MemberIDs(ctx, channelID)
}
