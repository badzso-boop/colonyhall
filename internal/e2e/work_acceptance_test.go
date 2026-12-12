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

// The Focus plan, part 12b (docs/27 10.4, 4.1): a plan without a tester
// waits for a human's acceptance once its last item is integrated. An agent
// cannot decide; an acceptance with a failed point, or a send-back with
// nothing failed, is refused. A send-back moves the plan back to in
// progress, the orchestrator gets the failed points and the metrics count
// them; after the fix item the plan waits again, and the acceptance closes
// it at once when the server watches no final pull request (the plan ends:
// no card, no pause). Every decision is listed with the plan.
func TestWorkAcceptance(t *testing.T) {
	e := focusEnv(t)
	ctx := context.Background()
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	base := "/api/v1/plans/" + planID

	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	finish := func(number int, title string, refs []string) {
		t.Helper()
		if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": title, "size": "S",
			"refs": refs, "areas": []string{"backend/quiz/"}}); isErr {
			t.Fatalf("work_create: %s", text)
		}
		if number == 1 {
			if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
				t.Fatalf("breakdown: %s", text)
			}
		}
		it := e.items(t, planID)[number]
		ref := "P-1/" + string(rune('0'+number))
		if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": ref}); isErr {
			t.Fatalf("work_start: %s", text)
		}
		if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{"task": ref, "summary": "Done.", "commit": "abc1234def",
			"checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "test_run": e.passedRun(t, w1.token, it.Id.String())}); isErr {
			t.Fatalf("work_submit: %s", text)
		}
		if st := e.do("POST", "/api/v1/work/"+it.Id.String()+"/review", owner, map[string]any{"pass": true}, nil); st != http.StatusOK {
			t.Fatalf("review: %d", st)
		}
		if st := e.do("POST", "/api/v1/work/"+it.Id.String()+"/integrated", owner, nil, nil); st != http.StatusOK {
			t.Fatalf("integrated: %d", st)
		}
		if err := e.app.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	plan := func() apispec.FocusPlanState {
		t.Helper()
		var d apispec.FocusPlanDetail
		if st := e.do("GET", base, owner, nil, &d); st != http.StatusOK {
			t.Fatalf("get the plan: %d", st)
		}
		return d.Plan.State
	}
	finish(1, "Save the result", []string{"K1", "E1", "K2", "E2"})
	if st := plan(); st != apispec.FocusPlanStateAcceptance {
		t.Fatalf("without a tester: %s", st)
	}

	// Only a human decides, and only a consistent decision.
	if st := e.do("POST", base+"/acceptances", orch.token, map[string]any{"accept": true}, nil); st != http.StatusForbidden {
		t.Fatalf("an agent accepting: %d, want 403", st)
	}
	for name, body := range map[string]map[string]any{
		"accept with a failed point": {"accept": true, "points": []map[string]any{{"ref": "E1", "ok": false}}},
		"send back with nothing":     {"accept": false, "points": []map[string]any{{"ref": "E1", "ok": true}}},
		"a point twice":              {"accept": false, "points": []map[string]any{{"ref": "E1", "ok": false}, {"ref": "E1", "ok": false}}},
	} {
		if st := e.do("POST", base+"/acceptances", owner, body, nil); st != http.StatusBadRequest {
			t.Fatalf("%s: %d, want 400", name, st)
		}
	}

	// A send-back: the orchestrator gets the failed point, the plan runs.
	var sent apispec.FocusAcceptance
	if st := e.do("POST", base+"/acceptances", owner, map[string]any{"accept": false, "note": "Almost.",
		"points": []map[string]any{{"ref": "E1", "ok": true}, {"ref": "E2", "ok": false, "note": "the button overflows on a phone"}}}, &sent); st != http.StatusCreated ||
		sent.Accept || len(sent.Points) != 2 {
		t.Fatalf("send back: %d %+v", st, sent)
	}
	if st := plan(); st != apispec.FocusPlanStateInProgress {
		t.Fatalf("after the send-back: %s", st)
	}
	if inbox, _ := e.mcpCall(orch.token, "inbox", map[string]any{}); !strings.Contains(inbox, "sent P-1 back from the acceptance") ||
		!strings.Contains(inbox, "[E2] the button overflows on a phone") || strings.Contains(inbox, "[E1]") {
		t.Fatalf("the orchestrator's inbox: %s", inbox)
	}
	if st := e.do("POST", base+"/acceptances", owner, map[string]any{"accept": true}, nil); st != http.StatusConflict {
		t.Fatalf("accepting a running plan: %d, want 409", st)
	}
	var m apispec.FocusMetricsOverview
	if st := e.do("GET", "/api/v1/focus/metrics", owner, nil, &m); st != http.StatusOK || len(m.Plans) != 1 || m.Plans[0].AcceptanceSendbacks != 1 {
		t.Fatalf("the metrics count the sent-back point: %d %+v", st, m.Plans)
	}

	// The fix item: the plan waits again; the acceptance closes it.
	finish(2, "Fit the button on a phone", []string{"E2"})
	if st := plan(); st != apispec.FocusPlanStateAcceptance {
		t.Fatalf("after the fix: %s", st)
	}
	if st := e.do("POST", base+"/acceptances", owner, map[string]any{"accept": true,
		"points": []map[string]any{{"ref": "E1", "ok": true}, {"ref": "E2", "ok": true}}}, nil); st != http.StatusCreated {
		t.Fatalf("accept: %d", st)
	}
	if st := plan(); st != apispec.FocusPlanStateClosed {
		t.Fatalf("no final pull request to watch: %s, want closed", st)
	}
	var run apispec.FocusPlanRun
	if st := e.do("GET", base+"/run", owner, nil, &run); st != http.StatusOK || run.AcceptedAt == nil || run.ClosedAt == nil ||
		run.AcceptedBy == nil {
		t.Fatalf("the run: %d %+v", st, run)
	}
	if len(e.attentionItems(t, "plan_acceptance")) != 0 || len(e.attentionItems(t, "work_final_pr")) != 0 {
		t.Fatal("a card for a closed plan")
	}
	if st := e.do("POST", base+"/pause", owner, nil, nil); st != http.StatusConflict {
		t.Fatalf("pausing a closed plan: %d, want 409", st)
	}
	if st := e.do("POST", base+"/acceptances", owner, map[string]any{"accept": true}, nil); st != http.StatusConflict {
		t.Fatalf("accepting a closed plan: %d, want 409", st)
	}
	var list apispec.FocusAcceptanceList
	if st := e.do("GET", base+"/acceptances", owner, nil, &list); st != http.StatusOK || len(list.Items) != 2 ||
		list.Items[0].Accept || !list.Items[1].Accept || list.Items[0].Note != "Almost." {
		t.Fatalf("the decisions: %d %+v", st, list)
	}
}
