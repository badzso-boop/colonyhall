// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/textutil"
)

// ConversationReader is the conversation view needed by sessions.
type ConversationReader interface {
	CanRead(ctx context.Context, by identity.Actor, channelID ids.ID) (bool, error)
	MessageByID(ctx context.Context, id ids.ID) (conversation.Message, error)
	Thread(ctx context.Context, by identity.Actor, messageID ids.ID) (conversation.Message, []conversation.Message, error)
}

// ActorDirectory provides actor lookups for session ownership and visibility.
type ActorDirectory interface {
	ActorByID(ctx context.Context, id ids.ID) (identity.Actor, error)
}

// VerbProvider returns extra session verbs configured in agentrules.
type VerbProvider interface {
	SessionVerbs(ctx context.Context, workspaceID ids.ID) ([]string, error)
}

// DecisionPromoter promotes a session log entry into the workspace decision log (D-NN).
type DecisionPromoter interface {
	Promote(ctx context.Context, by identity.Actor, text, rationale string, threadMsgID ids.ID) (ids.ID, error)
}

// RunLookup resolves run timestamps and thread runs for "since your last run".
type RunLookup interface {
	RunCreatedAt(ctx context.Context, workspaceID, agentID, threadRootID ids.ID, runRef string) (time.Time, error)
}

// LinkChecker optionally validates object references (e.g. Q-NN) in state links.
type LinkChecker interface {
	Exists(ctx context.Context, by identity.Actor, kind, ref string) (bool, error)
}

// Service implements agent session management use cases.
type Service struct {
	Store       Store
	Conv        ConversationReader
	Actors      ActorDirectory
	Verbs       VerbProvider
	Decisions   DecisionPromoter
	Runs        RunLookup
	Links       LinkChecker
	ProjectSlug func(ctx context.Context, workspaceID ids.ID) ([]string, error)
	// ThreadName is the name an agent's new session in a thread inherits
	// (19.3: a Focus work item's, for its coder), with a reference that
	// tells two sessions of one name apart; "" when none.
	ThreadName func(ctx context.Context, workspaceID, threadRootID, agentID ids.ID) (name, ref string)
	Events     eventlog.Store
	Bus        bus.Bus
	Tx         db.TxRunner
	Clock      clock.Clock
	IDs        ids.Generator
}

// NewService constructs a sessions Service with default Clock and IDs if omitted.
func NewService(store Store, conv ConversationReader, actors ActorDirectory, tx db.TxRunner, events eventlog.Store, b bus.Bus, clk clock.Clock, gen ids.Generator) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	if gen == nil {
		gen = ids.V7{}
	}
	return &Service{
		Store:  store,
		Conv:   conv,
		Actors: actors,
		Tx:     tx,
		Events: events,
		Bus:    b,
		Clock:  clk,
		IDs:    gen,
	}
}

func (s *Service) resolveThreadRoot(ctx context.Context, actor identity.Actor, threadMsgID ids.ID) (ids.ID, ids.ID, string, error) {
	msg, err := s.Conv.MessageByID(ctx, threadMsgID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ids.Nil, ids.Nil, "", ErrThreadNotFound
		}
		return ids.Nil, ids.Nil, "", err
	}
	canRead, err := s.Conv.CanRead(ctx, actor, msg.ChannelID)
	if err != nil {
		return ids.Nil, ids.Nil, "", err
	}
	if !canRead {
		return ids.Nil, ids.Nil, "", ErrForbidden
	}
	rootID := msg.ID
	if msg.ThreadRootID != ids.Nil {
		rootID = msg.ThreadRootID
	}
	return rootID, msg.ChannelID, msg.Body, nil
}

