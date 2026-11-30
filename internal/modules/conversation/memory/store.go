// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package memory is the in-memory reference implementation of conversation.Store.
package memory

import (
	"bytes"
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

type memberKey struct{ channel, actor ids.ID }

// Store implements conversation.Store in memory.
type Store struct {
	mu       sync.RWMutex
	channels map[ids.ID]conversation.Channel
	members  map[memberKey]conversation.Member
	messages map[ids.ID]conversation.Message
	reacts   map[reactKey]reactRow
	mutes    map[memberKey]conversation.Mute
	reads    map[memberKey]time.Time // (thread root, actor) -> last read
	pins     []conversation.Pin
	actions  []conversation.Action
	// archives is append-only, oldest first: the latest row per (channel,
	// actor) is the state.
	archives []conversation.ConversationArchive
}

// InsertAction implements conversation.Store.
func (s *Store) InsertAction(_ context.Context, a conversation.Action) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.actions = append(s.actions, a)
	return nil
}

type reactKey struct {
	message, actor ids.ID
	emoji          string
}

type reactRow struct {
	r       conversation.Reaction
	removed bool
}

// New returns an empty store.
func New() *Store {
	return &Store{
		channels: map[ids.ID]conversation.Channel{},
		members:  map[memberKey]conversation.Member{},
		messages: map[ids.ID]conversation.Message{},
		reacts:   map[reactKey]reactRow{},
		mutes:    map[memberKey]conversation.Mute{},
		reads:    map[memberKey]time.Time{},
	}
}

// CreateChannel stores a channel, rejecting duplicate names.
func (s *Store) CreateChannel(_ context.Context, c conversation.Channel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.channels {
		if o.WorkspaceID == c.WorkspaceID && o.Name == c.Name {
			return db.ErrConflict
		}
	}
	s.channels[c.ID] = c
	return nil
}

// ChannelByID loads a channel.
func (s *Store) ChannelByID(_ context.Context, id ids.ID) (conversation.Channel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.channels[id]
	if !ok {
		return c, db.ErrNotFound
	}
	return c, nil
}

// ChannelByName loads a channel by name.
func (s *Store) ChannelByName(_ context.Context, workspaceID ids.ID, name string) (conversation.Channel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.channels {
		if c.WorkspaceID == workspaceID && c.Name == name {
			return c, nil
		}
	}
	return conversation.Channel{}, db.ErrNotFound
}

// ChannelsForActor lists channels with unread counts, sorted by name.
func (s *Store) ChannelsForActor(_ context.Context, workspaceID, actorID ids.ID, all bool) ([]conversation.ChannelView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []conversation.ChannelView
	for _, c := range s.channels {
		if c.WorkspaceID != workspaceID {
			continue
		}
		m, has := s.members[memberKey{c.ID, actorID}]
		isMember := has && m.LeftAt == nil
		if !isMember && !all {
			continue
		}
		v := conversation.ChannelView{Channel: c, IsMember: isMember}
		if isMember {
			v.Unread = c.MsgCount - m.MsgCount
			v.Mentions = m.MentionCount
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// AddMember stores a membership.
func (s *Store) AddMember(_ context.Context, m conversation.Member) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := memberKey{m.ChannelID, m.ActorID}
	if existing, ok := s.members[k]; ok && existing.LeftAt == nil {
		return db.ErrConflict
	}
	s.members[k] = m
	return nil
}

// RemoveMember soft-removes a membership.
func (s *Store) RemoveMember(_ context.Context, channelID, actorID ids.ID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := memberKey{channelID, actorID}
	m, ok := s.members[k]
	if !ok || m.LeftAt != nil {
		return db.ErrNotFound
	}
	m.LeftAt = &at
	s.members[k] = m
	return nil
}

// SetMemberCanWrite changes an active member's write permission.
func (s *Store) SetMemberCanWrite(_ context.Context, channelID, actorID ids.ID, canWrite bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := memberKey{channelID, actorID}
	m, ok := s.members[k]
	if !ok || m.LeftAt != nil {
		return db.ErrNotFound
	}
	m.CanWrite = canWrite
	s.members[k] = m
	return nil
}

// Member loads a membership.
func (s *Store) Member(_ context.Context, channelID, actorID ids.ID) (conversation.Member, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.members[memberKey{channelID, actorID}]
	if !ok || m.LeftAt != nil {
		return m, db.ErrNotFound
	}
	return m, nil
}

// MemberIDs lists the channel's members.
func (s *Store) MemberIDs(_ context.Context, channelID ids.ID) ([]ids.ID, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []ids.ID
	for k, m := range s.members {
		if k.channel == channelID && m.LeftAt == nil {
			out = append(out, k.actor)
		}
	}
	sortIDs(out)
	return out, nil
}

// ListMembers lists the channel's active members, ordered by joined_at.
func (s *Store) ListMembers(_ context.Context, channelID ids.ID) ([]conversation.Member, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []conversation.Member
	for k, m := range s.members {
		if k.channel == channelID && m.LeftAt == nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].JoinedAt.Before(out[j].JoinedAt)
	})
	return out, nil
}

