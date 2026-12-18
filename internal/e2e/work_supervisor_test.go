// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// The Focus plan, part 14 (docs/27 11): the "Mehet" names a supervisor
// agent with no other role in the plan; it is woken for the breakdown and
// each submit. The server's rules find a stalled item, two failed runs in
// a row and files outside the item's areas, and tell the orchestrator in
// the item's thread, once each. The supervisor's flags to a human and its
// pause reach the human in at most one combined notice an hour; the paused
// plan shows one "Plan paused" card with the reason, and only a human
// resumes it.
func TestWorkSupervisor(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	ctx := context.Background()
	planID, planThread := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	sup := e.newRoleAgent(t, "watch-1", "supervisor")
	base := "/api/v1/plans/" + planID
	drain := func() {
		t.Helper()
		if err := e.app.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	supervise := func() int {
		t.Helper()
		n, err := e.app.Work.SuperviseDue(ctx, t.Logf)
		if err != nil {
			t.Fatal(err)
		}
		drain()
		return n
	}
	inbox := func(tok string) int {
		t.Helper()
		var in apispec.Inbox
		e.do("GET", "/api/v1/agent/inbox", tok, nil, &in)
		return in.Total
	}
	threadHas := func(root, text string) int {
		t.Helper()
		var th apispec.Thread
		e.do("GET", "/api/v1/messages/"+root+"/thread", owner, nil, &th)
		n := 0
		for _, m := range th.Replies {
			if strings.Contains(m.Body, text) {
				n++
			}
		}
		return n
	}

	// The supervisor has no other role in the plan.
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"supervisor_id": w1.id}, nil); st != http.StatusBadRequest {
		t.Fatalf("a worker as supervisor: %d, want 400", st)
	}
	var run apispec.FocusPlanRun
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"supervisor_id": sup.id, "approve_breakdown": false}, &run); st != http.StatusCreated ||
		run.SupervisorId == nil || run.SupervisorId.String() != sup.id {
		t.Fatalf("Mehet: %d %+v", st, run)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save the result", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	supBefore := inbox(sup.token)
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	drain()
	if got := inbox(sup.token); got != supBefore+1 || threadHas(planThread, "Non-goals") != 1 {
		t.Fatalf("the supervisor is woken for the breakdown: inbox %d, want %d", got, supBefore+1)
	}
	item := e.items(t, planID)[1]
	itemThread := item.ThreadRootId.String()
	if item.State != "assigned" {
		t.Fatalf("item: %+v", item)
	}

	// Nothing to say yet; a stalled S item (3 hours) is the orchestrator's, once.
	if n := supervise(); n != 0 {
		t.Fatalf("signals on a fresh plan: %d", n)
	}
	orchBefore := inbox(orch.token)
	e.clock.Advance(3*time.Hour + time.Minute)
	if n := supervise(); n != 1 || threadHas(itemThread, "has not moved for 3h1m0s") != 1 || inbox(orch.token) != orchBefore+1 {
		t.Fatalf("the stall signal: %d, orchestrator inbox %d (was %d)", n, inbox(orch.token), orchBefore)
	}
	if n := supervise(); n != 0 {
		t.Fatalf("the same stall again: %d", n)
	}

	// Two failed runs of the worker in a row in the item's thread.
	report := func(status string) {
		t.Helper()
		body := map[string]any{"phase": "work", "client": "claude-code", "model": "m", "session_id": "s", "channel_id": e.generalID(),
			"items": 1, "input_tokens": 1, "output_tokens": 1, "cache_read_tokens": 0, "cache_write_tokens": 0, "duration_ms": 1,
			"status": status, "thread_root_id": itemThread}
		if st := e.do("POST", "/api/v1/agent/runs", w1.token, body, nil); st != http.StatusCreated {
			t.Fatalf("report a run: %d", st)
		}
		drain()
	}
	report("error")
	report("ok") // a success breaks the row
	report("error")
	if threadHas(itemThread, "runs failed in a row") != 0 {
		t.Fatal("a failed run after a success is no row")
	}
	report("error")
	if threadHas(itemThread, "the worker's last 2 runs failed in a row") != 1 {
		t.Fatal("no failed-runs signal")
	}
	// runs_list (13.13): the supervisor reads the runs (the role allows it
	// only to the supervisor; the service checks the plan's supervisor).
	if text, isErr := e.mcpCall(sup.token, "runs_list", map[string]any{"plan": "P-1", "task": "P-1/1", "limit": 3}); isErr ||
		strings.Count(text, "@coder-1 in P-1/1: ") != 3 || strings.Count(text, ": error,") != 2 || !strings.HasPrefix(text, "- ") {
		t.Fatalf("runs_list: %s", text)
	}
	if text, isErr := e.mcpCall(sup.token, "runs_list", map[string]any{"plan": "P-1"}); isErr || strings.Count(text, "@coder-1") != 4 {
		t.Fatalf("runs_list of the plan: %s", text)
	}

	// A submit with files outside the item's areas: the reviewer (here the
	// orchestrator) is told; the supervisor is woken to check the plan.
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	supBefore = inbox(sup.token)
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{"task": "P-1/1", "summary": "Saved.",
		"checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "commit": "abc1234",
		"test_run": e.passedRun(t, w1.token, item.Id.String()), "files": []string{"backend/quiz/save.go", "web/src/App.tsx"}}); isErr {
		t.Fatalf("work_submit: %s", text)
	}
	drain()
	if threadHas(itemThread, "changed files outside its areas (backend/quiz/): web/src/App.tsx") != 1 {
		t.Fatal("no scope signal")
	}
	if inbox(sup.token) != supBefore+1 || threadHas(itemThread, "does it deviate from the plan?") != 1 {
		t.Fatal("the supervisor is not woken for the submit")
	}

	// Only the plan's supervisor flags and pauses (a worker has no such
	// tool; a general agent has it, but is not this plan's supervisor).
	other := e.newRoleAgent(t, "helper-1", "general")
	if text, isErr := e.mcpCall(other.token, "supervisor_flag", map[string]any{"plan": "P-1", "to": "human", "text": "x"}); !isErr ||
		!strings.Contains(text, "supervisor") {
		t.Fatalf("another agent's flag: %v %s", isErr, text)
	}
	if text, isErr := e.mcpCall(sup.token, "supervisor_flag", map[string]any{"plan": "P-1", "task": "P-1/1", "to": "human",
		"text": "P-1/1 saves the result twice; the plan (§4.2) says once."}); isErr {
		t.Fatalf("supervisor_flag: %s", text)
	}
	if threadHas(planThread, "saves the result twice") != 0 {
		t.Fatal("a human's signal waits for the combined notice")
	}
	if n := supervise(); n != 1 || threadHas(planThread, "@norbi Supervisor: 1 signal(s) on P-1") != 1 {
		t.Fatalf("the combined notice: %d", n)
	}

	// The pause: within the hour no second notice; after it, one more.
	e.clock.Advance(time.Minute)
	if text, isErr := e.mcpCall(sup.token, "plan_pause", map[string]any{"plan": "P-1", "reason": "The items drift from the plan."}); isErr ||
		!strings.Contains(text, "paused") {
		t.Fatalf("plan_pause: %v %s", isErr, text)
	}
	drain()
	var plan apispec.FocusPlanDetail
	e.do("GET", base, owner, nil, &plan)
	if plan.Plan.State != "paused" {
		t.Fatalf("plan state: %s", plan.Plan.State)
	}
	if text, isErr := e.mcpCall(sup.token, "plan_pause", map[string]any{"plan": "P-1", "reason": "again"}); !isErr {
		t.Fatalf("pausing a paused plan: %s", text)
	}
	if n := supervise(); n != 0 {
		t.Fatalf("a second notice within the hour: %d", n)
	}
	e.clock.Advance(time.Hour)
	if n := supervise(); n != 1 || threadHas(planThread, "the plan is paused; only a human resumes it") != 1 {
		t.Fatalf("the second notice: %d", n)
	}
	var att apispec.FocusAttentionList
	e.do("GET", "/api/v1/focus/attention", owner, nil, &att)
	cards := 0
	for _, it := range att.Items {
		if it.Kind == apispec.PlanPaused {
			cards++
			if it.Priority != 1 || it.Reason == nil || !strings.Contains(*it.Reason, "The items drift from the plan.") {
				t.Fatalf("the paused card: %+v", it)
			}
		}
	}
	if cards != 1 {
		t.Fatalf("paused cards: %d, want 1 (%+v)", cards, att.Items)
	}
	// A paused plan is not watched: no stall signal while it waits.
	e.clock.Advance(24 * time.Hour)
	if n := supervise(); n != 0 {
		t.Fatalf("signals on a paused plan: %d", n)
	}
	if st := e.do("POST", base+"/resume", sup.token, nil, nil); st == http.StatusOK {
		t.Fatal("the supervisor resumed the plan")
	}
	if st := e.do("POST", base+"/resume", owner, nil, nil); st != http.StatusOK {
		t.Fatalf("resume: %d", st)
	}
	e.do("GET", "/api/v1/focus/attention", owner, nil, &att)
	for _, it := range att.Items {
		if it.Kind == apispec.PlanPaused {
			t.Fatal("the paused card stays after resume")
		}
	}
}