func (s *Service) canViewSession(ctx context.Context, caller identity.Actor, sess Session) (bool, error) {
	if sess.WorkspaceID != caller.WorkspaceID {
		return false, nil
	}
	msg, err := s.Conv.MessageByID(ctx, sess.ThreadRootID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	canRead, err := s.Conv.CanRead(ctx, caller, msg.ChannelID)
	if err != nil || !canRead {
		return false, err
	}
	if caller.Kind == identity.KindHuman && s.Actors != nil {
		owner, err := s.Actors.ActorByID(ctx, sess.OwnerAgentID)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return false, nil
			}
			return false, err
		}
		if !caller.SeesAgent(owner) {
			return false, nil
		}
	}
	return true, nil
}

func (s *Service) actorHandle(ctx context.Context, id ids.ID) string {
	if s.Actors == nil {
		return id.String()
	}
	a, err := s.Actors.ActorByID(ctx, id)
	if err != nil || a.Handle == "" {
		return id.String()
	}
	return a.Handle
}

func (s *Service) extraVerbs(ctx context.Context, workspaceID ids.ID) []string {
	if s.Verbs == nil {
		return nil
	}
	v, _ := s.Verbs.SessionVerbs(ctx, workspaceID)
	return v
}

func (s *Service) projectSlugs(ctx context.Context, workspaceID ids.ID) []string {
	if s.ProjectSlug == nil {
		return nil
	}
	v, _ := s.ProjectSlug(ctx, workspaceID)
	return v
}

func (s *Service) emitEvent(ctx context.Context, workspaceID, actorID, channelID, sessID ids.ID, evType string, payload any, now time.Time) (int64, error) {
	if s.Events == nil {
		return 0, nil
	}
	ev, err := eventlog.NewEvent(s.IDs.New(), workspaceID, evType, actorID, channelID, "agent_session", sessID, payload, now)
	if err != nil {
		return 0, err
	}
	if err := s.Events.Append(ctx, &ev); err != nil {
		return 0, err
	}
	return ev.Seq, nil
}

func (s *Service) notifyBus(seq int64) {
	if seq != 0 && s.Bus != nil {
		s.Bus.Notify(seq)
	}
}

func (s *Service) inTx(ctx context.Context, fn func(context.Context) error) error {
	if s.Tx == nil {
		return fn(ctx)
	}
	return s.Tx.InTx(ctx, fn)
}

func (s *Service) uniqueUntitled(ctx context.Context, workspaceID ids.ID, now time.Time, seedID ids.ID) string {
	short := strings.ReplaceAll(seedID.String(), "-", "")
	if len(short) > 6 {
		short = short[:6]
	}
	return UntitledName(now, short, func(cand string) bool {
		_, err := s.Store.GetOpenByName(ctx, workspaceID, cand)
		return err == nil
	})
}

// inheritedName is the name a new session in the thread inherits (ThreadName),
// when it is valid; taken by an open session, a distinguishing one (19.3).
func (s *Service) inheritedName(ctx context.Context, workspaceID, rootID, agentID ids.ID) string {
	if s.ThreadName == nil {
		return ""
	}
	name, ref := s.ThreadName(ctx, workspaceID, rootID, agentID)
	if name == "" || s.CheckName(ctx, workspaceID, name) != nil {
		return ""
	}
	taken := func(cand string) bool {
		_, err := s.Store.GetOpenByName(ctx, workspaceID, cand)
		return err == nil
	}
	if !taken(name) {
		return name
	}
	for _, cand := range SuggestUniqueNames(name, ref, taken) {
		if s.CheckName(ctx, workspaceID, cand) == nil {
			return cand
		}
	}
	return ""
}

