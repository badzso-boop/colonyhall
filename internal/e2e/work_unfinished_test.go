// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	workmod "colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/server"
)

// The Focus plan, 11 (live test, 2026-12-16): a worker's run in its item's
// thread ended with the item still in its hands (it said it was waiting for
// tests its client ran in the background), and nothing woke it. Now the
// server wakes the worker once per streak (assignment, round and state),
// at most work.UnfinishedNudges times per item; never for a failed run,
// while a colony-terminal terminal runs in the thread, while a question of
// the item is open, or once the item left the worker's hands.
func TestWorkUnfinishedRun(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	ctx := context.Background()
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id,
		"worker_ids": []string{w1.id}, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save the result", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	drain := func() {
		t.Helper()
		if err := e.app.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	drain()
	item := e.items(t, planID)[1]
	if item.State != "assigned" || item.ThreadRootId == nil {
		t.Fatalf("item: %+v", item)
	}
	thread := item.ThreadRootId.String()
	inbox := func() int {
		t.Helper()
		var in apispec.Inbox
		e.do("GET", "/api/v1/agent/inbox", w1.token, nil, &in)
		return in.Total
	}
	nudges := func() (int, string) {
		t.Helper()
		var th apispec.Thread
		e.do("GET", "/api/v1/messages/"+thread+"/thread", owner, nil, &th)
		n, last := 0, ""
		for _, m := range th.Replies {
			if strings.Contains(m.Body, "Supervisor (unfinished_run)") {
				n++
				last = m.Body
			}
		}
		return n, last
	}
	report := func(status string, terminals bool) {
		t.Helper()
		body := map[string]any{"phase": "direct", "client": "antigravity", "model": "m", "session_id": "s", "channel_id": e.generalID(),
			"items": 1, "input_tokens": 1, "output_tokens": 1, "cache_read_tokens": 0, "cache_write_tokens": 0, "duration_ms": 1,
			"status": status, "thread_root_id": thread}
		if terminals {
			body["terminals_running"] = true
		}
		if st := e.do("POST", "/api/v1/agent/runs", w1.token, body, nil); st != http.StatusCreated {
			t.Fatalf("report a run: %d", st)
		}
		drain()
	}
	want := func(step string, n int) {
		t.Helper()
		if got, _ := nudges(); got != n {
			t.Fatalf("%s: %d unfinished_run nudges, want %d", step, got, n)
		}
	}

	// A failed run has its own signal; a running terminal wakes the agent itself.
	report("error", false)
	want("failed run", 0)
	report("ok", true)
	want("terminal running", 0)

	// The run ended with the item still assigned: the worker is woken, once.
	before := inbox()
	report("ok", false)
	want("first unfinished run", 1)
	if _, body := nudges(); !strings.Contains(body, "@coder-1") || !strings.Contains(body, "P-1/1 is still assigned") ||
		!strings.Contains(body, "work_submit") {
		t.Fatalf("nudge: %s", body)
	}
	if got := inbox(); got != before+1 {
		t.Fatalf("worker inbox %d, want %d", got, before+1)
	}
	report("ok", false)
	want("the same streak", 1)

	// work_start starts a new streak, but an open question means the worker waits.
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	q, isErr := e.mcpCall(w1.token, "ask", map[string]any{"question": "Which table?", "thread": thread})
	if isErr || !strings.HasPrefix(q, "Q-") {
		t.Fatalf("ask: %s", q)
	}
	drain()
	report("ok", false)
	want("open question", 1)
	if text, isErr := e.mcpCall(w1.token, "withdraw", map[string]any{"question": strings.Fields(q)[0]}); isErr {
		t.Fatalf("withdraw: %s", text)
	}
	drain()
	if it := e.items(t, planID)[1]; it.OpenQuestions != 0 || it.State != "in_progress" {
		t.Fatalf("after withdraw: questions %d, state %s", it.OpenQuestions, it.State)
	}
	report("ok", false)
	want("in progress, no question", 2)
	if _, body := nudges(); !strings.Contains(body, "is still in_progress") {
		t.Fatalf("nudge: %s", body)
	}

	// Out of the worker's hands: nothing.
	if text, isErr := e.mcpCall(w1.token, "work_block", map[string]any{"task": "P-1/1", "reason": "the schema is unclear"}); isErr {
		t.Fatalf("work_block: %s", text)
	}
	drain()
	report("ok", false)
	want("blocked", 2)

	// A new round (a review sent it back) would be a new streak, but the
	// item already had its UnfinishedNudges: the stall signal takes over.
	id, err := ids.Parse(item.Id.String())
	if err != nil {
		t.Fatal(err)
	}
	it, err := e.app.Work.Store.GetItem(ctx, e.workspaceID(), id)
	if err != nil {
		t.Fatal(err)
	}
	it.State, it.Rounds = workmod.StateFix, it.Rounds+1
	if err := e.app.Work.Store.UpdateItem(ctx, &it); err != nil {
		t.Fatal(err)
	}
	report("ok", false)
	want("over the cap", workmod.UnfinishedNudges)
}