// TestWorkSupervisorSettings: the workspace's supervisor thresholds (13.13)
// replace the defaults: a stalled S item after 30 minutes, not 3 hours.
func TestWorkSupervisorSettings(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	ctx := context.Background()
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	var set apispec.FocusBudgetSettings
	if st := e.do("PATCH", "/api/v1/focus/budget/settings", owner, map[string]any{"supervisor": map[string]any{
		"stall_after_s_min": 30, "failed_runs_signal": 3}}, &set); st != http.StatusOK ||
		set.Supervisor.StallAfterSMin != 30 || set.Supervisor.FailedRunsSignal != 3 || set.Supervisor.StallAfterMMin != 1440 ||
		set.Supervisor.ChatterLimit != 20 || set.Supervisor.ChatterWindowMin != 10 || set.Supervisor.QuestionTimeoutMin != 15 {
		t.Fatalf("settings: %d %+v", st, set.Supervisor)
	}
	for _, bad := range []map[string]any{{"stall_after_s_min": 5}, {"chatter_limit": 1}, {"failed_runs_signal": 21}} {
		if st := e.do("PATCH", "/api/v1/focus/budget/settings", owner, map[string]any{"supervisor": bad}, nil); st != http.StatusBadRequest {
			t.Fatalf("%v: %d, want 400", bad, st)
		}
	}
	if st := e.do("PATCH", "/api/v1/focus/budget/settings", w1.token, map[string]any{"supervisor": map[string]any{"stall_after_s_min": 600}},
		nil); st != http.StatusForbidden {
		t.Fatalf("an agent changes the settings: %d, want 403", st)
	}
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save the result", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	supervise := func() int {
		t.Helper()
		n, err := e.app.Work.SuperviseDue(ctx, t.Logf)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	e.clock.Advance(29 * time.Minute)
	if n := supervise(); n != 0 {
		t.Fatalf("a stall before 30 minutes: %d", n)
	}
	e.clock.Advance(2 * time.Minute)
	if n := supervise(); n != 1 {
		t.Fatalf("the stall after 30 minutes: %d", n)
	}
}

