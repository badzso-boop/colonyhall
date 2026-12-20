// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/planfile"
	"colonyhall/internal/server"
)

type roleAgent struct{ id, handle, token string }

// newRoleAgent creates an API-key agent with a Focus role.
func (e *env) newRoleAgent(t *testing.T, handle, role string) roleAgent {
	t.Helper()
	var me apispec.Actor
	e.do("GET", "/api/v1/me", server.DevAdminToken, nil, &me)
	var created struct {
		Actor apispec.Actor `json:"actor"`
		Token string        `json:"token"`
	}
	if st := e.do("POST", "/api/v1/agents", server.DevAdminToken, map[string]any{"handle": handle, "display_name": handle,
		"api_key": true, "agent_role": role, "owner_id": me.Id.String()}, &created); st != http.StatusCreated {
		t.Fatalf("create %s: %d", handle, st)
	}
	if st := e.do("POST", "/api/v1/channels/"+e.generalID()+"/members", server.DevAdminToken, map[string]any{"actor_id": created.Actor.Id.String()}, nil); st >= 300 {
		t.Fatalf("add %s to #general: %d", handle, st)
	}
	return roleAgent{id: created.Actor.Id.String(), handle: handle, token: created.Token}
}

// fillPlan fills chapters 1-6 of a plan template, with K1 and E1 (of K1),
// so that it may be Ready.
func fillPlan(t *testing.T, file string) string {
	t.Helper()
	for n, b := range map[int]planfile.Block{
		1: {ID: newID(), Kind: planfile.KindParagraph, Text: "Students see their quiz results."},
		2: {ID: newID(), Kind: planfile.KindList, Text: "- quiz-app"},
		3: {ID: newID(), Kind: planfile.KindRequirement, Ref: "K1", Text: "**K1.** The result is saved."},
		4: {ID: newID(), Kind: planfile.KindParagraph, Text: "A results table."},
		5: {ID: newID(), Kind: planfile.KindParagraph, Text: "No statistics."},
		6: {ID: newID(), Kind: planfile.KindAcceptance, Ref: "E1", Text: "- requirement: K1\n- expected: saved"},
	} {
		file = newBlockAfter(t, file, n, b)
	}
	return file
}

// readyPlan writes P-1 with K1, K2, E1 (of K1) and E2 (of K2) through the
// dev agent as its architect, and returns the plan's id and thread.
func readyPlan(t *testing.T, e *env) (string, string) {
	t.Helper()
	return readyPlanIn(t, e, "")
}

// readyPlanIn is readyPlan with the plan in a project (its name; "": none).
func readyPlanIn(t *testing.T, e *env, project string) (string, string) {
	t.Helper()
	owner, agent := server.DevAdminToken, server.DevAgentToken
	ask, _ := e.send(owner, e.generalID(), map[string]any{"body": "Let's plan the quiz results."})
	args := map[string]any{"title": "Quiz results", "message": ask.ID}
	if project != "" {
		args["project"] = project
	}
	text, isErr := e.mcpCall(agent, "plan_create", args)
	if isErr {
		t.Fatalf("plan_create: %s", text)
	}
	file := fillPlan(t, text[strings.Index(text, "# P-1: Quiz results"):])
	file = newBlockAfter(t, file, 3, planfile.Block{ID: newID(), Kind: planfile.KindRequirement, Ref: "K2", Text: "**K2.** The results are listed."})
	file = newBlockAfter(t, file, 6, planfile.Block{ID: newID(), Kind: planfile.KindAcceptance, Ref: "E2", Text: "- requirement: K2\n- expected: listed"})
	if text, _ = e.mcpCall(agent, "plan_submit", map[string]any{"plan": "P-1", "commit": "a1b2c3d", "content": file}); !strings.Contains(text, "accepted") {
		t.Fatalf("submit: %s", text)
	}
	var list apispec.FocusPlanList
	e.do("GET", "/api/v1/plans", owner, nil, &list)
	return list.Plans[0].Id.String(), ask.ID
}