// InsertMessage stores a message, rejecting a duplicate client id.
func (s *Store) InsertMessage(_ context.Context, m conversation.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.ClientMsgID != "" {
		for _, o := range s.messages {
			if o.AuthorID == m.AuthorID && o.ClientMsgID == m.ClientMsgID {
				return db.ErrConflict
			}
		}
	}
	m.Mentions = append([]ids.ID(nil), m.Mentions...)
	s.messages[m.ID] = m
	return nil
}

// MessageByID loads a message.
func (s *Store) MessageByID(_ context.Context, id ids.ID) (conversation.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.messages[id]
	if !ok {
		return m, db.ErrNotFound
	}
	return m, nil
}

// MessageByClientID loads a message by the author's client id.
func (s *Store) MessageByClientID(_ context.Context, authorID ids.ID, clientMsgID string) (conversation.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, m := range s.messages {
		if m.AuthorID == authorID && m.ClientMsgID == clientMsgID {
			return m, nil
		}
	}
	return conversation.Message{}, db.ErrNotFound
}

// MessagesByIDs loads several messages, oldest first.
func (s *Store) MessagesByIDs(_ context.Context, idList []ids.ID) ([]conversation.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []conversation.Message
	for _, id := range idList {
		if m, ok := s.messages[id]; ok {
			out = append(out, m)
		}
	}
	sortMessages(out)
	return out, nil
}

// ListMessages returns a page, oldest first.
func (s *Store) ListMessages(_ context.Context, channelID, before ids.ID, limit int) ([]conversation.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var all []conversation.Message
	for _, m := range s.messages {
		if m.ChannelID != channelID {
			continue
		}
		if before != ids.Nil && bytes.Compare(m.ID[:], before[:]) >= 0 {
			continue
		}
		all = append(all, m)
	}
	sortMessages(all)
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	return all, nil
}

// IncrementMsgCount bumps the channel's message count.
func (s *Store) IncrementMsgCount(_ context.Context, channelID ids.ID) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[channelID]
	if !ok {
		return 0, db.ErrNotFound
	}
	c.MsgCount++
	s.channels[channelID] = c
	return c.MsgCount, nil
}

// SetSeen records what the member has seen.
func (s *Store) SetSeen(_ context.Context, channelID, actorID ids.ID, count int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := memberKey{channelID, actorID}
	m, ok := s.members[k]
	if !ok || m.LeftAt != nil {
		return nil
	}
	if count > m.MsgCount {
		m.MsgCount = count
	}
	m.MentionCount = 0
	s.members[k] = m
	return nil
}