// TestWorkSupervisorScopeGlob: a dir/** area matches files at any depth below
// dir/ without raising a scope alert, while files outside the area still do
// (issue #114).
func TestWorkSupervisorScopeGlob(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	ctx := context.Background()
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	rev := e.newRoleAgent(t, "rev-1", "reviewer")
	sup := e.newRoleAgent(t, "watch-1", "supervisor")
	threadHas := func(root, text string) int {
		t.Helper()
		var th apispec.Thread
		e.do("GET", "/api/v1/messages/"+root+"/thread", owner, nil, &th)
		n := 0
		for _, m := range th.Replies {
			if strings.Contains(m.Body, text) {
				n++
			}
		}
		return n
	}

	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{
		"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"reviewer_ids": []string{rev.id}, "supervisor_id": sup.id, "approve_breakdown": false,
	}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{
		"plan": "P-1", "title": "Admin endpoint", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/internal/**"},
	}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	item := e.items(t, planID)[1]
	itemThread := item.ThreadRootId.String()

	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	checklist := []map[string]any{{"item": "tests", "status": "ok"}}
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{
		"task": "P-1/1", "summary": "Added admin handler.", "checklist": checklist,
		"commit": "abc1234", "test_run": e.passedRun(t, w1.token, item.Id.String()),
		"files": []string{"backend/internal/api/admin.go"},
	}); isErr {
		t.Fatalf("work_submit (in scope): %s", text)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := threadHas(itemThread, "changed files outside its areas"); got != 0 {
		t.Fatalf("nested file inside backend/internal/** raised %d scope alert(s), want 0", got)
	}

	// Send back for a fix and resubmit with a file outside the area: only the
	// outside file must be reported.
	if text, isErr := e.mcpCall(rev.token, "review_fail", map[string]any{
		"task": "P-1/1", "commit": "abc1234",
		"findings": []map[string]any{{"file": "backend/internal/api/admin.go", "line": 1, "severity": "blocking", "reason": "add check", "ref": "errors_logging"}},
	}); isErr {
		t.Fatalf("review_fail: %s", text)
	}
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start (resubmit): %s", text)
	}
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{
		"task": "P-1/1", "summary": "Added check and touched frontend.", "checklist": checklist,
		"commit": "def5678", "test_run": e.passedRun(t, w1.token, item.Id.String()),
		"files": []string{"backend/internal/api/admin.go", "frontend/src/a.ts"},
	}); isErr {
		t.Fatalf("work_submit (out of scope): %s", text)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := threadHas(itemThread, "changed files outside its areas (backend/internal/**): frontend/src/a.ts."); got != 1 {
		t.Fatalf("scope alert for frontend/src/a.ts: %d, want 1", got)
	}
}
