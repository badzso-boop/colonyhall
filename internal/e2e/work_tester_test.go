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

// The Focus plan, part 12a (docs/27 10.1, 4.1): the "Mehet" names a tester;
// an item with a test step goes to it after a human's review and wakes it
// (no human test card); test_fail turns the failed step into a blocking
// finding for the worker; after the fix the re-test goes to the same tester,
// who passes it with a report and files. Once every item is integrated the
// plan moves to its integration test and the tester is asked to try the
// plan branch; a failed integration test sends the plan back to in progress
// with the failed step for the orchestrator, whose fix item runs as before;
// the second integration test passes, and the plan waits for a human's
// acceptance with a card. Every report is listed with the plan.
func TestWorkTesterRole(t *testing.T) {
	e := focusEnv(t)
	ctx := context.Background()
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	tester := e.newRoleAgent(t, "tester-1", "tester")
	base := "/api/v1/plans/" + planID

	// A tester is a tester (or general) agent with no other role in the plan.
	for name, body := range map[string]map[string]any{
		"a worker as tester":    {"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "tester_ids": []string{w1.id}},
		"an orchestrator role":  {"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "tester_ids": []string{orch.id}},
		"the same tester x 2":   {"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "tester_ids": []string{tester.id, tester.id}},
		"tester and supervisor": {"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "tester_ids": []string{tester.id}, "supervisor_id": tester.id},
	} {
		if st := e.do("POST", base+"/go", owner, body, nil); st != http.StatusBadRequest {
			t.Fatalf("%s: %d, want 400", name, st)
		}
	}
	var run apispec.FocusPlanRun
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"tester_ids": []string{tester.id}, "approve_breakdown": false}, &run); st != http.StatusCreated ||
		len(run.TesterIds) != 1 || run.TesterIds[0].String() != tester.id {
		t.Fatalf("Mehet: %d %+v", st, run)
	}
	if inbox, _ := e.mcpCall(orch.token, "inbox", map[string]any{}); !strings.Contains(inbox, "Testers: @tester-1") {
		t.Fatalf("the orchestrator is not told about the tester: %s", inbox)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save the result", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}, "test_kind": "web"}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	item1 := e.items(t, planID)[1].Id.String()

	submit := func(commit string) {
		t.Helper()
		if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
			t.Fatalf("work_start: %s", text)
		}
		in := map[string]any{"task": "P-1/1", "summary": "Saved the result.", "commit": commit,
			"checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "test_run": e.passedRun(t, w1.token, item1)}
		if text, isErr := e.mcpCall(w1.token, "work_submit", in); isErr {
			t.Fatalf("work_submit: %s", text)
		}
		var it apispec.FocusWorkItem
		if st := e.do("POST", "/api/v1/work/"+item1+"/review", owner, map[string]any{"pass": true}, &it); st != http.StatusOK || it.State != "test" {
			t.Fatalf("review pass: %d %+v", st, it)
		}
	}

	// The reviewed item goes to the tester, not to a human.
	submit("abc1234def")
	items := e.items(t, planID)
	if items[1].TesterId == nil || items[1].TesterId.String() != tester.id {
		t.Fatalf("the item did not go to the tester: %+v", items[1])
	}
	if inbox, _ := e.mcpCall(tester.token, "inbox", map[string]any{}); !strings.Contains(inbox, "P-1/1 is waiting for your test") ||
		!strings.Contains(inbox, "local-preview") {
		t.Fatalf("the tester's inbox: %s", inbox)
	}
	for _, a := range e.attention(t) {
		if a == "work_test P-1/1" {
			t.Fatal("a human test card while the plan's tester has the item")
		}
	}

	// test_fail: a report without a failed step or a note is refused; the
	// failed step becomes the worker's blocking finding.
	if text, isErr := e.mcpCall(tester.token, "test_fail", map[string]any{"task": "P-1/1",
		"steps": []map[string]any{{"ref": "E1", "action": "Open the results", "ok": true}}}); !isErr {
		t.Fatalf("a failure without a reason: %s", text)
	}
	if text, isErr := e.mcpCall(tester.token, "test_fail", map[string]any{"task": "P-1/1", "plan": "P-1",
		"steps": []map[string]any{{"action": "x", "ok": false}}}); !isErr {
		t.Fatalf("both task and plan: %s", text)
	}
	failed := []map[string]any{{"ref": "E1", "action": "Save a quiz result", "expected": "the result is listed", "actual": "a 500 error", "ok": false}}
	if text, isErr := e.mcpCall(tester.token, "test_fail", map[string]any{"task": "P-1/1", "steps": failed, "environment": "local-preview"}); isErr ||
		!strings.Contains(text, "fix round 1") {
		t.Fatalf("test_fail: %v %s", isErr, text)
	}
	items = e.items(t, planID)
	if items[1].State != "fix" || len(items[1].Findings) != 1 || items[1].Findings[0].Severity != "blocking" ||
		!strings.Contains(items[1].Findings[0].Reason, "a 500 error") {
		t.Fatalf("after the failed test: %+v", items[1])
	}
	if inbox, _ := e.mcpCall(w1.token, "inbox", map[string]any{}); !strings.Contains(inbox, "Save a quiz result: expected the result is listed, got a 500 error") {
		t.Fatalf("the worker's inbox: %s", inbox)
	}

	// The re-test goes to the same tester; it passes with a report and a file.
	submit("bcd2345")
	file := newID()
	if text, isErr := e.mcpCall(tester.token, "test_pass", map[string]any{"task": "P-1/1", "commit": "bcd2345",
		"steps":    []map[string]any{{"ref": "E1", "action": "Save a quiz result", "expected": "the result is listed", "actual": "listed", "ok": true}},
		"file_ids": []string{file}, "notes": "Works."}); isErr || !strings.Contains(text, "waits for integration") {
		t.Fatalf("test_pass: %v %s", isErr, text)
	}
	if st := e.do("POST", "/api/v1/work/"+item1+"/integrated", owner, map[string]any{"pr_url": "https://git.example.com/pulls/1"}, nil); st != http.StatusOK {
		t.Fatalf("integrated: %d", st)
	}

	// Every item is in: the plan's integration test, with the tester asked.
	plan := func() apispec.FocusPlanState {
		t.Helper()
		var d apispec.FocusPlanDetail
		if st := e.do("GET", base, owner, nil, &d); st != http.StatusOK {
			t.Fatalf("get the plan: %d", st)
		}
		return d.Plan.State
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if st := plan(); st != apispec.FocusPlanStateIntegrationTest {
		t.Fatalf("after the last item: %s", st)
	}
	if inbox, _ := e.mcpCall(tester.token, "inbox", map[string]any{}); !strings.Contains(inbox, "every work item of P-1 is integrated") {
		t.Fatalf("the integration test request: %s", inbox)
	}
	if st := e.do("POST", base+"/integration-test", w1.token, map[string]any{"pass": true}, nil); st != http.StatusForbidden {
		t.Fatalf("a worker reporting the integration test: %d, want 403", st)
	}

	// A failed integration test: back to in progress, the orchestrator gets
	// the failed step and adds a fix item, which runs as before.
	planFail := []map[string]any{{"ref": "E2", "action": "List the results on a phone", "actual": "the table overflows", "ok": false}}
	if text, isErr := e.mcpCall(tester.token, "test_fail", map[string]any{"plan": "P-1", "steps": planFail}); isErr ||
		!strings.Contains(text, "orchestrator creates fix items") {
		t.Fatalf("plan test_fail: %v %s", isErr, text)
	}
	if st := plan(); st != apispec.FocusPlanStateInProgress {
		t.Fatalf("after the failed integration test: %s", st)
	}
	if inbox, _ := e.mcpCall(orch.token, "inbox", map[string]any{}); !strings.Contains(inbox, "failed the integration test") ||
		!strings.Contains(inbox, "[E2] List the results on a phone") {
		t.Fatalf("the orchestrator's inbox: %s", inbox)
	}
	if st := e.do("POST", base+"/integration-test", owner, map[string]any{"pass": true}, nil); st != http.StatusConflict {
		t.Fatalf("an integration test while in progress: %d, want 409", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Fit the table on a phone", "size": "S",
		"refs": []string{"E2"}, "areas": []string{"web/results/"}}); isErr {
		t.Fatalf("the fix item: %s", text)
	}
	fix := e.items(t, planID)[2]
	if fix.State != "assigned" {
		t.Fatalf("the fix item is not scheduled: %+v", fix)
	}
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/2"}); isErr {
		t.Fatalf("start the fix: %s", text)
	}
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{"task": "P-1/2", "summary": "Wrapped the table.", "commit": "cde3456",
		"checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "test_run": e.passedRun(t, w1.token, fix.Id.String())}); isErr {
		t.Fatalf("submit the fix: %s", text)
	}
	if st := e.do("POST", "/api/v1/work/"+fix.Id.String()+"/review", owner, map[string]any{"pass": true}, nil); st != http.StatusOK {
		t.Fatalf("review the fix: %d", st)
	}
	if st := e.do("POST", "/api/v1/work/"+fix.Id.String()+"/integrated", owner, nil, nil); st != http.StatusOK {
		t.Fatalf("integrate the fix: %d", st)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if st := plan(); st != apispec.FocusPlanStateIntegrationTest {
		t.Fatalf("after the fix: %s", st)
	}

	// The second integration test passes: the plan waits for acceptance.
	if text, isErr := e.mcpCall(tester.token, "test_pass", map[string]any{"plan": "P-1", "environment": "local-preview",
		"steps": []map[string]any{{"ref": "E1", "action": "Save a result", "ok": true}, {"ref": "E2", "action": "List on a phone", "ok": true}}}); isErr ||
		!strings.Contains(text, "waits for a human's acceptance") {
		t.Fatalf("plan test_pass: %v %s", isErr, text)
	}
	if st := plan(); st != apispec.FocusPlanStateAcceptance {
		t.Fatalf("after the passed integration test: %s", st)
	}
	if att := e.attentionItems(t, "plan_acceptance"); len(att) != 1 || att[0].Priority != 5 || att[0].PlanId.String() != planID {
		t.Fatalf("the acceptance card: %+v", att)
	}

	// Every report, oldest first: the item's two and the plan's two.
	var reports apispec.FocusTestReportList
	if st := e.do("GET", base+"/test-reports", owner, nil, &reports); st != http.StatusOK || len(reports.Items) != 4 {
		t.Fatalf("the reports: %d %+v", st, reports)
	}
	var got []string
	for _, r := range reports.Items {
		kind := "plan"
		if r.WorkItemId != nil {
			kind = "item"
		}
		got = append(got, kind+map[bool]string{true: "+", false: "-"}[r.Pass])
		if r.TesterId.String() != tester.id {
			t.Fatalf("a report by someone else: %+v", r)
		}
	}
	if s := strings.Join(got, ","); s != "item-,item+,plan-,plan+" {
		t.Fatalf("the reports: %s", s)
	}
	if r := reports.Items[1]; r.Commit != "bcd2345" || len(r.FileIds) != 1 || r.FileIds[0].String() != file || r.Note != "Works." ||
		len(r.Steps) != 1 || r.Steps[0].Ref == nil || *r.Steps[0].Ref != "E1" {
		t.Fatalf("the item's passing report: %+v", r)
	}
}
