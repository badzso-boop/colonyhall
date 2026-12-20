// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package memory

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/eventlog"
	evmem "colonyhall/internal/eventlog/memory"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

type fakeConv struct {
	msgs    map[ids.ID]conversation.Message
	threads map[ids.ID][]conversation.Message
	canRead map[ids.ID]bool
}

func (f *fakeConv) CanRead(_ context.Context, _ identity.Actor, chID ids.ID) (bool, error) {
	if f.canRead == nil {
		return true, nil
	}
	v, ok := f.canRead[chID]
	if !ok {
		return true, nil
	}
	return v, nil
}

func (f *fakeConv) MessageByID(_ context.Context, id ids.ID) (conversation.Message, error) {
	m, ok := f.msgs[id]
	if !ok {
		return conversation.Message{}, db.ErrNotFound
	}
	return m, nil
}

func (f *fakeConv) Thread(_ context.Context, _ identity.Actor, msgID ids.ID) (conversation.Message, []conversation.Message, error) {
	m, ok := f.msgs[msgID]
	if !ok {
		return conversation.Message{}, nil, db.ErrNotFound
	}
	root := m.ID
	if m.ThreadRootID != ids.Nil {
		root = m.ThreadRootID
	}
	return f.msgs[root], f.threads[root], nil
}

type fakeActors struct {
	actors map[ids.ID]identity.Actor
}

func (f *fakeActors) ActorByID(_ context.Context, id ids.ID) (identity.Actor, error) {
	a, ok := f.actors[id]
	if !ok {
		return identity.Actor{}, db.ErrNotFound
	}
	return a, nil
}

type fakeVerbs struct{ verbs []string }

func (f *fakeVerbs) SessionVerbs(_ context.Context, _ ids.ID) ([]string, error) {
	return f.verbs, nil
}

type fakePromoter struct {
	called int
	last   string
	retID  ids.ID
}

func (f *fakePromoter) Promote(_ context.Context, _ identity.Actor, text, _ string, _ ids.ID) (ids.ID, error) {
	f.called++
	f.last = text
	return f.retID, nil
}

func newTestHarness(t *testing.T) (*sessions.Service, *Store, *fakeConv, *fakeActors, *clock.Manual, ids.ID, identity.Actor, identity.Actor, identity.Actor, ids.ID) {
	t.Helper()
	gen := ids.V7{}
	wsID := gen.New()
	human := identity.Actor{ID: gen.New(), WorkspaceID: wsID, Kind: identity.KindHuman, Handle: "norbi", Role: identity.RoleOwner, State: "active"}
	agent1 := identity.Actor{ID: gen.New(), WorkspaceID: wsID, Kind: identity.KindAgent, Handle: "lab-coder-1", Role: identity.RoleMember, State: "active", OwnerID: human.ID}
	agent2 := identity.Actor{ID: gen.New(), WorkspaceID: wsID, Kind: identity.KindAgent, Handle: "pc-coder-2", Role: identity.RoleMember, State: "active", OwnerID: human.ID}
	chID := gen.New()
	rootID := gen.New()
	clk := clock.NewManual(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC))

	fc := &fakeConv{
		msgs: map[ids.ID]conversation.Message{
			rootID: {ID: rootID, WorkspaceID: wsID, ChannelID: chID, AuthorID: human.ID, Body: "Fix OAuth callback on prod", CreatedAt: clk.Now()},
		},
		threads: map[ids.ID][]conversation.Message{},
	}
	fa := &fakeActors{
		actors: map[ids.ID]identity.Actor{
			human.ID:  human,
			agent1.ID: agent1,
			agent2.ID: agent2,
		},
	}
	st := New()
	ev := evmem.New()
	tx := &db.Memory{}
	b := bus.NewInProc()
	svc := sessions.NewService(st, fc, fa, tx, ev, b, clk, gen)
	return svc, st, fc, fa, clk, wsID, human, agent1, agent2, rootID
}