// IncrementMentions bumps the mention counters.
func (s *Store) IncrementMentions(_ context.Context, channelID ids.ID, actorIDs []ids.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range actorIDs {
		k := memberKey{channelID, a}
		if m, ok := s.members[k]; ok && m.LeftAt == nil {
			m.MentionCount++
			s.members[k] = m
		}
	}
	return nil
}

// BumpThread updates the root's reply counters.
func (s *Store) BumpThread(_ context.Context, rootID ids.ID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.messages[rootID]
	if !ok {
		return db.ErrNotFound
	}
	m.ReplyCount++
	m.LastReplyAt = &at
	s.messages[rootID] = m
	return nil
}

func sortMessages(ms []conversation.Message) {
	sort.Slice(ms, func(i, j int) bool { return bytes.Compare(ms[i].ID[:], ms[j].ID[:]) < 0 })
}

func sortIDs(list []ids.ID) {
	sort.Slice(list, func(i, j int) bool { return bytes.Compare(list[i][:], list[j][:]) < 0 })
}

// AddReaction adds or restores a reaction.
func (s *Store) AddReaction(_ context.Context, r conversation.Reaction) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := reactKey{r.MessageID, r.ActorID, r.Emoji}
	if row, ok := s.reacts[k]; ok && !row.removed {
		return false, nil
	}
	s.reacts[k] = reactRow{r: r}
	return true, nil
}

// RemoveReaction soft-removes a reaction.
func (s *Store) RemoveReaction(_ context.Context, messageID, actorID ids.ID, emoji string, _ time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := reactKey{messageID, actorID, emoji}
	row, ok := s.reacts[k]
	if !ok || row.removed {
		return false, nil
	}
	row.removed = true
	s.reacts[k] = row
	return true, nil
}

