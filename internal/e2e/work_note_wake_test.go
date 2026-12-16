// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"net/http"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// A Focus note a human's action posts in a thread wakes only the agent it
// is for (live test, 2026-12-16): a human set a running plan's testers,
// and the "waiting for your test" note, authored by the human, reached
// every agent that had written in the item's thread as a plain thread
// reply. The orchestrator, the reviewer and the worker each ran only to
// say it was not for them. A human's own reply still reaches them.
func TestWorkHumanNoteWakesOnlyItsTarget(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	rev := e.newRoleAgent(t, "rev-1", "reviewer")
	tester := e.newRoleAgent(t, "tester-1", "tester")
	base := "/api/v1/plans/" + planID

	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"reviewer_ids": []string{rev.id}, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save the result", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}, "test_kind": "web"}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	item := e.items(t, planID)[1]
	item1, thread := item.Id.String(), item.ThreadRootId.String()
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{"task": "P-1/1", "summary": "Saved the result.", "commit": "abc1234def",
		"checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "test_run": e.passedRun(t, w1.token, item1)}); isErr {
		t.Fatalf("work_submit: %s", text)
	}
	// All three write in the item's thread, as they did live.
	for _, a := range []roleAgent{orch, w1, rev} {
		if _, st := e.send(a.token, e.generalID(), map[string]any{"body": "noted, " + a.handle, "thread_root_id": thread}); st != http.StatusCreated {
			t.Fatalf("%s writes in the thread: %d", a.handle, st)
		}
	}
	if text, isErr := e.mcpCall(rev.token, "review_pass", map[string]any{"task": "P-1/1", "commit": "abc1234def"}); isErr {
		t.Fatalf("review_pass: %s", text)
	}
	if it := e.items(t, planID)[1]; it.State != "test" || it.TesterId != nil {
		t.Fatalf("after review without a tester: %+v", it)
	}
	before := map[string]int{}
	for _, a := range []roleAgent{orch, w1, rev} {
		before[a.handle] = len(e.inbox(a.token))
	}

	var run apispec.FocusPlanRun
	if st := e.do("PUT", base+"/run/testers", owner, map[string]any{"tester_ids": []string{tester.id}}, &run); st != http.StatusOK {
		t.Fatalf("set the testers: %d", st)
	}
	if inbox, _ := e.mcpCall(tester.token, "inbox", map[string]any{}); !strings.Contains(inbox, "P-1/1 is waiting for your test") {
		t.Fatalf("the tester's inbox: %s", inbox)
	}
	// The tester's guard reads the submitted commit, not the task branch.
	var wctx apispec.FocusWorkContext
	if st := e.do("GET", "/api/v1/work/context?thread_root_id="+thread, tester.token, nil, &wctx); st != http.StatusOK ||
		wctx.AssignedToCaller == nil || *wctx.AssignedToCaller || wctx.CommitSha == nil || *wctx.CommitSha != "abc1234def" {
		t.Fatalf("the tester's work context: %d %+v", st, wctx)
	}
	for _, a := range []roleAgent{orch, w1, rev} {
		for _, in := range e.inbox(a.token)[before[a.handle]:] {
			t.Errorf("@%s was woken by the testers note: %s %q", a.handle, in.Kind, in.Body)
		}
	}

	// A human's own reply in the thread still reaches the agents there.
	if _, st := e.send(owner, e.generalID(), map[string]any{"body": "Thanks all.", "thread_root_id": thread}); st != http.StatusCreated {
		t.Fatalf("the human's reply: %d", st)
	}
	found := false
	for _, in := range e.inbox(w1.token) {
		found = found || strings.Contains(in.Body, "Thanks all.")
	}
	if !found {
		t.Fatal("a human's reply in the thread no longer reaches the worker")
	}
}