// threadFallbackName is the name a new session takes when the thread gives
// none (19.3), so a later run in a named conversation is not "untitled": the
// agent's own latest named session in the thread (the architect's next turn
// in the plan thread keeps the plan's session name), else the thread's first
// named session told apart by the agent's handle (a tester in the plan
// thread, a reviewer in a coder's item thread). "" when the thread has no
// named session or no candidate is valid and free.
func (s *Service) threadFallbackName(ctx context.Context, workspaceID, rootID ids.ID, agent identity.Actor) string {
	list, err := s.Store.ListByThread(ctx, workspaceID, rootID) // latest first
	if err != nil {
		return ""
	}
	taken := func(cand string) bool {
		_, err := s.Store.GetOpenByName(ctx, workspaceID, cand)
		return err == nil
	}
	valid := func(cand string) bool { return !taken(cand) && s.CheckName(ctx, workspaceID, cand) == nil }
	var other *Session // the thread's first named session: its own name, not one already told apart
	for i, x := range list {
		if x.Unnamed || x.Name == "" {
			continue
		}
		if x.OwnerAgentID == agent.ID {
			if valid(x.Name) {
				return x.Name
			}
			continue
		}
		if other == nil || x.CreatedAt.Before(other.CreatedAt) {
			other = &list[i]
		}
	}
	if other == nil {
		return ""
	}
	for _, cand := range SuggestUniqueNames(other.Name, handleWord(agent.Handle), taken) {
		if s.CheckName(ctx, workspaceID, cand) == nil {
			return cand
		}
	}
	return ""
}

// handleWord is a handle as one name word: lower case letters and digits.
func handleWord(handle string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(handle) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CheckName validates a session name with the workspace's verbs and project
// names (19.3).
func (s *Service) CheckName(ctx context.Context, workspaceID ids.ID, name string) error {
	return ValidateName(name, s.extraVerbs(ctx, workspaceID), s.projectSlugs(ctx, workspaceID))
}

// SuggestName makes a valid session name from free text (a work item's
// title), or "" when none of the suggestions is valid.
func (s *Service) SuggestName(ctx context.Context, workspaceID ids.ID, raw string) string {
	for _, cand := range SuggestValidNames(raw, s.extraVerbs(ctx, workspaceID)) {
		if s.CheckName(ctx, workspaceID, cand) == nil {
			return cand
		}
	}
	return ""
}

// EnsureForThread returns the caller's open session for the thread, or creates an
// active session when none exists yet: with the name the thread gives
// (ThreadName), else one from the thread's named sessions
// (threadFallbackName), else unnamed (untitled-YYYY-MM-DD).
func (s *Service) EnsureForThread(ctx context.Context, actor identity.Actor, threadMsgID ids.ID, goal string) (Session, bool, error) {
	if actor.Halted {
		return Session{}, false, identity.ErrHalted
	}
	rootID, chID, rootBody, err := s.resolveThreadRoot(ctx, actor, threadMsgID)
	if err != nil {
		return Session{}, false, err
	}
	existing, err := s.Store.GetOpenByThreadAndAgent(ctx, actor.WorkspaceID, rootID, actor.ID)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return Session{}, false, err
	}

	now := s.Clock.Now()
	sessID := s.IDs.New()
	if strings.TrimSpace(goal) == "" {
		goal = textutil.OneLine(textutil.Clip(rootBody, MaxGoalLen))
	} else {
		goal = textutil.OneLine(textutil.Clip(goal, MaxGoalLen))
	}
	if goal == "" {
		goal = "Thread session"
	}
	name, unnamed := s.inheritedName(ctx, actor.WorkspaceID, rootID, actor.ID), false
	if name == "" {
		name = s.threadFallbackName(ctx, actor.WorkspaceID, rootID, actor)
	}
	if name == "" {
		name, unnamed = s.uniqueUntitled(ctx, actor.WorkspaceID, now, sessID), true
	}
	sess := Session{
		ID:             sessID,
		WorkspaceID:    actor.WorkspaceID,
		ThreadRootID:   rootID,
		OwnerAgentID:   actor.ID,
		Name:           name,
		Unnamed:        unnamed,
		Status:         StatusActive,
		Goal:           goal,
		CurrentVersion: 1,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	v1 := StateVersion{
		ID:              s.IDs.New(),
		WorkspaceID:     actor.WorkspaceID,
		SessionID:       sessID,
		Version:         1,
		Goal:            "",
		Status:          StatusActive,
		Progress:        []string{},
		Next:            []string{"Investigate thread request"},
		Links:           []Link{},
		UpdatedByID:     actor.ID,
		UpdatedByHandle: actor.Handle,
		CreatedAt:       now,
	}
	var seq int64
	err = s.inTx(ctx, func(txCtx context.Context) error {
		if err := s.Store.CreateSession(txCtx, sess); err != nil {
			return err
		}
		if err := s.Store.InsertStateVersion(txCtx, v1); err != nil {
			return err
		}
		var err error
		seq, err = s.emitEvent(txCtx, actor.WorkspaceID, actor.ID, chID, sess.ID, EventNamed, NamedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			OwnerAgentID: sess.OwnerAgentID.String(),
			NewName:      sess.Name,
			Unnamed:      sess.Unnamed,
		}, now)
		return err
	})
	if err != nil {
		return Session{}, false, err
	}
	s.notifyBus(seq)
	return sess, true, nil
}