// ReactionsFor returns active reactions on the messages, oldest first.
func (s *Store) ReactionsFor(_ context.Context, messageIDs []ids.ID) ([]conversation.Reaction, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	want := map[ids.ID]bool{}
	for _, id := range messageIDs {
		want[id] = true
	}
	var out []conversation.Reaction
	for _, row := range s.reacts {
		if !row.removed && want[row.r.MessageID] {
			out = append(out, row.r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return bytes.Compare(out[i].ActorID[:], out[j].ActorID[:]) < 0
	})
	return out, nil
}

// ThreadMessages returns the root and its replies, oldest first.
func (s *Store) ThreadMessages(_ context.Context, rootID ids.ID) ([]conversation.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []conversation.Message
	for _, m := range s.messages {
		if m.ID == rootID || m.ThreadRootID == rootID {
			out = append(out, m)
		}
	}
	sortMessages(out)
	return out, nil
}

// ReplyParticipants returns up to max recent reply authors per thread root.
func (s *Store) ReplyParticipants(_ context.Context, rootIDs []ids.ID, max int) (map[ids.ID][]ids.ID, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[ids.ID][]ids.ID{}
	if max <= 0 {
		return out, nil
	}
	want := map[ids.ID]bool{}
	for _, id := range rootIDs {
		want[id] = true
	}
	var replies []conversation.Message
	for _, m := range s.messages {
		if want[m.ThreadRootID] && m.DeletedAt == nil {
			replies = append(replies, m)
		}
	}
	sortMessages(replies)
	// Newest reply first; each author once, at their latest reply.
	seen := map[ids.ID]map[ids.ID]bool{}
	for i := len(replies) - 1; i >= 0; i-- {
		m := replies[i]
		if seen[m.ThreadRootID] == nil {
			seen[m.ThreadRootID] = map[ids.ID]bool{}
		}
		if seen[m.ThreadRootID][m.AuthorID] || len(out[m.ThreadRootID]) >= max {
			continue
		}
		seen[m.ThreadRootID][m.AuthorID] = true
		out[m.ThreadRootID] = append(out[m.ThreadRootID], m.AuthorID)
	}
	return out, nil
}

// MainStreamMessages returns top-level messages in the channel, oldest first.
func (s *Store) MainStreamMessages(_ context.Context, channelID ids.ID) ([]conversation.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []conversation.Message
	for _, m := range s.messages {
		if m.ChannelID == channelID && m.ThreadRootID == ids.Nil {
			out = append(out, m)
		}
	}
	sortMessages(out)
	return out, nil
}

// LastMessageNotBy returns the newest message by someone else.
func (s *Store) LastMessageNotBy(_ context.Context, channelID, actorID ids.ID) (conversation.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best *conversation.Message
	for _, m := range s.messages {
		if m.ChannelID != channelID || m.AuthorID == actorID || m.DeletedAt != nil {
			continue
		}
		if best == nil || bytes.Compare(m.ID[:], best.ID[:]) > 0 {
			m := m
			best = &m
		}
	}
	if best == nil {
		return conversation.Message{}, db.ErrNotFound
	}
	return *best, nil
}

// LatestTopLevelMessageByAuthor returns the newest top-level message in the channel by the author.
func (s *Store) LatestTopLevelMessageByAuthor(_ context.Context, channelID, authorID ids.ID) (conversation.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best *conversation.Message
	for _, m := range s.messages {
		if m.ChannelID != channelID || m.AuthorID != authorID || m.ThreadRootID != ids.Nil {
			continue
		}
		if best == nil || m.CreatedAt.After(best.CreatedAt) || (m.CreatedAt.Equal(best.CreatedAt) && bytes.Compare(m.ID[:], best.ID[:]) > 0) {
			m := m
			best = &m
		}
	}
	if best == nil {
		return conversation.Message{}, db.ErrNotFound
	}
	return *best, nil
}

// RetractMessage marks a message as retracted.
func (s *Store) RetractMessage(_ context.Context, id ids.ID, deletedBy ids.ID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.messages[id]
	if !ok {
		return db.ErrNotFound
	}
	if m.DeletedAt != nil {
		return nil
	}
	delAt := at
	delBy := deletedBy
	m.DeletedAt = &delAt
	m.DeletedBy = &delBy
	s.messages[id] = m
	return nil
}

// UpdateChannel stores a new name and description, rejecting duplicate names.
func (s *Store) UpdateChannel(_ context.Context, id ids.ID, name, description string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return db.ErrNotFound
	}
	for _, o := range s.channels {
		if o.ID != id && o.WorkspaceID == c.WorkspaceID && o.Name == name {
			return db.ErrConflict
		}
	}
	c.Name, c.Description = name, description
	s.channels[id] = c
	return nil
}

// SetAgentLocked locks or unlocks a channel against agents.
func (s *Store) SetAgentLocked(_ context.Context, id ids.ID, at *time.Time, by *ids.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return db.ErrNotFound
	}
	c.AgentLockedAt, c.AgentLockedBy = at, by
	s.channels[id] = c
	return nil
}

// AgentLockedChannels lists the workspace's channels locked against agents.
func (s *Store) AgentLockedChannels(_ context.Context, workspaceID ids.ID) ([]ids.ID, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []ids.ID
	for id, c := range s.channels {
		if c.WorkspaceID == workspaceID && c.AgentLockedAt != nil {
			out = append(out, id)
		}
	}
	return out, nil
}

// SetArchived archives or unarchives a channel.
func (s *Store) SetArchived(_ context.Context, id ids.ID, at *time.Time, by *ids.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.channels[id]
	if !ok {
		return db.ErrNotFound
	}
	c.ArchivedAt, c.ArchivedBy = at, by
	s.channels[id] = c
	return nil
}

// SetMute stores a viewer's mute.
func (s *Store) SetMute(_ context.Context, m conversation.Mute) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mutes[memberKey{m.ChannelID, m.ActorID}] = m
	return nil
}

// DeleteMute removes a viewer's mute.
func (s *Store) DeleteMute(_ context.Context, actorID, channelID ids.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.mutes, memberKey{channelID, actorID})
	return nil
}