// passedRun records a passed local unit test run of a worker.
func (e *env) passedRun(t *testing.T, token, itemID string) string {
	t.Helper()
	var run apispec.TestRun
	if st := e.do("POST", "/api/v1/test-runs", token, map[string]any{"level": "unit", "work_item_id": itemID, "command": "make ci-quick"}, &run); st != http.StatusCreated {
		t.Fatalf("start a test run: %d", st)
	}
	if st := e.do("POST", "/api/v1/test-runs/"+run.Id.String()+"/finish", token, map[string]any{"status": "passed", "exit_code": 0}, &run); st != http.StatusOK {
		t.Fatalf("finish the test run: %d", st)
	}
	return run.Id.String()
}

func (e *env) items(t *testing.T, planID string) map[int]apispec.FocusWorkItem {
	t.Helper()
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var list apispec.FocusWorkItemList
	if st := e.do("GET", "/api/v1/work?plan_id="+planID, server.DevAdminToken, nil, &list); st != http.StatusOK {
		t.Fatalf("list work: %d", st)
	}
	out := map[int]apispec.FocusWorkItem{}
	for _, it := range list.Items {
		out[it.Number] = it
	}
	return out
}

// attentionItems lists the "Needs your attention" cards of one kind.
func (e *env) attentionItems(t *testing.T, kind string) []apispec.FocusAttentionItem {
	t.Helper()
	var att apispec.FocusAttentionList
	e.do("GET", "/api/v1/focus/attention", server.DevAdminToken, nil, &att)
	var out []apispec.FocusAttentionItem
	for _, it := range att.Items {
		if string(it.Kind) == kind {
			out = append(out, it)
		}
	}
	return out
}

func (e *env) attention(t *testing.T) []string {
	t.Helper()
	var att apispec.FocusAttentionList
	e.do("GET", "/api/v1/focus/attention", server.DevAdminToken, nil, &att)
	var out []string
	for _, it := range att.Items {
		s := string(it.Kind)
		if it.WorkItemRef != nil {
			s += " " + *it.WorkItemRef
		}
		out = append(out, s)
	}
	return out
}