// SetName sets or renames the calling agent's open session on the given thread (§19.3).
func (s *Service) SetName(ctx context.Context, actor identity.Actor, threadMsgID ids.ID, name string) (Session, error) {
	if actor.Halted {
		return Session{}, identity.ErrHalted
	}
	if err := ValidateName(name, s.extraVerbs(ctx, actor.WorkspaceID), s.projectSlugs(ctx, actor.WorkspaceID)); err != nil {
		return Session{}, err
	}
	rootID, chID, rootBody, err := s.resolveThreadRoot(ctx, actor, threadMsgID)
	if err != nil {
		return Session{}, err
	}

	now := s.Clock.Now()
	sess, err := s.Store.GetOpenByThreadAndAgent(ctx, actor.WorkspaceID, rootID, actor.ID)
	isNew := false
	if err != nil {
		if !errors.Is(err, db.ErrNotFound) {
			return Session{}, err
		}
		isNew = true
		goal := textutil.OneLine(textutil.Clip(rootBody, MaxGoalLen))
		if goal == "" {
			goal = "Thread session"
		}
		sess = Session{
			ID:             s.IDs.New(),
			WorkspaceID:    actor.WorkspaceID,
			ThreadRootID:   rootID,
			OwnerAgentID:   actor.ID,
			Name:           name,
			Unnamed:        false,
			Status:         StatusActive,
			Goal:           goal,
			CurrentVersion: 1,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
	}

	// Check open-session uniqueness in workspace.
	if other, err := s.Store.GetOpenByName(ctx, actor.WorkspaceID, name); err == nil && other.ID != sess.ID {
		suggestions := SuggestUniqueNames(name, "", func(cand string) bool {
			_, err := s.Store.GetOpenByName(ctx, actor.WorkspaceID, cand)
			return err == nil
		})
		return Session{}, &ValidationError{
			Code:        "name_taken",
			Err:         ErrNameTaken,
			Message:     fmt.Sprintf("session name %q is already in use by an open session", name),
			Suggestions: suggestions,
		}
	} else if err != nil && !errors.Is(err, db.ErrNotFound) {
		return Session{}, err
	}

	oldName := sess.Name
	sess.Name = name
	sess.Unnamed = false
	sess.UpdatedAt = now

	var seq int64
	err = s.inTx(ctx, func(txCtx context.Context) error {
		if isNew {
			if err := s.Store.CreateSession(txCtx, sess); err != nil {
				return err
			}
			v1 := StateVersion{
				ID:              s.IDs.New(),
				WorkspaceID:     actor.WorkspaceID,
				SessionID:       sess.ID,
				Version:         1,
				Goal:            "",
				Status:          sess.Status,
				Progress:        []string{},
				Next:            []string{"Analyze request and update session state"},
				Links:           []Link{},
				UpdatedByID:     actor.ID,
				UpdatedByHandle: actor.Handle,
				CreatedAt:       now,
			}
			if err := s.Store.InsertStateVersion(txCtx, v1); err != nil {
				return err
			}
		} else {
			if oldName != name {
				if err := s.Store.InsertNameHistory(txCtx, NameHistory{
					ID:          s.IDs.New(),
					WorkspaceID: actor.WorkspaceID,
					SessionID:   sess.ID,
					OldName:     oldName,
					NewName:     name,
					ChangedByID: actor.ID,
					CreatedAt:   now,
				}); err != nil {
					return err
				}
			}
			if err := s.Store.UpdateSessionSummary(txCtx, sess); err != nil {
				return err
			}
		}
		var err error
		seq, err = s.emitEvent(txCtx, actor.WorkspaceID, actor.ID, chID, sess.ID, EventNamed, NamedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			OwnerAgentID: sess.OwnerAgentID.String(),
			OldName:      oldName,
			NewName:      sess.Name,
			Unnamed:      false,
		}, now)
		return err
	})
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			suggestions := SuggestUniqueNames(name, "", func(cand string) bool {
				_, err := s.Store.GetOpenByName(ctx, actor.WorkspaceID, cand)
				return err == nil
			})
			return Session{}, &ValidationError{
				Code:        "name_taken",
				Err:         ErrNameTaken,
				Message:     fmt.Sprintf("session name %q is already in use by an open session", name),
				Suggestions: suggestions,
			}
		}
		return Session{}, err
	}
	s.notifyBus(seq)
	return sess, nil
}