// Mutes returns the actor's mutes.
func (s *Store) Mutes(_ context.Context, actorID ids.ID) ([]conversation.Mute, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []conversation.Mute
	for _, m := range s.mutes {
		if m.ActorID == actorID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return bytes.Compare(out[i].ChannelID[:], out[j].ChannelID[:]) < 0 })
	return out, nil
}

// SetThreadRead records the actor's read position in a thread; it never moves back.
func (s *Store) SetThreadRead(_ context.Context, actorID, rootID ids.ID, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := memberKey{rootID, actorID}
	if prev, ok := s.reads[k]; !ok || at.After(prev) {
		s.reads[k] = at
	}
	return nil
}

// ThreadsForActor lists the actor's threads, newest reply first.
func (s *Store) ThreadsForActor(_ context.Context, workspaceID, actorID ids.ID, after *conversation.ThreadCursor, limit int, unreadOnly bool) ([]conversation.ThreadSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	replies := map[ids.ID][]conversation.Message{}
	for _, m := range s.messages {
		if m.ThreadRootID != ids.Nil {
			replies[m.ThreadRootID] = append(replies[m.ThreadRootID], m)
		}
	}
	var out []conversation.ThreadSummary
	for _, root := range s.messages {
		if root.WorkspaceID != workspaceID || root.ThreadRootID != ids.Nil || root.DeletedAt != nil ||
			root.ReplyCount == 0 || root.LastReplyAt == nil {
			continue
		}
		if m, ok := s.members[memberKey{root.ChannelID, actorID}]; !ok || m.LeftAt != nil {
			continue
		}
		if after != nil && !cursorBefore(*root.LastReplyAt, root.ID, *after) {
			continue
		}
		mentioned := slices.Contains(root.Mentions, actorID)
		takesPart := root.AuthorID == actorID || mentioned
		var ownLast time.Time
		for _, r := range replies[root.ID] {
			if r.AuthorID == actorID {
				takesPart = true
				if r.CreatedAt.After(ownLast) {
					ownLast = r.CreatedAt
				}
			}
			if slices.Contains(r.Mentions, actorID) {
				takesPart = true
				if r.DeletedAt == nil {
					mentioned = true
				}
			}
		}
		if !takesPart {
			continue
		}
		t := conversation.ThreadSummary{Root: root, Mentioned: mentioned}
		seen := ownLast
		if read, ok := s.reads[memberKey{root.ID, actorID}]; ok {
			r := read
			t.LastReadAt = &r
			if read.After(seen) {
				seen = read
			}
		}
		for _, r := range replies[root.ID] {
			if r.DeletedAt == nil && r.AuthorID != actorID && r.CreatedAt.After(seen) {
				t.UnreadReplies++
			}
		}
		if unreadOnly && t.UnreadReplies == 0 {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Root, out[j].Root
		return cursorBefore(*b.LastReplyAt, b.ID, conversation.ThreadCursor{LastReplyAt: *a.LastReplyAt, RootID: a.ID})
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// cursorBefore reports whether (at, id) sorts after the cursor in the
// newest-first order, i.e. (at, id) < (c.LastReplyAt, c.RootID).
func cursorBefore(at time.Time, id ids.ID, c conversation.ThreadCursor) bool {
	if !at.Equal(c.LastReplyAt) {
		return at.Before(c.LastReplyAt)
	}
	return bytes.Compare(id[:], c.RootID[:]) < 0
}

// InsertPin implements conversation.Store.
func (s *Store) InsertPin(_ context.Context, p conversation.Pin) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.pins {
		if o.MessageID == p.MessageID && o.UnpinnedAt == nil {
			return db.ErrConflict
		}
	}
	s.pins = append(s.pins, p)
	return nil
}

// Unpin implements conversation.Store.
func (s *Store) Unpin(_ context.Context, messageID, by ids.ID, at time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, o := range s.pins {
		if o.MessageID == messageID && o.UnpinnedAt == nil {
			s.pins[i].UnpinnedBy, s.pins[i].UnpinnedAt = &by, &at
			return true, nil
		}
	}
	return false, nil
}

// ActivePins implements conversation.Store.
func (s *Store) ActivePins(_ context.Context, channelID ids.ID) ([]conversation.Pin, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []conversation.Pin
	for _, p := range s.pins {
		if p.ChannelID == channelID && p.UnpinnedAt == nil {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].PinnedAt.Equal(out[j].PinnedAt) {
			return out[i].PinnedAt.After(out[j].PinnedAt)
		}
		return bytes.Compare(out[i].ID[:], out[j].ID[:]) > 0
	})
	return out, nil
}

// CountActivePins implements conversation.Store.
func (s *Store) CountActivePins(ctx context.Context, channelID ids.ID) (int, error) {
	pins, err := s.ActivePins(ctx, channelID)
	return len(pins), err
}

// CountPinsBy implements conversation.Store.
func (s *Store) CountPinsBy(_ context.Context, channelID, actorID ids.ID, since time.Time) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, p := range s.pins {
		if p.ChannelID == channelID && p.PinnedBy == actorID && p.PinnedAt.After(since) {
			n++
		}
	}
	return n, nil
}