// The Focus plan, part 5 (docs/27 4.1, 4.2, 7.1-7.2, 8, F2): a human says
// "Mehet" with an orchestrator and two workers; the orchestrator breaks the
// plan down, the server refuses a breakdown that misses an E and accepts
// the fixed one; the human approves it; the scheduler gives the first wave
// to the two workers (the third item waits for its dependency); a worker
// submits only with a passed local test run; a human's review sends it back
// once, then passes it; after the human's merge the waiting item is
// assigned. Review and merge are manual in F2.
func TestWorkBreakdownToIntegration(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	w2 := e.newRoleAgent(t, "coder-2", "worker")
	base := "/api/v1/plans/" + planID

	// "Mehet": humans only, with fitting roles.
	if st := e.do("POST", base+"/go", orch.token, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id}}, nil); st != http.StatusForbidden {
		t.Fatalf("an agent saying Mehet: %d, want 403", st)
	}
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": w1.id, "worker_ids": []string{w2.id}}, nil); st != http.StatusBadRequest {
		t.Fatalf("a worker as orchestrator: %d, want 400", st)
	}
	// An agent that cannot read the plan's channel could not answer there.
	var outsider struct {
		Actor apispec.Actor `json:"actor"`
	}
	var me apispec.Actor
	e.do("GET", "/api/v1/me", owner, nil, &me)
	e.do("POST", "/api/v1/agents", owner, map[string]any{"handle": "outsider", "display_name": "outsider", "api_key": true,
		"agent_role": "worker", "owner_id": me.Id.String()}, &outsider)
	if st, body := e.raw("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id,
		"worker_ids": []string{outsider.Actor.Id.String()}}); st != http.StatusBadRequest || !strings.Contains(body, "cannot read the plan") {
		t.Fatalf("a worker outside the channel: %d %s", st, body)
	}
	var run apispec.FocusPlanRun
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id, w2.id},
		"budget_runs": 50}, &run); st != http.StatusCreated || run.Parallelism != 2 || run.BreakdownState != "open" || !run.ApproveBreakdown {
		t.Fatalf("Mehet: %d %+v", st, run)
	}
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id}}, nil); st != http.StatusConflict {
		t.Fatalf("a second Mehet: %d, want 409", st)
	}
	var plan apispec.FocusPlanDetail
	if e.do("GET", base, owner, nil, &plan); plan.Plan.State != "breakdown" {
		t.Fatalf("the plan after Mehet: %+v", plan.Plan)
	}
	// The orchestrator was woken in the plan's thread.
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if inbox, _ := e.mcpCall(orch.token, "inbox", map[string]any{}); !strings.Contains(inbox, "please break it down") {
		t.Fatalf("the orchestrator's inbox: %s", inbox)
	}

	// The breakdown: a migration first, the API and the list after it.
	create := func(args map[string]any) {
		t.Helper()
		args["plan"] = "P-1"
		if text, isErr := e.mcpCall(orch.token, "work_create", args); isErr {
			t.Fatalf("work_create %v: %s", args["title"], text)
		}
	}
	create(map[string]any{"title": "Results table migration", "description": "Add quiz_result.", "size": "S",
		"refs": []string{"K1", "4.1"}, "areas": []string{"migrations/"}})
	create(map[string]any{"title": "Save the result", "size": "M", "refs": []string{"E1"}, "areas": []string{"backend/quiz/save.go"}})
	create(map[string]any{"title": "List the results", "size": "S", "refs": []string{"E2"}, "areas": []string{"backend/quiz/list.go"},
		"depends_on": []string{"1"}})
	text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"})
	if !isErr || !strings.Contains(text, "item 1: the item cites no acceptance criterion (E)") {
		t.Fatalf("a breakdown without an E on item 1: %v %s", isErr, text)
	}
	if text, isErr = e.mcpCall(orch.token, "work_update", map[string]any{"task": "P-1/1", "title": "Results table migration",
		"size": "S", "refs": []string{"K1", "E1"}, "areas": []string{"migrations/"}}); isErr {
		t.Fatalf("work_update: %s", text)
	}
	if text, isErr = e.mcpCall(orch.token, "work_update", map[string]any{"task": "P-1/2", "title": "Save the result",
		"size": "M", "refs": []string{"E1"}, "areas": []string{"backend/quiz/save.go"}, "depends_on": []string{"1"}}); isErr {
		t.Fatalf("work_update 2: %s", text)
	}
	if text, isErr = e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr || !strings.Contains(text, "2 waves") {
		t.Fatalf("the fixed breakdown: %v %s", isErr, text)
	}
	if att := e.attention(t); len(att) == 0 || att[0] != "breakdown_proposed" {
		t.Fatalf("attention: %v", att)
	}

	// A change request goes back; the resubmitted breakdown is approved.
	if st := e.do("POST", base+"/breakdown/decision", owner, map[string]any{"decision": "changes"}, nil); st != http.StatusBadRequest {
		t.Fatalf("changes without a note: %d, want 400", st)
	}
	if st := e.do("POST", base+"/breakdown/decision", owner, map[string]any{"decision": "changes", "note": "Do the list before saving."}, &run); st != http.StatusOK || run.BreakdownState != "open" {
		t.Fatalf("changes: %d %+v", st, run)
	}
	if text, isErr = e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("resubmit: %s", text)
	}
	if st := e.do("POST", base+"/breakdown/decision", orch.token, map[string]any{"decision": "approve"}, nil); st != http.StatusForbidden {
		t.Fatalf("the orchestrator approving: %d, want 403", st)
	}
	if st := e.do("POST", base+"/breakdown/decision", owner, map[string]any{"decision": "approve"}, &run); st != http.StatusOK || run.BreakdownState != "approved" {
		t.Fatalf("approve: %d %+v", st, run)
	}

	// Wave 1: only the migration (both others depend on it).
	items := e.items(t, planID)
	if items[1].State != "assigned" || items[1].AssigneeId == nil || items[1].AssigneeId.String() != w1.id ||
		items[1].Branch != "colony/coder-1/p1-1-results-table-migration" || items[1].ThreadRootId == nil {
		t.Fatalf("item 1: %+v", items[1])
	}
	if items[2].State != "new" || items[3].State != "new" || items[2].Wave != 2 {
		t.Fatalf("items 2, 3 wait: %+v %+v", items[2], items[3])
	}
	if e.do("GET", base, owner, nil, &plan); plan.Plan.State != "in_progress" {
		t.Fatalf("the plan after the approval: %s", plan.Plan.State)
	}
	inbox, _ := e.mcpCall(w1.token, "inbox", map[string]any{})
	if !strings.Contains(inbox, "P-1/1 is yours") || !strings.Contains(inbox, "colony/coder-1/p1-1-results-table-migration") ||
		!strings.Contains(inbox, "The result is saved.") || !strings.Contains(inbox, "colony test -level unit") ||
		!strings.Contains(inbox, "pass that id as test_run") {
		t.Fatalf("the worker's task frame: %s", inbox)
	}

	// The worker: start, then submit only with a passed local test run.
	if _, isErr = e.mcpCall(w2.token, "work_start", map[string]any{"task": "P-1/1"}); !isErr {
		t.Fatal("another worker starting the item")
	}
	if text, isErr = e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	item1 := items[1].Id.String()
	checklist := []map[string]any{{"item": "tests", "status": "ok"}, {"item": "docs", "status": "n.a.", "note": "no docs"}}
	submit := map[string]any{"task": "P-1/1", "summary": "Added the table.", "checklist": checklist, "commit": "abc1234", "test_run": newID()}
	if text, isErr = e.mcpCall(w1.token, "work_submit", submit); !isErr || !strings.Contains(text, "passed local test run") {
		t.Fatalf("a submit without a test run: %v %s", isErr, text)
	}
	submit["test_run"] = e.passedRun(t, w1.token, item1)
	if text, isErr = e.mcpCall(w1.token, "work_submit", submit); isErr || !strings.Contains(text, "waiting for review") {
		t.Fatalf("work_submit: %v %s", isErr, text)
	}
	if att := e.attention(t); len(att) == 0 || att[0] != "work_review P-1/1" {
		t.Fatalf("attention after the submit: %v", att)
	}

	// The human's review: blocking findings send it back to the same worker.
	if st := e.do("POST", "/api/v1/work/"+item1+"/review", w1.token, map[string]any{"pass": true}, nil); st != http.StatusForbidden {
		t.Fatalf("the worker reviewing itself: %d, want 403", st)
	}
	if st := e.do("POST", "/api/v1/work/"+item1+"/review", owner, map[string]any{"pass": false}, nil); st != http.StatusBadRequest {
		t.Fatalf("a fail without findings: %d, want 400", st)
	}
	var it apispec.FocusWorkItem
	if st := e.do("POST", "/api/v1/work/"+item1+"/review", owner, map[string]any{"pass": false, "findings": []map[string]any{
		{"file": "migrations/00001_x.sql", "line": 3, "severity": "blocking", "reason": "no index on quiz_id"}}}, &it); st != http.StatusOK ||
		it.State != "fix" || it.Rounds != 1 || len(it.Findings) != 1 {
		t.Fatalf("review fail: %d %+v", st, it)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if inbox, _ = e.mcpCall(w1.token, "inbox", map[string]any{}); !strings.Contains(inbox, "needs fixes (round 1)") || !strings.Contains(inbox, "no index on quiz_id") {
		t.Fatalf("the findings reach the worker: %s", inbox)
	}
	if text, isErr = e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("restart: %s", text)
	}
	submit["commit"], submit["test_run"] = "bcd2345", e.passedRun(t, w1.token, item1)
	if text, isErr = e.mcpCall(w1.token, "work_submit", submit); isErr {
		t.Fatalf("resubmit: %s", text)
	}
	if st := e.do("POST", "/api/v1/work/"+item1+"/review", owner, map[string]any{"pass": true}, &it); st != http.StatusOK || it.State != "integration" {
		t.Fatalf("review pass: %d %+v", st, it)
	}
	if st := e.do("POST", "/api/v1/work/"+item1+"/integrated", owner, map[string]any{"pr_url": "https://git.example.com/pulls/7"}, &it); st != http.StatusOK ||
		it.State != "integrated" || it.PrUrl != "https://git.example.com/pulls/7" {
		t.Fatalf("integrated: %d %+v", st, it)
	}

	// Wave 2: both items start, one per worker.
	items = e.items(t, planID)
	if items[2].State != "assigned" || items[3].State != "assigned" || items[2].AssigneeId == nil || items[3].AssigneeId == nil ||
		*items[2].AssigneeId == *items[3].AssigneeId {
		t.Fatalf("wave 2: %+v %+v", items[2], items[3])
	}

	// The log keeps every step.
	var log apispec.FocusWorkItemEventList
	if st := e.do("GET", "/api/v1/work/"+item1+"/events", owner, nil, &log); st != http.StatusOK {
		t.Fatalf("events: %d", st)
	}
	var steps []string
	for _, ev := range log.Events {
		if ev.Kind == "state" {
			steps = append(steps, ev.ToState)
		}
	}
	if got := strings.Join(steps, ","); got != "assigned,in_progress,review,fix,in_progress,review,integration,integrated" {
		t.Fatalf("the log: %s", got)
	}

	// Cancelling the plan cancels its open items.
	if st := e.do("POST", base+"/cancel", owner, nil, nil); st != http.StatusOK {
		t.Fatalf("cancel: %d", st)
	}
	items = e.items(t, planID)
	if items[2].State != "cancelled" || items[3].State != "cancelled" || items[1].State != "integrated" {
		t.Fatalf("after the cancel: %s %s %s", items[1].State, items[2].State, items[3].State)
	}
}