// Rename allows a human to rename any visible session (§19.3 #4).
func (s *Service) Rename(ctx context.Context, actor identity.Actor, sessionID ids.ID, name string) (Session, error) {
	if actor.Halted {
		return Session{}, identity.ErrHalted
	}
	if actor.Kind != identity.KindHuman {
		return Session{}, ErrForbidden
	}
	if err := ValidateName(name, s.extraVerbs(ctx, actor.WorkspaceID), s.projectSlugs(ctx, actor.WorkspaceID)); err != nil {
		return Session{}, err
	}
	sess, err := s.Store.GetSessionByID(ctx, actor.WorkspaceID, sessionID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Session{}, ErrNotFound
		}
		return Session{}, err
	}
	ok, err := s.canViewSession(ctx, actor, sess)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, ErrNotFound
	}
	if !actor.IsAdmin() {
		owner, err := s.Actors.ActorByID(ctx, sess.OwnerAgentID)
		if err != nil || owner.OwnerID != actor.ID {
			return Session{}, ErrForbidden
		}
	}

	if other, err := s.Store.GetOpenByName(ctx, actor.WorkspaceID, name); err == nil && other.ID != sess.ID && !sess.IsClosed() {
		suggestions := SuggestUniqueNames(name, "", func(cand string) bool {
			_, err := s.Store.GetOpenByName(ctx, actor.WorkspaceID, cand)
			return err == nil
		})
		return Session{}, &ValidationError{
			Code:        "name_taken",
			Err:         ErrNameTaken,
			Message:     fmt.Sprintf("session name %q is already in use by an open session", name),
			Suggestions: suggestions,
		}
	} else if err != nil && !errors.Is(err, db.ErrNotFound) {
		return Session{}, err
	}

	msg, _ := s.Conv.MessageByID(ctx, sess.ThreadRootID)
	oldName := sess.Name
	now := s.Clock.Now()
	sess.Name = name
	sess.Unnamed = false
	sess.UpdatedAt = now

	var seq int64
	err = s.inTx(ctx, func(txCtx context.Context) error {
		if oldName != name {
			if err := s.Store.InsertNameHistory(txCtx, NameHistory{
				ID:          s.IDs.New(),
				WorkspaceID: actor.WorkspaceID,
				SessionID:   sess.ID,
				OldName:     oldName,
				NewName:     name,
				ChangedByID: actor.ID,
				CreatedAt:   now,
			}); err != nil {
				return err
			}
		}
		if err := s.Store.UpdateSessionSummary(txCtx, sess); err != nil {
			return err
		}
		var err error
		seq, err = s.emitEvent(txCtx, actor.WorkspaceID, actor.ID, msg.ChannelID, sess.ID, EventNamed, NamedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			OwnerAgentID: sess.OwnerAgentID.String(),
			OldName:      oldName,
			NewName:      sess.Name,
			Unnamed:      false,
		}, now)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	s.notifyBus(seq)
	return sess, nil
}

