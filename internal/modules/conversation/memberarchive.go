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
)

// The per-member archive: one actor puts a conversation (a DM or a channel)
// away for themselves. It leaves their active list and becomes read-only for
// them; every other member keeps it live and can still write in it. This is
// not the admin's global channel archive (ArchiveChannel), which closes a
// channel for everyone and never applies to a DM.

// ArchiveForMe archives a conversation for the caller only (humans). The
// caller must be able to read it; anything else is db.ErrNotFound.
// Archiving what is already archived changes nothing.
func (s *Service) ArchiveForMe(ctx context.Context, by identity.Actor, channelID ids.ID) (ChannelView, error) {
	return s.setArchivedForMe(ctx, by, channelID, true)
}

// UnarchiveForMe brings a conversation the caller archived back to their
// active list and makes it writable for them again.
func (s *Service) UnarchiveForMe(ctx context.Context, by identity.Actor, channelID ids.ID) (ChannelView, error) {
	return s.setArchivedForMe(ctx, by, channelID, false)
}

func (s *Service) setArchivedForMe(ctx context.Context, by identity.Actor, channelID ids.ID, archive bool) (ChannelView, error) {
	// Agents have no list to tidy: an admin closes an agent DM for them.
	if by.Kind != identity.KindHuman {
		return ChannelView{}, ErrForbidden
	}
	ok, err := s.CanRead(ctx, by, channelID)
	if err != nil {
		return ChannelView{}, err
	}
	if !ok {
		return ChannelView{}, db.ErrNotFound
	}
	if err := s.changeArchives(ctx, by, channelID, []ids.ID{by.ID}, archive); err != nil {
		return ChannelView{}, err
	}
	return s.GetChannel(ctx, by, channelID)
}

// ArchiveAgentDM archives a DM whose members are all agents for every one of
// them at once (admins only): agents have no interface to do it themselves.
// While it is archived neither agent can write there or is woken by it.
func (s *Service) ArchiveAgentDM(ctx context.Context, by identity.Actor, channelID ids.ID) (AgentDM, error) {
	return s.setAgentDMArchived(ctx, by, channelID, true)
}

// UnarchiveAgentDM reopens an agent-to-agent DM for every agent in it (admins only).
func (s *Service) UnarchiveAgentDM(ctx context.Context, by identity.Actor, channelID ids.ID) (AgentDM, error) {
	return s.setAgentDMArchived(ctx, by, channelID, false)
}

// canManageAgentDMs is the admin check of the agents module (agents.admin):
// a person with the owner or admin role, not halted.
func canManageAgentDMs(by identity.Actor) bool {
	return by.Kind == identity.KindHuman && by.IsAdmin() && !by.Halted
}

func (s *Service) setAgentDMArchived(ctx context.Context, by identity.Actor, channelID ids.ID, archive bool) (AgentDM, error) {
	if !canManageAgentDMs(by) {
		return AgentDM{}, ErrForbidden
	}
	c, err := s.channelFor(ctx, by.WorkspaceID, channelID)
	if err != nil {
		return AgentDM{}, err
	}
	if !breakGlassSees(by, c.Kind) {
		return AgentDM{}, db.ErrNotFound
	}
	members, ok, err := s.agentDMMembers(ctx, c)
	if err != nil {
		return AgentDM{}, err
	}
	if !ok {
		return AgentDM{}, ErrNotAgentDM
	}
	if err := s.changeArchives(ctx, by, c.ID, members, archive); err != nil {
		return AgentDM{}, err
	}
	return s.agentDM(ctx, c, members)
}

// AgentDMs lists the workspace's DMs between agents with their archive
// state (admins only), for the agents page.
func (s *Service) AgentDMs(ctx context.Context, by identity.Actor) ([]AgentDM, error) {
	if !canManageAgentDMs(by) {
		return nil, ErrForbidden
	}
	views, err := s.Store.ChannelsForActor(ctx, by.WorkspaceID, by.ID, true)
	if err != nil {
		return nil, err
	}
	out := []AgentDM{}
	for _, v := range views {
		if v.Kind != KindDM || !breakGlassSees(by, v.Kind) {
			continue
		}
		members, ok, err := s.agentDMMembers(ctx, v.Channel)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		dm, err := s.agentDM(ctx, v.Channel, members)
		if err != nil {
			return nil, err
		}
		out = append(out, dm)
	}
	return out, nil
}

