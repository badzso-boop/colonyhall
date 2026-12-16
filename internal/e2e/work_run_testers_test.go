// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// The Focus plan, 10.1 (live test, 2026-12-16): a plan started without a
// tester sends a reviewed item with a test step to a human. A human sets
// the plan's testers afterwards: the checks are those of "Mehet", an agent
// may not do it, and the item already waiting goes to the new tester with
// the usual request. Emptying the list hands it back to a human.
func TestWorkSetRunTesters(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	tester := e.newRoleAgent(t, "tester-1", "tester")
	base := "/api/v1/plans/" + planID

	if st := e.do("PUT", base+"/run/testers", owner, map[string]any{"tester_ids": []string{tester.id}}, nil); st != http.StatusNotFound {
		t.Fatalf("testers before \"Mehet\": %d, want 404", st)
	}
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save the result", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}, "test_kind": "web"}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	item1 := e.items(t, planID)[1].Id.String()
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{"task": "P-1/1", "summary": "Saved the result.", "commit": "abc1234def",
		"checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "test_run": e.passedRun(t, w1.token, item1)}); isErr {
		t.Fatalf("work_submit: %s", text)
	}
	var it apispec.FocusWorkItem
	if st := e.do("POST", "/api/v1/work/"+item1+"/review", owner, map[string]any{"pass": true}, &it); st != http.StatusOK ||
		it.State != "test" || it.TesterId != nil {
		t.Fatalf("review pass without a tester: %d %+v", st, it)
	}
	if !slices.Contains(e.attention(t), "work_test P-1/1") {
		t.Fatalf("no human test card without a tester: %v", e.attention(t))
	}

	// The checks of "Mehet": a tester has no other role in the plan.
	for name, list := range map[string][]string{
		"a worker":          {w1.id},
		"the orchestrator":  {orch.id},
		"the same one x 2":  {tester.id, tester.id},
		"not an agent role": {newID()},
	} {
		if st := e.do("PUT", base+"/run/testers", owner, map[string]any{"tester_ids": list}, nil); st != http.StatusBadRequest {
			t.Fatalf("%s as tester: %d, want 400", name, st)
		}
	}
	if st := e.do("PUT", base+"/run/testers", tester.token, map[string]any{"tester_ids": []string{tester.id}}, nil); st != http.StatusForbidden {
		t.Fatalf("an agent setting the testers: %d, want 403", st)
	}

	// The waiting item goes to the new tester at once.
	var run apispec.FocusPlanRun
	if st := e.do("PUT", base+"/run/testers", owner, map[string]any{"tester_ids": []string{tester.id}}, &run); st != http.StatusOK ||
		len(run.TesterIds) != 1 || run.TesterIds[0].String() != tester.id {
		t.Fatalf("set the testers: %d %+v", st, run)
	}
	items := e.items(t, planID)
	if items[1].State != "test" || items[1].TesterId == nil || items[1].TesterId.String() != tester.id {
		t.Fatalf("the waiting item did not go to the tester: %+v", items[1])
	}
	if inbox, _ := e.mcpCall(tester.token, "inbox", map[string]any{}); !strings.Contains(inbox, "P-1/1 is waiting for your test") {
		t.Fatalf("the tester's inbox: %s", inbox)
	}
	if slices.Contains(e.attention(t), "work_test P-1/1") {
		t.Fatal("a human test card while the plan's tester has the item")
	}
	if st := e.do("GET", base+"/run", owner, nil, &run); st != http.StatusOK || len(run.TesterIds) != 1 {
		t.Fatalf("the stored run: %d %+v", st, run)
	}

	// No tester left: the item waits for a human again.
	if st := e.do("PUT", base+"/run/testers", owner, map[string]any{"tester_ids": []string{}}, &run); st != http.StatusOK || len(run.TesterIds) != 0 {
		t.Fatalf("clear the testers: %d %+v", st, run)
	}
	if items = e.items(t, planID); items[1].TesterId != nil {
		t.Fatalf("the item kept a removed tester: %+v", items[1])
	}
	if !slices.Contains(e.attention(t), "work_test P-1/1") {
		t.Fatalf("no human test card after the testers were cleared: %v", e.attention(t))
	}
}