func TestValidateName(t *testing.T) {
	good := []string{
		"fix-oauth-callback-prod-bug",
		"add-h5p-drag-and-drop-player",
		"review-legymernok-pr-68-rag-chunking",
		"deploy-colonyhall-guard-homelab",
		"migrate-quiz-results-table",
	}
	for _, n := range good {
		if err := sessions.ValidateName(n, nil, []string{"legymernok"}); err != nil {
			t.Errorf("expected %q valid, got %v", n, err)
		}
	}

	bad := []string{
		"auth-fix-3",
		"h5p",
		"review",
		"deploy-stuff",
		"task-2",
		"fix-the-stuff",
		"add-misc-work",
		"fix-fix-bug",
		"fix-legymernok",
		"Fix-OAuth-Bug",
		"do-something-cool",
		strings.Repeat("a", 61) + "-b-c",
		"add-a-b-c-d-e-f-g-h",
	}
	for _, n := range bad {
		err := sessions.ValidateName(n, nil, []string{"legymernok"})
		if err == nil {
			t.Errorf("expected %q invalid", n)
			continue
		}
		var ve *sessions.ValidationError
		if !errors.As(err, &ve) || ve.Code != "invalid_name" || len(ve.Suggestions) != 3 {
			t.Errorf("%q: want invalid_name with 3 suggestions, got %+v", n, err)
		}
	}

	// Custom verb from agentrules works.
	if err := sessions.ValidateName("audit-oauth-callback-headers", []string{"audit"}, nil); err != nil {
		t.Errorf("expected custom verb audit to pass, got %v", err)
	}
}

func TestNamingUniquenessAndRenameHistory(t *testing.T) {
	ctx := context.Background()
	svc, _, fc, _, clk, wsID, human, agent1, agent2, root1 := newTestHarness(t)
	svc.Verbs = &fakeVerbs{verbs: []string{"audit"}}

	// Agent 1 names session on root1.
	s1, err := svc.SetName(ctx, agent1, root1, "fix-oauth-callback-prod")
	if err != nil {
		t.Fatal(err)
	}
	if s1.Name != "fix-oauth-callback-prod" || s1.Unnamed {
		t.Fatalf("unexpected session: %+v", s1)
	}

	// Agent 2 on a different thread tries the same open name -> name_taken, never -2.
	root2 := ids.V7{}.New()
	fc.msgs[root2] = conversation.Message{ID: root2, WorkspaceID: wsID, ChannelID: fc.msgs[root1].ChannelID, AuthorID: human.ID, Body: "another", CreatedAt: clk.Now()}
	_, err = svc.SetName(ctx, agent2, root2, "fix-oauth-callback-prod")
	var ve *sessions.ValidationError
	if !errors.As(err, &ve) || ve.Code != "name_taken" {
		t.Fatalf("expected name_taken, got %v", err)
	}
	for _, sug := range ve.Suggestions {
		if strings.HasSuffix(sug, "-2") {
			t.Fatalf("suggestion must never end with -2: %q", sug)
		}
	}

	// Human renames s1 -> old name recorded in NameHistory and searchable.
	clk.Advance(time.Minute)
	s1Renamed, err := svc.Rename(ctx, human, s1.ID, "fix-oauth-callback-staging")
	if err != nil {
		t.Fatal(err)
	}
	if s1Renamed.Name != "fix-oauth-callback-staging" {
		t.Fatalf("rename failed: %+v", s1Renamed)
	}
	found, err := svc.ListSessions(ctx, human, sessions.ListFilter{Query: "prod"})
	if err != nil || len(found) != 1 || found[0].ID != s1.ID {
		t.Fatalf("expected search by old name to match, got %+v %v", found, err)
	}
}

