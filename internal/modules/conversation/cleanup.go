// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package conversation

import (
	"context"
	"errors"
	"time"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/systext"
	"colonyhall/internal/policy"
)

// Issue 131: getting rid of conversations no longer used. Messages are
// append-only, so nothing here deletes data: a person closes a DM for
// themselves or leaves a channel, an admin deletes a channel with a mark.

// CloseDM hides a DM from the caller's own lists until something new is
// written in it (or they open it again). The other members keep it; for an
// agent nothing changes. Humans only.
func (s *Service) CloseDM(ctx context.Context, by identity.Actor, channelID ids.ID) error {
	return s.setDMClosed(ctx, by, channelID, true)
}

// ReopenDM brings a closed DM back into the caller's lists.
func (s *Service) ReopenDM(ctx context.Context, by identity.Actor, channelID ids.ID) error {
	return s.setDMClosed(ctx, by, channelID, false)
}

func (s *Service) setDMClosed(ctx context.Context, by identity.Actor, channelID ids.ID, closed bool) error {
	if by.Kind != identity.KindHuman {
		return ErrForbidden
	}
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
		if err != nil {
			return err
		}
		if c.Kind != KindDM {
			return ErrNotDM
		}
		var count *int64
		if closed {
			count = &c.MsgCount
		}
		if err := s.Store.SetMemberClosed(ctx, c.ID, by.ID, count); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return ErrForbidden
			}
			return err
		}
		// Not a channel event: the gateway sends it to the viewer only.
		seq, err = s.appendEvent(ctx, by, ids.Nil, EventDMClosed, "channel", c.ID, DMClosed{ChannelID: c.ID.String(), Closed: closed})
		return err
	})
	if err != nil {
		return err
	}
	s.Bus.Notify(seq)
	return nil
}

// LeaveChannel takes the caller out of a channel, with a silent note. Humans
// only: an agent never leaves a channel by itself (Norbi, 2026-12-21). A DM's
// members are fixed; the last human admin of a private channel stays.
func (s *Service) LeaveChannel(ctx context.Context, by identity.Actor, channelID ids.ID) error {
	if by.Kind != identity.KindHuman {
		return ErrForbidden
	}
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
		if err != nil {
			return err
		}
		if c.Kind == KindDM {
			return ErrDMUnchangeable
		}
		if _, err := s.Store.Member(ctx, c.ID, by.ID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return ErrMemberNotFound
			}
			return err
		}
		if c.Kind == KindPrivate && by.IsAdmin() {
			if err := s.keepAnAdmin(ctx, c, by.ID); err != nil {
				return err
			}
		}
		// The note goes in while the caller can still write; an archived
		// channel takes no note.
		if !c.Archived() {
			if _, err := s.postChangeNote(ctx, by, c, s.text(ctx, by, systext.MemberLeft, by.Handle)); err != nil {
				return err
			}
		}
		if err := s.Store.RemoveMember(ctx, c.ID, by.ID, s.Clock.Now()); err != nil {
			return err
		}
		seq, err = s.appendEvent(ctx, by, c.ID, EventMemberRemoved, "channel", c.ID,
			MemberRemoved{ChannelID: c.ID.String(), ActorID: by.ID.String()})
		return err
	})
	if err != nil {
		return err
	}
	s.Bus.Notify(seq)
	return nil
}

// keepAnAdmin fails with ErrLastAdmin when no other human admin would stay
// in the private channel.
func (s *Service) keepAnAdmin(ctx context.Context, c Channel, leaving ids.ID) error {
	members, err := s.Store.ListMembers(ctx, c.ID)
	if err != nil {
		return err
	}
	for _, m := range members {
		if m.ActorID == leaving {
			continue
		}
		other, err := s.Directory.ActorByID(ctx, m.ActorID)
		if err == nil && other.Kind == identity.KindHuman && other.IsAdmin() {
			return nil
		}
	}
	return ErrLastAdmin
}

// DeleteChannel deletes a channel with a mark (admins only): it is archived
// first (read-only, its agent work stops, as ArchiveChannel), then hidden
// from every list but the admins' deleted list. Nothing is removed, and
// RestoreChannel brings it back (still archived).
func (s *Service) DeleteChannel(ctx context.Context, by identity.Actor, channelID ids.ID) (Channel, error) {
	if by.Kind != identity.KindHuman || !policy.CanManageMembers(subject(by)) {
		return Channel{}, ErrForbidden
	}
	c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
	if err != nil {
		return Channel{}, err
	}
	if c.Kind == KindDM {
		return Channel{}, ErrDMUnchangeable
	}
	if !c.Archived() {
		if c, err = s.ArchiveChannel(ctx, by, channelID); err != nil {
			return Channel{}, err
		}
	}
	return s.setDeleted(ctx, by, c.ID, true)
}

// RestoreChannel undoes DeleteChannel (admins only). The channel stays
// archived; UnarchiveChannel makes it writable again.
func (s *Service) RestoreChannel(ctx context.Context, by identity.Actor, channelID ids.ID) (Channel, error) {
	if by.Kind != identity.KindHuman || !policy.CanManageMembers(subject(by)) {
		return Channel{}, ErrForbidden
	}
	return s.setDeleted(ctx, by, channelID, false)
}

func (s *Service) setDeleted(ctx context.Context, by identity.Actor, channelID ids.ID, del bool) (Channel, error) {
	var out Channel
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
		if err != nil {
			return err
		}
		if c.Kind == KindDM {
			return ErrDMUnchangeable
		}
		out = c
		if c.Deleted() == del {
			return nil
		}
		var at *time.Time
		var who *ids.ID
		typ := EventChannelRestored
		if del {
			now, id := s.Clock.Now(), by.ID
			at, who, typ = &now, &id, EventChannelDeleted
		}
		if err := s.Store.SetDeleted(ctx, c.ID, at, who); err != nil {
			return err
		}
		out.DeletedAt, out.DeletedBy = at, who
		seq, err = s.appendEvent(ctx, by, c.ID, typ, "channel", c.ID, ChannelArchived{ChannelID: c.ID.String(), Name: c.Name})
		return err
	})
	if err != nil {
		return Channel{}, err
	}
	if seq > 0 {
		s.Bus.Notify(seq)
	}
	return out, nil
}

// ListDeletedChannels lists the workspace's deleted channels (admins only),
// for the Audit page.
func (s *Service) ListDeletedChannels(ctx context.Context, by identity.Actor) ([]ChannelView, error) {
	if by.Kind != identity.KindHuman || !by.IsAdmin() {
		return nil, ErrForbidden
	}
	all, err := s.Store.ChannelsForActor(ctx, by.WorkspaceID, by.ID, true)
	if err != nil {
		return nil, err
	}
	out := []ChannelView{}
	for _, v := range all {
		if v.Deleted() {
			out = append(out, v)
		}
	}
	return out, nil
}