// PinnedAmong implements conversation.Store.
func (s *Store) PinnedAmong(_ context.Context, messageIDs []ids.ID) (map[ids.ID]bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	want := map[ids.ID]bool{}
	for _, id := range messageIDs {
		want[id] = true
	}
	out := map[ids.ID]bool{}
	for _, p := range s.pins {
		if p.UnpinnedAt == nil && want[p.MessageID] {
			out[p.MessageID] = true
		}
	}
	return out, nil
}

// InsertConversationArchive implements conversation.Store.
func (s *Store) InsertConversationArchive(_ context.Context, a conversation.ConversationArchive) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.archives = append(s.archives, a)
	return nil
}

// ConversationArchive implements conversation.Store.
func (s *Store) ConversationArchive(_ context.Context, channelID, actorID ids.ID) (conversation.ConversationArchive, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := len(s.archives) - 1; i >= 0; i-- {
		if a := s.archives[i]; a.ChannelID == channelID && a.ActorID == actorID {
			return a, nil
		}
	}
	return conversation.ConversationArchive{}, db.ErrNotFound
}

// latestArchives returns the latest row per (channel, actor) among the rows
// keep selects, the archived ones only. The caller holds the lock.
func (s *Store) latestArchives(keep func(conversation.ConversationArchive) bool) []conversation.ConversationArchive {
	latest := map[memberKey]conversation.ConversationArchive{}
	for _, a := range s.archives {
		if keep(a) {
			latest[memberKey{a.ChannelID, a.ActorID}] = a
		}
	}
	var out []conversation.ConversationArchive
	for _, a := range latest {
		if a.Archived {
			out = append(out, a)
		}
	}
	return out
}

// ArchivedConversations implements conversation.Store.
func (s *Store) ArchivedConversations(_ context.Context, actorID ids.ID) ([]conversation.ConversationArchive, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := s.latestArchives(func(a conversation.ConversationArchive) bool { return a.ActorID == actorID })
	sort.Slice(out, func(i, j int) bool { return bytes.Compare(out[i].ChannelID[:], out[j].ChannelID[:]) < 0 })
	return out, nil
}

// ArchivedMembers implements conversation.Store.
func (s *Store) ArchivedMembers(_ context.Context, channelID ids.ID) ([]conversation.ConversationArchive, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := s.latestArchives(func(a conversation.ConversationArchive) bool { return a.ChannelID == channelID })
	sort.Slice(out, func(i, j int) bool { return bytes.Compare(out[i].ActorID[:], out[j].ActorID[:]) < 0 })
	return out, nil
}