// GetDetail returns full session detail (state versions, decision log, name history).
func (s *Service) GetDetail(ctx context.Context, actor identity.Actor, sessionID ids.ID) (SessionDetail, error) {
	sess, err := s.Store.GetSessionByID(ctx, actor.WorkspaceID, sessionID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return SessionDetail{}, ErrNotFound
		}
		return SessionDetail{}, err
	}
	ok, err := s.canViewSession(ctx, actor, sess)
	if err != nil {
		return SessionDetail{}, err
	}
	if !ok {
		return SessionDetail{}, ErrNotFound
	}
	versions, err := s.Store.ListStateVersions(ctx, actor.WorkspaceID, sess.ID)
	if err != nil {
		return SessionDetail{}, err
	}
	var latest *StateVersion
	if len(versions) > 0 {
		v := versions[len(versions)-1]
		latest = &v
	}
	logEntries, err := s.Store.ListLogEntries(ctx, actor.WorkspaceID, sess.ID, nil, 0)
	if err != nil {
		return SessionDetail{}, err
	}
	history, err := s.Store.ListNameHistory(ctx, actor.WorkspaceID, sess.ID)
	if err != nil {
		return SessionDetail{}, err
	}
	return SessionDetail{
		Session:     sess,
		LatestState: latest,
		Versions:    versions,
		Log:         logEntries,
		NameHistory: history,
	}, nil
}

// GetStateForThread returns the calling actor's session state for a thread (or by explicit session ID).
func (s *Service) GetState(ctx context.Context, actor identity.Actor, sessionID *ids.ID, threadMsgID *ids.ID) (Session, *StateVersion, error) {
	if sessionID != nil && *sessionID != ids.Nil {
		d, err := s.GetDetail(ctx, actor, *sessionID)
		if err != nil {
			return Session{}, nil, err
		}
		return d.Session, d.LatestState, nil
	}
	if threadMsgID == nil || *threadMsgID == ids.Nil {
		return Session{}, nil, ErrThreadNotFound
	}
	rootID, _, _, err := s.resolveThreadRoot(ctx, actor, *threadMsgID)
	if err != nil {
		return Session{}, nil, err
	}
	sess, err := s.Store.GetLatestByThreadAndAgent(ctx, actor.WorkspaceID, rootID, actor.ID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Session{}, nil, ErrNotFound
		}
		return Session{}, nil, err
	}
	st, err := s.Store.GetLatestState(ctx, actor.WorkspaceID, sess.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return Session{}, nil, err
	}
	if errors.Is(err, db.ErrNotFound) {
		return sess, nil, nil
	}
	return sess, &st, nil
}

