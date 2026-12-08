// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package memory implements an in-memory sessions.Store for tests and dev mode.
package memory

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

type promoRecord struct {
	state      string
	decisionID *ids.ID
}

// Store implements sessions.Store in memory.
type Store struct {
	mu       sync.Mutex
	sessions map[ids.ID]sessions.Session
	states   map[ids.ID][]sessions.StateVersion
	logs     map[ids.ID][]sessions.LogEntry
	promos   map[ids.ID]promoRecord
	names    map[ids.ID][]sessions.NameHistory
}

// New creates an empty in-memory sessions Store.
func New() *Store {
	return &Store{
		sessions: map[ids.ID]sessions.Session{},
		states:   map[ids.ID][]sessions.StateVersion{},
		logs:     map[ids.ID][]sessions.LogEntry{},
		promos:   map[ids.ID]promoRecord{},
		names:    map[ids.ID][]sessions.NameHistory{},
	}
}

func cloneSession(s sessions.Session) sessions.Session {
	if s.PlanID != nil {
		v := *s.PlanID
		s.PlanID = &v
	}
	if s.WorkItemID != nil {
		v := *s.WorkItemID
		s.WorkItemID = &v
	}
	if s.ProjectID != nil {
		v := *s.ProjectID
		s.ProjectID = &v
	}
	if s.HandoverFromID != nil {
		v := *s.HandoverFromID
		s.HandoverFromID = &v
	}
	if s.HandoverToID != nil {
		v := *s.HandoverToID
		s.HandoverToID = &v
	}
	return s
}

func cloneState(v sessions.StateVersion) sessions.StateVersion {
	v.Progress = append([]string(nil), v.Progress...)
	v.Next = append([]string(nil), v.Next...)
	v.Links = append([]sessions.Link(nil), v.Links...)
	if v.Blocker != nil {
		b := *v.Blocker
		v.Blocker = &b
	}
	return v
}

func cloneLog(e sessions.LogEntry) sessions.LogEntry {
	e.Refs = append([]string(nil), e.Refs...)
	if e.ByActorID != nil {
		v := *e.ByActorID
		e.ByActorID = &v
	}
	if e.PromotedDecisionID != nil {
		v := *e.PromotedDecisionID
		e.PromotedDecisionID = &v
	}
	return e
}

func (s *Store) CreateSession(_ context.Context, sess sessions.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.sessions[sess.ID]; exists {
		return db.ErrConflict
	}
	for _, existing := range s.sessions {
		if existing.WorkspaceID != sess.WorkspaceID || existing.IsClosed() {
			continue
		}
		if !sess.IsClosed() && existing.Name == sess.Name {
			return db.ErrConflict
		}
		if !sess.IsClosed() && existing.ThreadRootID == sess.ThreadRootID && existing.OwnerAgentID == sess.OwnerAgentID {
			return db.ErrConflict
		}
	}
	s.sessions[sess.ID] = cloneSession(sess)
	return nil
}

func (s *Store) UpdateSessionSummary(_ context.Context, sess sessions.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.sessions[sess.ID]; !exists {
		return db.ErrNotFound
	}
	for _, existing := range s.sessions {
		if existing.ID == sess.ID || existing.WorkspaceID != sess.WorkspaceID || existing.IsClosed() {
			continue
		}
		if !sess.IsClosed() && existing.Name == sess.Name {
			return db.ErrConflict
		}
		if !sess.IsClosed() && existing.ThreadRootID == sess.ThreadRootID && existing.OwnerAgentID == sess.OwnerAgentID {
			return db.ErrConflict
		}
	}
	s.sessions[sess.ID] = cloneSession(sess)
	return nil
}

func (s *Store) GetSessionByID(_ context.Context, workspaceID, id ids.ID) (sessions.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok || sess.WorkspaceID != workspaceID {
		return sessions.Session{}, db.ErrNotFound
	}
	return cloneSession(sess), nil
}