// agentDMMembers returns a DM's members when every one of them is an agent;
// ok is false for any other conversation.
func (s *Service) agentDMMembers(ctx context.Context, c Channel) ([]ids.ID, bool, error) {
	if c.Kind != KindDM {
		return nil, false, nil
	}
	members, err := s.Store.MemberIDs(ctx, c.ID)
	if err != nil || len(members) == 0 {
		return nil, false, err
	}
	actors, err := s.Directory.ActorsByIDs(ctx, members)
	if err != nil {
		return nil, false, err
	}
	if len(actors) != len(members) {
		return nil, false, nil
	}
	for _, a := range actors {
		if a.Kind != identity.KindAgent || a.WorkspaceID != c.WorkspaceID {
			return nil, false, nil
		}
	}
	return members, true, nil
}

// agentDM is the admin's view of an agent DM: archived while every member
// has it archived, since the latest of their archives.
func (s *Service) agentDM(ctx context.Context, c Channel, members []ids.ID) (AgentDM, error) {
	archived, err := s.Store.ArchivedMembers(ctx, c.ID)
	if err != nil {
		return AgentDM{}, err
	}
	since := map[ids.ID]time.Time{}
	for _, a := range archived {
		since[a.ActorID] = a.ChangedAt
	}
	dm := AgentDM{Channel: c, MemberIDs: members}
	var latest time.Time
	for _, id := range members {
		at, ok := since[id]
		if !ok {
			return dm, nil
		}
		if at.After(latest) {
			latest = at
		}
	}
	dm.ArchivedAt = &latest
	return dm, nil
}

// changeArchives moves each actor's own archive of the conversation to the
// wanted state, appending one row per actor that changes, and records one
// event naming them. Actors already in that state are skipped.
func (s *Service) changeArchives(ctx context.Context, by identity.Actor, channelID ids.ID, actorIDs []ids.ID, archive bool) error {
	var seq int64
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		// Read every state before the first write: the memory store cannot
		// roll back.
		var change []ids.ID
		for _, id := range actorIDs {
			cur, err := s.ArchivedFor(ctx, channelID, id)
			if err != nil {
				return err
			}
			if cur != archive {
				change = append(change, id)
			}
		}
		if len(change) == 0 {
			return nil
		}
		now := s.Clock.Now()
		ev := ConversationArchived{ChannelID: channelID.String(), ActorIDs: make([]string, 0, len(change))}
		for _, id := range change {
			if err := s.Store.InsertConversationArchive(ctx, ConversationArchive{ID: s.IDs.New(), WorkspaceID: by.WorkspaceID,
				ChannelID: channelID, ActorID: id, Archived: archive, ChangedBy: by.ID, ChangedAt: now}); err != nil {
				return err
			}
			ev.ActorIDs = append(ev.ActorIDs, id.String())
		}
		typ := EventConversationUnarchived
		if archive {
			typ = EventConversationArchived
		}
		// Not a channel event: the other members must not learn of it (the
		// gateway sends it to the actor who did it and those it names).
		var err error
		seq, err = s.appendEvent(ctx, by, ids.Nil, typ, "channel", channelID, ev)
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

// ArchivedFor implements Reader: whether the actor has archived the
// conversation for themselves now (it is then read-only for them).
func (s *Service) ArchivedFor(ctx context.Context, channelID, actorID ids.ID) (bool, error) {
	a, err := s.Store.ConversationArchive(ctx, channelID, actorID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return a.Archived, nil
}

// checkNotArchivedForMe refuses a write by an actor who archived the
// conversation for themselves. It runs after the permission checks, like
// the global archive's, so an outsider learns nothing.
func (s *Service) checkNotArchivedForMe(ctx context.Context, channelID, actorID ids.ID) error {
	archived, err := s.ArchivedFor(ctx, channelID, actorID)
	if err != nil {
		return err
	}
	if archived {
		return ErrArchivedForYou
	}
	return nil
}

// withArchives fills the viewer's own archive time into the views.
func (s *Service) withArchives(ctx context.Context, actorID ids.ID, views []ChannelView) error {
	archived, err := s.Store.ArchivedConversations(ctx, actorID)
	if err != nil {
		return err
	}
	if len(archived) == 0 {
		return nil
	}
	since := make(map[ids.ID]time.Time, len(archived))
	for _, a := range archived {
		since[a.ChannelID] = a.ChangedAt
	}
	for i := range views {
		if at, ok := since[views[i].ID]; ok {
			views[i].MemberArchivedAt = &at
		}
	}
	return nil
}

// ActiveOnly drops the conversations the viewer archived for themselves:
// the active list (the sidebar, the MCP channel list).
func ActiveOnly(views []ChannelView) []ChannelView {
	out := make([]ChannelView, 0, len(views))
	for _, v := range views {
		if v.MemberArchivedAt == nil {
			out = append(out, v)
		}
	}
	return out
}