// SetState updates the calling actor's session state for a thread by appending a new version (§19.4, §19.5).
func (s *Service) SetState(ctx context.Context, actor identity.Actor, threadMsgID ids.ID, in StateInput) (Session, StateVersion, error) {
	if actor.Halted {
		return Session{}, StateVersion{}, identity.ErrHalted
	}
	rootID, chID, rootBody, err := s.resolveThreadRoot(ctx, actor, threadMsgID)
	if err != nil {
		return Session{}, StateVersion{}, err
	}

	now := s.Clock.Now()
	sess, err := s.Store.GetOpenByThreadAndAgent(ctx, actor.WorkspaceID, rootID, actor.ID)
	isNew := false
	var prev StateVersion
	if err != nil {
		if !errors.Is(err, db.ErrNotFound) {
			return Session{}, StateVersion{}, err
		}
		isNew = true
		sessID := s.IDs.New()
		sess = Session{
			ID:           sessID,
			WorkspaceID:  actor.WorkspaceID,
			ThreadRootID: rootID,
			OwnerAgentID: actor.ID,
			Name:         s.uniqueUntitled(ctx, actor.WorkspaceID, now, sessID),
			Unnamed:      true,
			Status:       StatusActive,
			Goal:         textutil.OneLine(textutil.Clip(rootBody, MaxGoalLen)),
			CreatedAt:    now,
			UpdatedAt:    now,
		}
	} else {
		prev, err = s.Store.GetLatestState(ctx, actor.WorkspaceID, sess.ID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return Session{}, StateVersion{}, err
		}
	}

	if in.ExpectedVersion != nil && *in.ExpectedVersion != sess.CurrentVersion {
		return Session{}, StateVersion{}, &ValidationError{
			Code:    "version_conflict",
			Err:     ErrVersionConflict,
			Message: fmt.Sprintf("expected state version %d, current version is %d", *in.ExpectedVersion, sess.CurrentVersion),
		}
	}

	// Merge fields onto previous state.
	next := StateVersion{
		ID:              s.IDs.New(),
		WorkspaceID:     actor.WorkspaceID,
		SessionID:       sess.ID,
		Version:         sess.CurrentVersion + 1,
		Goal:            prev.Goal,
		Status:          sess.Status,
		Progress:        append([]string(nil), prev.Progress...),
		Blocker:         prev.Blocker,
		Next:            append([]string(nil), prev.Next...),
		Links:           append([]Link(nil), prev.Links...),
		Notes:           prev.Notes,
		RunID:           strings.TrimSpace(in.RunID),
		UpdatedByID:     actor.ID,
		UpdatedByHandle: actor.Handle,
		CreatedAt:       now,
	}
	if next.Goal == "" {
		next.Goal = sess.Goal
	}
	if next.Progress == nil {
		next.Progress = []string{}
	}
	if next.Next == nil {
		next.Next = []string{}
	}
	if next.Links == nil {
		next.Links = []Link{}
	}

	if in.Goal != nil {
		newGoal := strings.TrimSpace(*in.Goal)
		if containsSecret(newGoal) {
			return Session{}, StateVersion{}, &ValidationError{
				Code:    "secret_detected",
				Err:     ErrSecretDetected,
				Message: "secrets are forbidden in session state",
			}
		}
		if prev.Goal != "" && newGoal != prev.Goal {
			// Changing a non-empty goal requires a goal_changed log entry after the last state version (§19.4).
			hasGoalLog, err := s.hasGoalChangedLogSince(ctx, actor.WorkspaceID, sess.ID, prev.CreatedAt)
			if err != nil {
				return Session{}, StateVersion{}, err
			}
			if !hasGoalLog {
				return Session{}, StateVersion{}, &ValidationError{
					Code:    "goal_change_requires_log",
					Err:     ErrGoalChangeNeedsLog,
					Message: "goal is fixed once set; record a goal_changed entry with session_log_add before updating goal",
				}
			}
		}
		next.Goal = newGoal
	}

	if in.Status != nil {
		targetStatus := strings.TrimSpace(*in.Status)
		if sess.WorkItemID != nil && targetStatus != sess.Status {
			return Session{}, StateVersion{}, &ValidationError{
				Code:    "status_owned_by_work",
				Err:     ErrStatusOwnedByWork,
				Message: "status is derived from the linked work item and cannot be set directly",
			}
		}
		if !CanTransition(sess.Status, targetStatus, false) {
			return Session{}, StateVersion{}, &ValidationError{
				Code:    "invalid_transition",
				Err:     ErrInvalidTransition,
				Message: fmt.Sprintf("cannot transition from %s to %s", sess.Status, targetStatus),
			}
		}
		if sess.Status == StatusPaused && targetStatus != StatusAbandoned && sess.PreviousStatus != "" && targetStatus != sess.PreviousStatus {
			return Session{}, StateVersion{}, &ValidationError{
				Code:    "invalid_transition",
				Err:     ErrInvalidTransition,
				Message: fmt.Sprintf("resuming from paused must return to previous status %s", sess.PreviousStatus),
			}
		}
		next.Status = targetStatus
	}

	if in.Progress != nil {
		next.Progress = append([]string(nil), (*in.Progress)...)
	}
	if in.ClearBlocker {
		next.Blocker = nil
	} else if in.Blocker != nil {
		b := *in.Blocker
		next.Blocker = &b
	} else if next.Status != StatusBlocked && next.Status != StatusWaiting && next.Status != StatusPaused {
		next.Blocker = nil
	}
	if in.Next != nil {
		next.Next = append([]string(nil), (*in.Next)...)
	}
	if in.Links != nil {
		next.Links = append([]Link(nil), (*in.Links)...)
	}
	if in.Notes != nil {
		next.Notes = *in.Notes
	}

	if err := ValidateStateUpdate(next); err != nil {
		return Session{}, StateVersion{}, err
	}
	if s.Links != nil && in.Links != nil {
		for _, l := range next.Links {
			ok, err := s.Links.Exists(ctx, actor, l.Kind, l.Ref)
			if err != nil {
				return Session{}, StateVersion{}, err
			}
			if !ok {
				return Session{}, StateVersion{}, &ValidationError{
					Code:    "invalid_field",
					Err:     ErrInvalidField,
					Message: fmt.Sprintf("linked %s %q does not exist or is not readable", l.Kind, l.Ref),
				}
			}
		}
	}

	oldStatus := sess.Status
	if next.Status == StatusPaused && oldStatus != StatusPaused {
		sess.PreviousStatus = oldStatus
	} else if oldStatus == StatusPaused && next.Status != StatusPaused {
		sess.PreviousStatus = ""
	}
	sess.Status = next.Status
	sess.Goal = next.Goal
	sess.CurrentVersion = next.Version
	sess.Stale = false
	sess.HandoverPending = false
	sess.UpdatedAt = now
	if next.Blocker != nil {
		sess.BlockerWaitingFor = next.Blocker.WaitingFor
		sess.BlockerRef = next.Blocker.Ref
	} else {
		sess.BlockerWaitingFor = ""
		sess.BlockerRef = ""
	}

	var seq int64
	err = s.inTx(ctx, func(txCtx context.Context) error {
		if isNew {
			if err := s.Store.CreateSession(txCtx, sess); err != nil {
				return err
			}
		} else {
			if err := s.Store.UpdateSessionSummary(txCtx, sess); err != nil {
				return err
			}
		}
		if err := s.Store.InsertStateVersion(txCtx, next); err != nil {
			return err
		}
		var err error
		seq, err = s.emitEvent(txCtx, actor.WorkspaceID, actor.ID, chID, sess.ID, EventStateChanged, StateChangedEvent{
			SessionID:    sess.ID.String(),
			ThreadRootID: sess.ThreadRootID.String(),
			OwnerAgentID: sess.OwnerAgentID.String(),
			Name:         sess.Name,
			OldStatus:    oldStatus,
			NewStatus:    sess.Status,
			Version:      sess.CurrentVersion,
			WaitingFor:   sess.BlockerWaitingFor,
			BlockerRef:   sess.BlockerRef,
			UpdatedBy:    actor.Handle,
		}, now)
		return err
	})
	if err != nil {
		return Session{}, StateVersion{}, err
	}
	s.notifyBus(seq)
	return sess, next, nil
}

func (s *Service) hasGoalChangedLogSince(ctx context.Context, workspaceID, sessionID ids.ID, since time.Time) (bool, error) {
	entries, err := s.Store.ListLogEntries(ctx, workspaceID, sessionID, &since, 50)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Kind == LogGoalChanged && !e.CreatedAt.Before(since) {
			return true, nil
		}
	}
	// Also check latest entries without time filter in case clock did not advance in tests.
	all, err := s.Store.ListLogEntries(ctx, workspaceID, sessionID, nil, 10)
	if err != nil {
		return false, err
	}
	for _, e := range all {
		if e.Kind == LogGoalChanged && !e.CreatedAt.Before(since) {
			return true, nil
		}
	}
	return false, nil
}

// ValidateGoalRuneLen checks rune length.
func ValidateGoalRuneLen(g string) bool {
	return utf8.RuneCountInString(g) <= MaxGoalLen
}