func (s *Store) GetOpenByThreadAndAgent(_ context.Context, workspaceID, threadRootID, agentID ids.ID) (sessions.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.sessions {
		if sess.WorkspaceID == workspaceID && sess.ThreadRootID == threadRootID && sess.OwnerAgentID == agentID && !sess.IsClosed() {
			return cloneSession(sess), nil
		}
	}
	return sessions.Session{}, db.ErrNotFound
}

func (s *Store) GetLatestByThreadAndAgent(_ context.Context, workspaceID, threadRootID, agentID ids.ID) (sessions.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *sessions.Session
	for _, sess := range s.sessions {
		if sess.WorkspaceID == workspaceID && sess.ThreadRootID == threadRootID && sess.OwnerAgentID == agentID {
			if best == nil || sess.UpdatedAt.After(best.UpdatedAt) || (sess.UpdatedAt.Equal(best.UpdatedAt) && sess.CreatedAt.After(best.CreatedAt)) {
				c := cloneSession(sess)
				best = &c
			}
		}
	}
	if best == nil {
		return sessions.Session{}, db.ErrNotFound
	}
	return *best, nil
}

func (s *Store) GetOpenByName(_ context.Context, workspaceID ids.ID, name string) (sessions.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.sessions {
		if sess.WorkspaceID == workspaceID && sess.Name == name && !sess.IsClosed() {
			return cloneSession(sess), nil
		}
	}
	return sessions.Session{}, db.ErrNotFound
}

func (s *Store) ListSessions(_ context.Context, workspaceID ids.ID, filter sessions.ListFilter) ([]sessions.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sessions.Session
	for _, sess := range s.sessions {
		if sess.WorkspaceID != workspaceID {
			continue
		}
		if !filter.IncludeClose && filter.Status == "" && sess.IsClosed() {
			continue
		}
		if filter.Status != "" && sess.Status != filter.Status {
			continue
		}
		if filter.AgentID != nil && sess.OwnerAgentID != *filter.AgentID {
			continue
		}
		if filter.ProjectID != nil && (sess.ProjectID == nil || *sess.ProjectID != *filter.ProjectID) {
			continue
		}
		if filter.PlanID != nil && (sess.PlanID == nil || *sess.PlanID != *filter.PlanID) {
			continue
		}
		out = append(out, cloneSession(sess))
	}
	slices.SortFunc(out, func(a, b sessions.Session) int {
		aHuman := a.Status == sessions.StatusBlocked && strings.HasPrefix(a.BlockerWaitingFor, "@")
		bHuman := b.Status == sessions.StatusBlocked && strings.HasPrefix(b.BlockerWaitingFor, "@")
		if aHuman != bHuman {
			if aHuman {
				return -1
			}
			return 1
		}
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return 1
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	if filter.Limit > 0 && len(out) > filter.Limit {
		out = out[:filter.Limit]
	}
	return out, nil
}

func (s *Store) ListOpenByBlockerRef(_ context.Context, workspaceID ids.ID, ref string) ([]sessions.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sessions.Session
	for _, sess := range s.sessions {
		if sess.WorkspaceID == workspaceID && !sess.IsClosed() && sess.BlockerRef == ref {
			out = append(out, cloneSession(sess))
		}
	}
	return out, nil
}

func (s *Store) ListByThread(_ context.Context, workspaceID, threadRootID ids.ID) ([]sessions.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sessions.Session
	for _, sess := range s.sessions {
		if sess.WorkspaceID == workspaceID && sess.ThreadRootID == threadRootID {
			out = append(out, cloneSession(sess))
		}
	}
	slices.SortFunc(out, func(a, b sessions.Session) int {
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return 1
		}
		return 0
	})
	return out, nil
}

func (s *Store) InsertStateVersion(_ context.Context, v sessions.StateVersion) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.states[v.SessionID] {
		if existing.Version == v.Version {
			return db.ErrConflict
		}
	}
	s.states[v.SessionID] = append(s.states[v.SessionID], cloneState(v))
	return nil
}

