// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// A plan a human starts with an architect wakes the architect in the plan's
// thread (live test, 2026-12-16: a human started P-1 with an architect and
// wrote in its thread without a mention; the architect never heard of it).
// Once the architect answers there, the human's replies without a mention
// reach it as in any thread. A plan the architect starts itself wakes it no
// second time.
func TestPlanCreateWakesTheArchitect(t *testing.T) {
	e := focusEnv(t)
	owner, agent := server.DevAdminToken, server.DevAgentToken
	general := e.generalID()
	inbox := func() []apispec.InboxItem {
		t.Helper()
		if err := e.app.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
		var in apispec.Inbox
		if s := e.do("GET", "/api/v1/agent/inbox", agent, nil, &in); s != http.StatusOK {
			t.Fatalf("inbox: %d", s)
		}
		ackIDs := make([]string, len(in.Items))
		for i, it := range in.Items {
			ackIDs[i] = it.Id.String()
		}
		if len(ackIDs) > 0 {
			e.do("POST", "/api/v1/agent/inbox/ack", agent, map[string]any{"ids": ackIDs}, nil)
		}
		return in.Items
	}
	inbox() // whatever the dev seed left

	var c apispec.FocusPlanCreated
	if st := e.do("POST", "/api/v1/plans", owner, map[string]any{"title": "Post notifications", "channel_id": general,
		"architect_id": e.agentID()}, &c); st != http.StatusCreated {
		t.Fatalf("create: %d", st)
	}
	root := c.Plan.ThreadRootId.String()
	items := inbox()
	if len(items) != 1 || items[0].ThreadRootId == nil || items[0].ThreadRootId.String() != root || !items[0].Mentioned ||
		!strings.Contains(items[0].Body, "you are the architect of P-1 Post notifications") {
		t.Fatalf("the architect's wake-up: %+v", items)
	}

	// The note's plan_read gives the template of a plan with no version yet.
	if text, isErr := e.mcpCall(agent, "plan_read", map[string]any{"plan": "P-1"}); isErr ||
		!strings.Contains(text, "The template to commit:") || !strings.Contains(text, "# P-1: Post notifications") {
		t.Fatalf("plan_read without a version: %v %s", isErr, text)
	}

	// The architect answers in the thread; the human's next reply needs no mention.
	if _, s := e.send(agent, general, map[string]any{"body": "Here. What shall we plan?", "thread_root_id": root}); s != http.StatusCreated {
		t.Fatalf("the architect's answer: %d", s)
	}
	inbox()
	if _, s := e.send(owner, general, map[string]any{"body": "Read issue 8 and plan it", "thread_root_id": root}); s != http.StatusCreated {
		t.Fatalf("the human's reply: %d", s)
	}
	if items := inbox(); len(items) != 1 || !strings.Contains(items[0].Body, "issue 8") {
		t.Fatalf("the human's unmentioned reply: %+v", items)
	}

	// A plan the architect starts itself: no note, no extra wake-up.
	ask, _ := e.send(owner, general, map[string]any{"body": "Let's plan the quiz results page."})
	if text, isErr := e.mcpCall(agent, "plan_create", map[string]any{"title": "Quiz results", "message": ask.ID}); isErr ||
		!strings.Contains(text, "Created P-2.") {
		t.Fatalf("plan_create: %v %s", isErr, text)
	}
	for _, it := range inbox() {
		if strings.Contains(it.Body, "you are the architect") {
			t.Fatalf("an architect that started its own plan was woken: %+v", it)
		}
	}
	for _, m := range e.messages(general) {
		if strings.Contains(m.Body, "you are the architect of P-2") {
			t.Fatalf("a note for an architect's own plan: %s", m.Body)
		}
	}
}