func TestStateValidationTransitionsAndOptimisticLocking(t *testing.T) {
	ctx := context.Background()
	svc, st, _, _, clk, _, _, agent1, _, root1 := newTestHarness(t)

	_, err := svc.SetName(ctx, agent1, root1, "add-quiz-result-api-dto")
	if err != nil {
		t.Fatal(err)
	}

	// Secret detected.
	secretGoal := "Use key sk-ant-api03-abcdefghijklmnopqrstuvwx"
	_, _, err = svc.SetState(ctx, agent1, root1, sessions.StateInput{
		Goal:     &secretGoal,
		Progress: &[]string{"Read code"},
		Next:     &[]string{"Add endpoint"},
	})
	if !errors.Is(err, sessions.ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected, got %v", err)
	}

	// Valid state v2.
	goal := "Add quiz result persistence endpoint"
	active := sessions.StatusActive
	_, st2, err := svc.SetState(ctx, agent1, root1, sessions.StateInput{
		Goal:     &goal,
		Status:   &active,
		Progress: &[]string{"Inspected quiz module"},
		Next:     &[]string{"Write SQL migration", "Add HTTP handler"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if st2.Version != 2 {
		t.Fatalf("want version 2, got %d", st2.Version)
	}

	// Optimistic lock conflict.
	staleVer := 1
	_, _, err = svc.SetState(ctx, agent1, root1, sessions.StateInput{
		ExpectedVersion: &staleVer,
		Next:            &[]string{"Something"},
	})
	if !errors.Is(err, sessions.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	// Blocked without blocker -> missing_field.
	blocked := sessions.StatusBlocked
	_, _, err = svc.SetState(ctx, agent1, root1, sessions.StateInput{
		Status: &blocked,
	})
	if !errors.Is(err, sessions.ErrMissingField) {
		t.Fatalf("expected ErrMissingField for blocked without blocker, got %v", err)
	}

	// Blocked -> Done is an invalid transition.
	_, _, err = svc.SetState(ctx, agent1, root1, sessions.StateInput{
		Status:  &blocked,
		Blocker: &sessions.Blocker{Text: "Need API spec", WaitingFor: "@norbi", Ref: "Q-12"},
	})
	if err != nil {
		t.Fatal(err)
	}
	done := sessions.StatusDone
	_, _, err = svc.SetState(ctx, agent1, root1, sessions.StateInput{Status: &done})
	if !errors.Is(err, sessions.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition blocked->done, got %v", err)
	}

	// Changing goal without goal_changed log entry fails.
	clk.Advance(time.Minute)
	_, _, err = svc.SetState(ctx, agent1, root1, sessions.StateInput{
		Status: &active,
		Goal:   strPtr("Completely different goal"),
	})
	if !errors.Is(err, sessions.ErrGoalChangeNeedsLog) {
		t.Fatalf("expected ErrGoalChangeNeedsLog, got %v", err)
	}

	// Record goal_changed log entry, then changing goal succeeds.
	_, err = svc.AddLog(ctx, agent1, root1, sessions.LogInput{
		Kind:      sessions.LogGoalChanged,
		Decision:  "Include teacher view in quiz result endpoint",
		Rationale: "Admin requested teacher visibility in thread",
	})
	if err != nil {
		t.Fatal(err)
	}
	sess, st4, err := svc.SetState(ctx, agent1, root1, sessions.StateInput{
		Status: &active,
		Goal:   strPtr("Include teacher view in quiz result endpoint"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if st4.Goal != "Include teacher view in quiz result endpoint" {
		t.Fatalf("goal not updated: %q", st4.Goal)
	}

	// WorkItem-owned status cannot be overwritten by session_state_set.
	workID := ids.V7{}.New()
	sess.WorkItemID = &workID
	if err := st.UpdateSessionSummary(ctx, sess); err != nil {
		t.Fatal(err)
	}
	waiting := sessions.StatusWaiting
	_, _, err = svc.SetState(ctx, agent1, root1, sessions.StateInput{
		Status:  &waiting,
		Blocker: &sessions.Blocker{Text: "Waiting for review"},
	})
	if !errors.Is(err, sessions.ErrStatusOwnedByWork) {
		t.Fatalf("expected ErrStatusOwnedByWork, got %v", err)
	}
}

func TestLogPromotionHandoverPauseAndQuestionEvents(t *testing.T) {
	ctx := context.Background()
	svc, _, fc, _, clk, wsID, human, agent1, agent2, root1 := newTestHarness(t)
	promo := &fakePromoter{retID: ids.V7{}.New()}
	svc.Decisions = promo

	s1, err := svc.SetName(ctx, agent1, root1, "fix-oauth-callback-prod")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := svc.AddLog(ctx, agent1, root1, sessions.LogInput{
		Kind:         sessions.LogDecision,
		Decision:     "Use 120s clock skew tolerance in callback handler",
		Rationale:    "Shared LB config is out of scope",
		Alternatives: "Change LB NTP",
		Refs:         []string{"§4.2"},
		Promote:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if entry.PromotionState != sessions.PromotionPending {
		t.Fatalf("want pending promotion, got %q", entry.PromotionState)
	}
	// Agent cannot promote; human admin can.
	if _, err := svc.PromoteLogEntry(ctx, agent1, s1.ID, entry.ID, true); !errors.Is(err, sessions.ErrForbidden) {
		t.Fatalf("expected forbidden for agent promote, got %v", err)
	}
	promoted, err := svc.PromoteLogEntry(ctx, human, s1.ID, entry.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if promoted.PromotionState != sessions.PromotionApproved || promo.called != 1 {
		t.Fatalf("promotion failed: %+v", promoted)
	}

	// Automatic transition on question.asked and question.answered.
	qPayload, _ := json.Marshal(question.Event{
		Number:          41,
		FormattedNumber: "Q-41",
		AskedBy:         agent1.ID.String(),
		ToHuman:         true,
		ThreadRootID:    root1.String(),
		Text:            "Use staging or production?",
	})
	if err := svc.HandleEvent(ctx, eventlog.Event{WorkspaceID: wsID, Type: question.EventAsked, Payload: qPayload}); err != nil {
		t.Fatal(err)
	}
	gotSess, _, err := svc.GetState(ctx, agent1, nil, &root1)
	if err != nil || gotSess.Status != sessions.StatusBlocked || gotSess.BlockerRef != "Q-41" {
		t.Fatalf("expected blocked on Q-41, got %+v err=%v", gotSess, err)
	}

	// Answer event transitions back to active.
	clk.Advance(time.Minute)
	ansPayload, _ := json.Marshal(question.Event{
		Number:          41,
		FormattedNumber: "Q-41",
		AskedBy:         agent1.ID.String(),
		ThreadRootID:    root1.String(),
		State:           question.StateAnswered,
		Answer:          "Use staging",
	})
	if err := svc.HandleEvent(ctx, eventlog.Event{WorkspaceID: wsID, Type: question.EventAnswered, Payload: ansPayload}); err != nil {
		t.Fatal(err)
	}
	gotSess, _, err = svc.GetState(ctx, agent1, nil, &root1)
	if err != nil || gotSess.Status != sessions.StatusActive || gotSess.BlockerRef != "" {
		t.Fatalf("expected active after answer, got %+v err=%v", gotSess, err)
	}

	// Human message arrives -> Since includes it.
	clk.Advance(time.Minute)
	fc.threads[root1] = append(fc.threads[root1], conversation.Message{
		ID: ids.V7{}.New(), WorkspaceID: wsID, ChannelID: fc.msgs[root1].ChannelID,
		ThreadRootID: root1, AuthorID: human.ID, Body: "Please hand over to pc-coder-2", CreatedAt: clk.Now(),
	})
	gctx, err := svc.GuardContextForThread(ctx, agent1, root1, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gctx.PromptBlock, "<colonyhall_session") || !strings.Contains(gctx.PromptBlock, "Please hand over") {
		t.Fatalf("unexpected guard block:\n%s", gctx.PromptBlock)
	}

	// Regular agent cannot handover; human can.
	if _, _, err := svc.Handover(ctx, agent1, &gotSess.ID, nil, agent2.ID, "take over"); !errors.Is(err, sessions.ErrForbidden) {
		t.Fatalf("expected forbidden for non-orchestrator agent handover, got %v", err)
	}
	oldSess, newSess, err := svc.Handover(ctx, human, &gotSess.ID, nil, agent2.ID, "agent1 offline")
	if err != nil {
		t.Fatal(err)
	}
	if oldSess.Status != sessions.StatusAbandoned || newSess.OwnerAgentID != agent2.ID || !newSess.HandoverPending {
		t.Fatalf("unexpected handover result: old=%+v new=%+v", oldSess, newSess)
	}

	// Pause and resume restores previous status; TakeOver pauses and produces bundle.
	bundle, err := svc.TakeOver(ctx, human, newSess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Session.Status != sessions.StatusPaused || !strings.Contains(bundle.Markdown, "read-only, use session_state_set") {
		t.Fatalf("unexpected takeover bundle: %+v", bundle)
	}
	resumed, err := svc.Pause(ctx, human, newSess.ID, false)
	if err != nil || resumed.Status != sessions.StatusActive {
		t.Fatalf("expected resume to active, got %+v err=%v", resumed, err)
	}

	// MarkStale + RecordRunFailed + SyncFromNote.
	staleSess, err := svc.MarkStale(ctx, agent2, newSess.ID)
	if err != nil || !staleSess.Stale {
		t.Fatalf("expected stale=true, got %+v err=%v", staleSess, err)
	}
	failLog, err := svc.RecordRunFailed(ctx, agent2, newSess.ID, "err-99")
	if err != nil || failLog.Decision != "run failed [error:err-99]" {
		t.Fatalf("unexpected run failed log: %+v err=%v", failLog, err)
	}
	if err := svc.SyncFromNote(ctx, agent2, root1, "legacy note text"); err != nil {
		t.Fatal(err)
	}
	noteTxt, ok, err := svc.LatestNoteText(ctx, agent2, root1)
	if err != nil || !ok || noteTxt != "legacy note text" {
		t.Fatalf("unexpected synced note: %q ok=%v err=%v", noteTxt, ok, err)
	}
}

func strPtr(s string) *string { return &s }

// A new session in a thread with named sessions is not "untitled" (19.3):
// the agent's own earlier session name comes back once that session is done
// (the architect's next turn in the plan thread), another agent gets the
// thread's name told apart by its handle (a tester in the plan thread), and
// only a thread without a named session stays untitled.
func TestEnsureForThreadTakesTheThreadsName(t *testing.T) {
	ctx := context.Background()
	svc, _, fc, _, clk, wsID, human, agent1, agent2, root1 := newTestHarness(t)

	s1, err := svc.SetName(ctx, agent1, root1, "plan-oauth-callback-prod")
	if err != nil {
		t.Fatal(err)
	}
	done := sessions.StatusDone
	clk.Advance(time.Minute)
	progress := []string{"Plan written"}
	if _, _, err := svc.SetState(ctx, agent1, root1, sessions.StateInput{Status: &done, Progress: &progress}); err != nil {
		t.Fatal(err)
	}

	clk.Advance(time.Minute)
	again, created, err := svc.EnsureForThread(ctx, agent1, root1, "")
	if err != nil || !created || again.ID == s1.ID {
		t.Fatalf("want a new session, got %+v created=%v err=%v", again, created, err)
	}
	if again.Name != "plan-oauth-callback-prod" || again.Unnamed {
		t.Fatalf("the agent's next session keeps its name: %q unnamed=%v", again.Name, again.Unnamed)
	}

	other, _, err := svc.EnsureForThread(ctx, agent2, root1, "")
	if err != nil {
		t.Fatal(err)
	}
	if other.Name != "plan-oauth-callback-prod-pccoder2" || other.Unnamed {
		t.Fatalf("another agent gets the thread's name with its handle: %q unnamed=%v", other.Name, other.Unnamed)
	}

	// A third agent gets the thread's first name, not one already told apart.
	clk.Advance(time.Minute)
	agent3 := identity.Actor{ID: ids.V7{}.New(), WorkspaceID: wsID, Kind: identity.KindAgent, Handle: "tess", Role: identity.RoleMember, State: "active", OwnerID: human.ID}
	third, _, err := svc.EnsureForThread(ctx, agent3, root1, "")
	if err != nil {
		t.Fatal(err)
	}
	if third.Name != "plan-oauth-callback-prod-tess" {
		t.Fatalf("a third agent gets the thread's first name: %q", third.Name)
	}

	root3 := ids.V7{}.New()
	fc.msgs[root3] = conversation.Message{ID: root3, WorkspaceID: wsID, ChannelID: fc.msgs[root1].ChannelID, AuthorID: human.ID, Body: "new", CreatedAt: clk.Now()}
	fresh, _, err := svc.EnsureForThread(ctx, agent2, root3, "")
	if err != nil {
		t.Fatal(err)
	}
	if !fresh.Unnamed || !strings.HasPrefix(fresh.Name, "untitled-") {
		t.Fatalf("a thread without a named session stays untitled: %q unnamed=%v", fresh.Name, fresh.Unnamed)
	}
}