// Without the Focus switch there is no work route and no work tool.
func TestWorkNeedsTheFocusSwitch(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/api/v1/work?plan_id=" + newID(), "/api/v1/work/" + newID()} {
		if st, _ := e.raw("GET", path, server.DevAdminToken, nil); st != http.StatusNotFound {
			t.Fatalf("GET %s with the switch off: %d, want 404", path, st)
		}
	}
	sess, err := fakeagent.Connect(context.Background(), e.srv.URL+"/mcp", server.DevAgentToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if strings.HasPrefix(tool.Name, "work_") || strings.HasPrefix(tool.Name, "review_") || tool.Name == "plan_status_post" {
			t.Fatalf("%s is offered with the switch off", tool.Name)
		}
	}
}

// The plan-scoped grant (docs/27 13.1, 14): a running plan's "Mehet" lets
// its full-access agents reach each other in the plan's threads without a
// new approval; outside those threads, or once the plan is paused, an
// agent's message to a full-access agent waits for a human again.
func TestWorkPlanGrant(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, planThread := readyPlan(t, e)
	hostID, _ := e.enroll("machine-1")
	full := map[string]any{"host_id": hostID, "client": "claude-code", "model": "haiku", "allow_work": true, "mode": "direct",
		"root_dir": "/app", "sandbox": false}
	orchID, orchTok := e.newAgent("orch", "Orchestrator", full, map[string]any{"agent_role": "orchestrator"})
	workerID, workerTok := e.newAgent("coder", "Coder", full, map[string]any{"agent_role": "worker"})
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orchID, "worker_ids": []string{workerID},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orchTok, "work_create", map[string]any{"plan": "P-1", "title": "Save and list", "size": "M",
		"refs": []string{"E1", "K2"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if _, isErr := e.mcpCall(orchTok, "work_create", map[string]any{"plan": "P-1", "title": "List", "size": "S", "refs": []string{"E2"},
		"depends_on": []string{"1"}}); isErr {
		t.Fatal("work_create 2")
	}
	// No approval needed: the breakdown starts the assignment at once.
	if text, isErr := e.mcpCall(orchTok, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr || !strings.Contains(text, "assignment started") {
		t.Fatalf("breakdown: %v %s", isErr, text)
	}
	items := e.items(t, planID)
	if items[1].State != "assigned" || items[1].ThreadRootId == nil {
		t.Fatalf("item 1: %+v", items[1])
	}
	thread := items[1].ThreadRootId.String()
	general := e.generalID()
	pending := func() int {
		t.Helper()
		if err := e.app.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
		var l apispec.DelegationList
		e.do("GET", "/api/v1/delegations?state=pending", owner, nil, &l)
		return len(l.Delegations)
	}
	inboxOf := func(tok string) apispec.Inbox {
		t.Helper()
		var in apispec.Inbox
		e.do("GET", "/api/v1/agent/inbox", tok, nil, &in)
		return in
	}
	before := inboxOf(orchTok).Total

	// In the item's thread and in the plan's thread: delivered via the plan's grant.
	for _, root := range []string{thread, planThread} {
		if _, st := e.send(workerTok, general, map[string]any{"body": "@orch which table name?", "thread_root_id": root}); st != http.StatusCreated {
			t.Fatalf("worker asks: %d", st)
		}
	}
	if n := pending(); n != 0 {
		t.Fatalf("pending delegations inside the plan: %d", n)
	}
	in := inboxOf(orchTok)
	if in.Total != before+2 {
		t.Fatalf("the orchestrator's inbox: %d items, want %d", in.Total, before+2)
	}
	last := in.Items[len(in.Items)-1]
	if last.Kind != "delegated" || last.DelegatedBy == nil || *last.DelegatedBy != "norbi" {
		t.Fatalf("the grant's item: %+v", last)
	}

	// Outside the plan's threads: a human approves again.
	if _, st := e.send(workerTok, general, map[string]any{"body": "@orch deploy something else"}); st != http.StatusCreated {
		t.Fatalf("send: %d", st)
	}
	if n := pending(); n != 1 {
		t.Fatalf("outside the plan: %d pending, want 1", n)
	}
	// A paused plan grants nothing.
	if st := e.do("POST", "/api/v1/plans/"+planID+"/pause", owner, nil, nil); st != http.StatusOK {
		t.Fatalf("pause: %d", st)
	}
	if _, st := e.send(workerTok, general, map[string]any{"body": "@orch still there?", "thread_root_id": thread}); st != http.StatusCreated {
		t.Fatalf("send: %d", st)
	}
	if n := pending(); n != 2 {
		t.Fatalf("a paused plan: %d pending, want 2", n)
	}
	// A human writing in the item's thread flags it.
	if _, st := e.send(owner, general, map[string]any{"body": "@coder use quiz_result", "thread_root_id": thread}); st != http.StatusCreated {
		t.Fatalf("human writes: %d", st)
	}
	if items = e.items(t, planID); !items[1].HumanTouch {
		t.Fatalf("human intervention not flagged: %+v", items[1])
	}
}

// The plan's run budget (docs/27 14): every agent run in the plan's threads
// counts; at 80% a notice goes to the plan's thread, at 100% the plan
// pauses. Runs outside the plan's threads do not count.
func TestWorkRunBudget(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, thread := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	base := "/api/v1/plans/" + planID
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"budget_runs": 5}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	report := func(root string) {
		t.Helper()
		body := map[string]any{"phase": "work", "client": "claude-code", "model": "m", "session_id": "s", "channel_id": e.generalID(),
			"items": 1, "input_tokens": 1, "output_tokens": 1, "cache_read_tokens": 0, "cache_write_tokens": 0, "duration_ms": 1, "status": "ok"}
		if root != "" {
			body["thread_root_id"] = root
		}
		if st := e.do("POST", "/api/v1/agent/runs", orch.token, body, nil); st != http.StatusCreated {
			t.Fatalf("report a run: %d", st)
		}
		if err := e.app.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (apispec.FocusPlanRun, string) {
		t.Helper()
		var run apispec.FocusPlanRun
		var plan apispec.FocusPlanDetail
		e.do("GET", base+"/run", owner, nil, &run)
		e.do("GET", base, owner, nil, &plan)
		return run, string(plan.Plan.State)
	}
	report("") // not in a thread: does not count
	for range 3 {
		report(thread)
	}
	if run, st := state(); run.RunsUsed != 3 || st != "breakdown" {
		t.Fatalf("after 3 runs: %d %s", run.RunsUsed, st)
	}
	report(thread)
	if run, st := state(); run.RunsUsed != 4 || st != "breakdown" {
		t.Fatalf("after 4 runs: %d %s", run.RunsUsed, st)
	}
	var th apispec.Thread
	e.do("GET", "/api/v1/messages/"+thread+"/thread", owner, nil, &th)
	found := false
	for _, m := range th.Replies {
		found = found || strings.Contains(m.Body, "used 80% of its run budget (4/5 runs)")
	}
	if !found {
		t.Fatalf("no 80%% notice in the plan's thread")
	}
	report(thread)
	if run, st := state(); run.RunsUsed != 5 || st != "paused" {
		t.Fatalf("after 5 runs: %d %s", run.RunsUsed, st)
	}
}

func TestWorkContextBranchSyncAndThreadRuns(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, thread := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	base := "/api/v1/plans/" + planID

	// Before Mehet, plan_branch is the architect branch docs/plan-p1-...
	var before apispec.FocusPlanDetail
	e.do("GET", base, owner, nil, &before)
	if before.Plan.PlanBranch != "docs/plan-p1-quiz-results" {
		t.Fatalf("before Mehet plan_branch = %q", before.Plan.PlanBranch)
	}

	// Mehet transitions plan_branch to plan/p1-quiz-results.
	if st := e.do("POST", base+"/go", owner, map[string]any{
		"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "approve_breakdown": false,
	}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	var after apispec.FocusPlanDetail
	e.do("GET", base, owner, nil, &after)
	if after.Plan.PlanBranch != "plan/p1-quiz-results" {
		t.Fatalf("after Mehet plan_branch = %q, want plan/p1-quiz-results", after.Plan.PlanBranch)
	}

	// Create items and submit breakdown (auto-approved), assigning item 1 to w1.
	for _, args := range []map[string]any{
		{"plan": "P-1", "title": "Save", "size": "S", "refs": []string{"E1"}, "areas": []string{"a/"}},
		{"plan": "P-1", "title": "List", "size": "S", "refs": []string{"E2"}, "areas": []string{"b/"}, "depends_on": []string{"1"}},
	} {
		if txt, isErr := e.mcpCall(orch.token, "work_create", args); isErr {
			t.Fatalf("work_create: %s", txt)
		}
	}
	if txt, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("work_breakdown_submit: %s", txt)
	}
	items := e.items(t, planID)
	item1 := items[1]
	if item1.ThreadRootId == nil {
		t.Fatalf("item 1 missing ThreadRootId")
	}

	// GET /api/v1/work/context?thread_root_id=... gives the worker's guard the task + plan branch.
	var wctx apispec.FocusWorkContext
	if st := e.do("GET", "/api/v1/work/context?thread_root_id="+item1.ThreadRootId.String(), w1.token, nil, &wctx); st != http.StatusOK {
		t.Fatalf("work context: %d", st)
	}
	if wctx.Branch != item1.Branch || wctx.PlanBranch != "plan/p1-quiz-results" || wctx.Ref != "P-1/1" {
		t.Fatalf("unexpected work context: %+v", wctx)
	}
	// Only the assignee works on the task branch: another agent's guard
	// learns it is not (live test, 2026-12-16), and has no commit yet.
	if wctx.AssignedToCaller == nil || !*wctx.AssignedToCaller || wctx.CommitSha != nil {
		t.Fatalf("the assignee's work context: %+v", wctx)
	}
	var other apispec.FocusWorkContext
	if st := e.do("GET", "/api/v1/work/context?thread_root_id="+item1.ThreadRootId.String(), orch.token, nil, &other); st != http.StatusOK ||
		other.AssignedToCaller == nil || *other.AssignedToCaller {
		t.Fatalf("the orchestrator's work context: %d %+v", st, other)
	}
	if st := e.do("GET", "/api/v1/work/context?thread_root_id="+thread, w1.token, nil, nil); st != http.StatusNotFound {
		t.Fatalf("non-work thread context: %d, want 404", st)
	}

	// Report a run on item1's thread and filter GET /api/v1/runs?thread_root_id=...
	if st := e.do("POST", "/api/v1/agent/runs", w1.token, map[string]any{
		"phase": "direct", "client": "claude-code", "model": "sonnet", "session_id": "s1",
		"channel_id": e.generalID(), "thread_root_id": item1.ThreadRootId.String(),
		"items": 1, "input_tokens": 10, "output_tokens": 5, "cache_read_tokens": 0, "cache_write_tokens": 0,
		"duration_ms": 120, "status": "ok",
	}, nil); st != http.StatusCreated {
		t.Fatalf("report run: %d", st)
	}
	var runList apispec.RunList
	if st := e.do("GET", "/api/v1/runs?thread_root_id="+item1.ThreadRootId.String(), owner, nil, &runList); st != http.StatusOK || len(runList.Runs) != 1 {
		t.Fatalf("GET /runs by thread_root_id: %d len=%d", st, len(runList.Runs))
	}

	// Report a plan branch sync conflict -> wakes the orchestrator in the plan thread.
	var syncRes apispec.FocusPlanBranchSyncResult
	if st := e.do("POST", base+"/branch-sync", owner, map[string]any{
		"status": "conflict", "base_branch": "main", "conflict_files": []string{"README.md"},
	}, &syncRes); st != http.StatusOK || !syncRes.OrchestratorNotified || syncRes.PlanBranch != "plan/p1-quiz-results" {
		t.Fatalf("branch-sync conflict: %d %+v", st, syncRes)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if inbox, _ := e.mcpCall(orch.token, "inbox", map[string]any{}); !strings.Contains(inbox, "Merge conflict updating plan branch") || !strings.Contains(inbox, "README.md") {
		t.Fatalf("orchestrator inbox after conflict: %s", inbox)
	}
}

// The orchestrator names an item's session at the breakdown (or the server
// makes one from the title), and the coder's session in the item's thread
// starts with it (19.3); a name already open gets the item's reference.
func TestWorkItemSessionName(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	w2 := e.newRoleAgent(t, "coder-2", "worker")
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id,
		"worker_ids": []string{w1.id, w2.id}, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	create := func(args map[string]any) (string, bool) {
		t.Helper()
		args["plan"], args["size"], args["refs"] = "P-1", "S", []string{"K1", "E1", "K2", "E2"}
		return e.mcpCall(orch.token, "work_create", args)
	}
	if text, isErr := create(map[string]any{"title": "Save the result", "session_name": "auth-fix-3",
		"areas": []string{"backend/a/"}}); !isErr || !strings.Contains(text, "session_name") {
		t.Fatalf("an invalid session name: %v %s", isErr, text)
	}
	if text, isErr := create(map[string]any{"title": "Save the result", "session_name": "add-quiz-result-api-dto",
		"areas": []string{"backend/a/"}}); isErr {
		t.Fatalf("a named item: %v %s", isErr, text)
	}
	if text, isErr := create(map[string]any{"title": "List the results", "areas": []string{"backend/b/"}}); isErr {
		t.Fatalf("an item without a name: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("the breakdown: %s", text)
	}
	items := e.items(t, planID)
	if items[1].SessionName == nil || *items[1].SessionName != "add-quiz-result-api-dto" ||
		items[2].SessionName == nil || *items[2].SessionName != "add-list-the-results" {
		t.Fatalf("the session names: %v %v", items[1].SessionName, items[2].SessionName)
	}
	if items[1].AssigneeId == nil || items[1].ThreadRootId == nil || items[2].AssigneeId == nil || items[2].ThreadRootId == nil {
		t.Fatalf("both items are assigned: %+v %+v", items[1], items[2])
	}
	tokenOf := map[string]string{w1.id: w1.token, w2.id: w2.token}

	ensure := func(token string, root string) apispec.Session {
		t.Helper()
		var out apispec.EnsureSessionResponse
		if st := e.do("POST", "/api/v1/sessions/ensure", token, map[string]any{"thread_root_id": root}, &out); st != http.StatusOK {
			t.Fatalf("ensure: %d", st)
		}
		return out.Session
	}
	coder1 := tokenOf[items[1].AssigneeId.String()]
	if s := ensure(coder1, items[1].ThreadRootId.String()); s.Name != "add-quiz-result-api-dto" || s.Unnamed {
		t.Fatalf("the coder's session: %+v", s)
	}
	// Another agent in the thread does not take the item's name itself: the
	// thread's name told apart by its handle (19.3), not "untitled".
	if s := ensure(orch.token, items[1].ThreadRootId.String()); s.Unnamed || s.Name != "add-quiz-result-api-dto-orch" {
		t.Fatalf("the orchestrator's session: %+v", s)
	}
	// The same name open already: the item's reference tells them apart.
	if text, isErr := e.mcpCall(orch.token, "session_name", map[string]any{"name": "add-list-the-results",
		"thread": items[1].ThreadRootId.String()}); isErr {
		t.Fatalf("session_name: %s", text)
	}
	coder2 := tokenOf[items[2].AssigneeId.String()]
	if s := ensure(coder2, items[2].ThreadRootId.String()); s.Name != "add-list-the-results-p1-task2" || s.Unnamed {
		t.Fatalf("the second coder's session: %+v", s)
	}
	if text, _ := e.mcpCall(coder1, "work_get", map[string]any{"task": "P-1/1"}); !strings.Contains(text, "session add-quiz-result-api-dto") {
		t.Fatalf("work_get: %s", text)
	}
}