func (s *Store) GetLatestState(_ context.Context, workspaceID, sessionID ids.ID) (sessions.StateVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.states[sessionID]
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].WorkspaceID == workspaceID {
			return cloneState(list[i]), nil
		}
	}
	return sessions.StateVersion{}, db.ErrNotFound
}

func (s *Store) ListStateVersions(_ context.Context, workspaceID, sessionID ids.ID) ([]sessions.StateVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sessions.StateVersion
	for _, st := range s.states[sessionID] {
		if st.WorkspaceID == workspaceID {
			out = append(out, cloneState(st))
		}
	}
	slices.SortFunc(out, func(a, b sessions.StateVersion) int {
		return a.Version - b.Version
	})
	return out, nil
}

func (s *Store) InsertLogEntry(_ context.Context, entry sessions.LogEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.logs[entry.SessionID] {
		if existing.Seq == entry.Seq {
			return db.ErrConflict
		}
	}
	s.logs[entry.SessionID] = append(s.logs[entry.SessionID], cloneLog(entry))
	return nil
}

func (s *Store) ListLogEntries(_ context.Context, workspaceID, sessionID ids.ID, since *time.Time, limit int) ([]sessions.LogEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sessions.LogEntry
	for _, e := range s.logs[sessionID] {
		if e.WorkspaceID != workspaceID {
			continue
		}
		if since != nil && e.CreatedAt.Before(*since) {
			continue
		}
		c := cloneLog(e)
		if p, ok := s.promos[e.ID]; ok {
			c.PromotionState = p.state
			if p.decisionID != nil {
				d := *p.decisionID
				c.PromotedDecisionID = &d
			}
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b sessions.LogEntry) int {
		return a.Seq - b.Seq
	})
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (s *Store) GetLogEntryByID(_ context.Context, workspaceID, entryID ids.ID) (sessions.LogEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entries := range s.logs {
		for _, e := range entries {
			if e.WorkspaceID == workspaceID && e.ID == entryID {
				c := cloneLog(e)
				if p, ok := s.promos[e.ID]; ok {
					c.PromotionState = p.state
					if p.decisionID != nil {
						d := *p.decisionID
						c.PromotedDecisionID = &d
					}
				}
				return c, nil
			}
		}
	}
	return sessions.LogEntry{}, db.ErrNotFound
}

func (s *Store) CountLogEntries(_ context.Context, workspaceID, sessionID ids.ID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, e := range s.logs[sessionID] {
		if e.WorkspaceID == workspaceID {
			n++
		}
	}
	return n, nil
}

func (s *Store) NextLogSeq(_ context.Context, workspaceID, sessionID ids.ID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maxSeq := 0
	for _, e := range s.logs[sessionID] {
		if e.WorkspaceID == workspaceID && e.Seq > maxSeq {
			maxSeq = e.Seq
		}
	}
	return maxSeq + 1, nil
}

func (s *Store) UpsertLogPromotion(_ context.Context, entryID, _ ids.ID, state string, decisionID *ids.ID, _ *ids.ID, _ *time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var dPtr *ids.ID
	if decisionID != nil {
		v := *decisionID
		dPtr = &v
	}
	s.promos[entryID] = promoRecord{state: state, decisionID: dPtr}
	return nil
}

func (s *Store) InsertNameHistory(_ context.Context, h sessions.NameHistory) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.names[h.SessionID] = append(s.names[h.SessionID], h)
	return nil
}

func (s *Store) ListNameHistory(_ context.Context, workspaceID, sessionID ids.ID) ([]sessions.NameHistory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sessions.NameHistory
	for _, h := range s.names[sessionID] {
		if h.WorkspaceID == workspaceID {
			out = append(out, h)
		}
	}
	slices.SortFunc(out, func(a, b sessions.NameHistory) int {
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return 1
		}
		return 0
	})
	return out, nil
}
