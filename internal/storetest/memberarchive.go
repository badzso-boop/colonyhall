// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// testMemberArchive: the per-member archive is an append-only list of
// transitions; an actor's state in a conversation is its latest row, even
// when several rows share a time, and it never touches another actor's or
// another conversation's state.
func testMemberArchive(t *testing.T, b Backend) {
	f := setup(t, b)
	ctx := db.WithWorkspace(context.Background(), f.ws.ID)
	st := b.Conversation
	other := conversation.Channel{ID: gen.New(), WorkspaceID: f.ws.ID, Kind: conversation.KindDM, Name: "dm-0123456789abcdef",
		CreatedBy: f.human.ID, CreatedAt: t0}
	must(t, st.CreateChannel(ctx, other))

	if _, err := st.ConversationArchive(ctx, f.channel.ID, f.human.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("no transition yet: want ErrNotFound, got %v", err)
	}
	put := func(channelID, actorID ids.ID, archived bool, at time.Time) {
		t.Helper()
		must(t, st.InsertConversationArchive(ctx, conversation.ConversationArchive{ID: gen.New(), WorkspaceID: f.ws.ID,
			ChannelID: channelID, ActorID: actorID, Archived: archived, ChangedBy: f.human.ID, ChangedAt: at}))
	}
	// Archive, unarchive and archive again at the same instant: the last row wins.
	put(f.channel.ID, f.human.ID, true, t0)
	put(f.channel.ID, f.human.ID, false, t0)
	put(f.channel.ID, f.human.ID, true, t0)
	a, err := st.ConversationArchive(ctx, f.channel.ID, f.human.ID)
	must(t, err)
	if !a.Archived || a.ChangedBy != f.human.ID || !a.ChangedAt.Equal(t0) {
		t.Fatalf("latest transition: %+v", a)
	}
	// The agent archived the DM, then unarchived it; the human the DM too.
	put(other.ID, f.agent.ID, true, t0.Add(time.Minute))
	put(other.ID, f.agent.ID, false, t0.Add(2*time.Minute))
	put(other.ID, f.human.ID, true, t0.Add(3*time.Minute))

	mine, err := st.ArchivedConversations(ctx, f.human.ID)
	must(t, err)
	if len(mine) != 2 {
		t.Fatalf("the human's archived conversations: %+v", mine)
	}
	got := map[ids.ID]time.Time{}
	for _, a := range mine {
		if !a.Archived || a.ActorID != f.human.ID {
			t.Fatalf("an archived conversation of someone else, or not archived: %+v", a)
		}
		got[a.ChannelID] = a.ChangedAt
	}
	if !got[f.channel.ID].Equal(t0) || !got[other.ID].Equal(t0.Add(3*time.Minute)) {
		t.Fatalf("archive times: %v", got)
	}
	if agents, err := st.ArchivedConversations(ctx, f.agent.ID); err != nil || len(agents) != 0 {
		t.Fatalf("the agent unarchived its only one: %+v %v", agents, err)
	}

	members, err := st.ArchivedMembers(ctx, other.ID)
	must(t, err)
	if len(members) != 1 || members[0].ActorID != f.human.ID || members[0].ChannelID != other.ID {
		t.Fatalf("the DM's archived members: %+v", members)
	}
	members, err = st.ArchivedMembers(ctx, f.channel.ID)
	must(t, err)
	if len(members) != 1 || members[0].ActorID != f.human.ID {
		t.Fatalf("the channel's archived members: %+v", members)
	}

	// Unarchiving appends: the history stays, the state changes.
	put(f.channel.ID, f.human.ID, false, t0.Add(4*time.Minute))
	if a, err := st.ConversationArchive(ctx, f.channel.ID, f.human.ID); err != nil || a.Archived {
		t.Fatalf("after unarchiving: %+v %v", a, err)
	}
	if members, err := st.ArchivedMembers(ctx, f.channel.ID); err != nil || len(members) != 0 {
		t.Fatalf("the channel has no archived members any more: %+v %v", members, err)
	}
}
