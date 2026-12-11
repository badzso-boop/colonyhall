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

// The Focus plan, part 8 (docs/27 9.1, 4.2): the "Mehet" names two
// reviewers; the worker's submit goes to the first one and wakes it; the
// reviewer reads the item with work_diff and fails it with a blocking
// finding bound to the submitted commit (a stale commit, a fail without a
// blocking finding and the other reviewer are refused); the worker fixes
// and resubmits, and the re-review goes to the same reviewer with the
// earlier findings and the diff between the two commits; when that
// reviewer is deleted, the review moves to the other one, who passes it
// with a suggestion. The round counter and the findings are on the item.
func TestWorkReviewerRole(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	rev := e.newRoleAgent(t, "rev-1", "reviewer")
	rev2 := e.newRoleAgent(t, "rev-2", "reviewer")
	base := "/api/v1/plans/" + planID

	// A reviewer is a reviewer (or general) agent, and no worker of the plan.
	for name, body := range map[string]map[string]any{
		"a worker as reviewer":  {"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "reviewer_ids": []string{w1.id}},
		"an orchestrator role":  {"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "reviewer_ids": []string{orch.id}},
		"an unknown reviewer":   {"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "reviewer_ids": []string{newID()}},
		"the same reviewer x 2": {"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "reviewer_ids": []string{rev.id, rev.id}},
	} {
		if st := e.do("POST", base+"/go", owner, body, nil); st != http.StatusBadRequest {
			t.Fatalf("%s: %d, want 400", name, st)
		}
	}
	var run apispec.FocusPlanRun
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"reviewer_ids": []string{rev.id, rev2.id}, "approve_breakdown": false}, &run); st != http.StatusCreated ||
		len(run.ReviewerIds) != 2 || run.ReviewerIds[0].String() != rev.id {
		t.Fatalf("Mehet: %d %+v", st, run)
	}
	for _, args := range []map[string]any{
		{"title": "Save the result", "size": "S", "refs": []string{"K1", "E1"}, "areas": []string{"backend/quiz/"}},
		{"title": "List the results", "size": "S", "refs": []string{"K2", "E2"}, "areas": []string{"backend/list/"}, "depends_on": []string{"1"}},
	} {
		args["plan"] = "P-1"
		if text, isErr := e.mcpCall(orch.token, "work_create", args); isErr {
			t.Fatalf("work_create: %s", text)
		}
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	items := e.items(t, planID)
	item1 := items[1].Id.String()
	if items[1].State != "assigned" {
		t.Fatalf("item 1: %+v", items[1])
	}

	// The submit goes to the first reviewer and wakes it in the item's thread.
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	if text, isErr := e.mcpCall(rev.token, "work_diff", map[string]any{"task": "P-1/1"}); !isErr {
		t.Fatalf("work_diff before a submit: %s", text)
	}
	checklist := []map[string]any{{"item": "tests", "status": "ok"}}
	submit := map[string]any{"task": "P-1/1", "summary": "Saved the result in quiz_result.", "checklist": checklist,
		"commit": "abc1234def", "test_run": e.passedRun(t, w1.token, item1)}
	if text, isErr := e.mcpCall(w1.token, "work_submit", submit); isErr {
		t.Fatalf("work_submit: %s", text)
	}
	items = e.items(t, planID)
	if items[1].State != "review" || items[1].ReviewerId == nil || items[1].ReviewerId.String() != rev.id || items[1].ReviewCommit != "" {
		t.Fatalf("after the submit: %+v", items[1])
	}
	if inbox, _ := e.mcpCall(rev.token, "inbox", map[string]any{}); !strings.Contains(inbox, "P-1/1 is waiting for your review") ||
		!strings.Contains(inbox, "abc1234def") {
		t.Fatalf("the reviewer's inbox: %s", inbox)
	}
	if inbox, _ := e.mcpCall(rev2.token, "inbox", map[string]any{}); strings.Contains(inbox, "P-1/1") {
		t.Fatalf("the other reviewer was woken too: %s", inbox)
	}
	for _, a := range e.attention(t) {
		if a == "work_review P-1/1" {
			t.Fatal("a human review card while the plan's reviewer has the item")
		}
	}

	// work_diff: the task, the cited blocks, the summary, the test run and the git commands.
	brief, isErr := e.mcpCall(rev.token, "work_diff", map[string]any{"task": "P-1/1"})
	for _, want := range []string{"git fetch origin colony/coder-1/p1-1-save-the-result", "git diff origin/main...abc1234def",
		"The result is saved.", "Saved the result in quiz_result.", "Local test run", "Areas (the diff must stay inside): backend/quiz/"} {
		if isErr || !strings.Contains(brief, want) {
			t.Fatalf("work_diff misses %q: %v %s", want, isErr, brief)
		}
	}

	// review_fail: bound to the commit, with a blocking finding, by the item's reviewer.
	finding := []map[string]any{{"file": "backend/quiz/save.go", "line": 12, "severity": "blocking",
		"reason": "the error of Save is dropped", "ref": "errors_logging"}}
	if st := e.do("POST", "/api/v1/work/"+item1+"/review", w1.token, map[string]any{"pass": false, "commit": "abc1234",
		"findings": finding}, nil); st != http.StatusForbidden {
		t.Fatalf("the worker reviewing itself: %d, want 403", st)
	}
	if text, isErr := e.mcpCall(rev.token, "review_fail", map[string]any{"task": "P-1/1", "commit": "fff9999", "findings": finding}); !isErr ||
		!strings.Contains(text, "newer commit") {
		t.Fatalf("a stale commit: %v %s", isErr, text)
	}
	if text, isErr := e.mcpCall(rev.token, "review_fail", map[string]any{"task": "P-1/1", "commit": "abc1234",
		"findings": []map[string]any{{"severity": "suggested", "reason": "name it saveResult"}}}); !isErr {
		t.Fatalf("a fail without a blocking finding: %s", text)
	}
	if text, isErr := e.mcpCall(rev2.token, "review_fail", map[string]any{"task": "P-1/1", "commit": "abc1234", "findings": finding}); !isErr ||
		!strings.Contains(text, "another reviewer") {
		t.Fatalf("the other reviewer: %v %s", isErr, text)
	}
	if text, isErr := e.mcpCall(rev.token, "review_fail", map[string]any{"task": "P-1/1", "commit": "abc1234", "findings": finding}); isErr ||
		!strings.Contains(text, "fix round 1") {
		t.Fatalf("review_fail: %v %s", isErr, text)
	}
	items = e.items(t, planID)
	if items[1].State != "fix" || items[1].Rounds != 1 || items[1].ReviewCommit != "abc1234def" || len(items[1].Findings) != 1 ||
		items[1].Findings[0].Reason != "the error of Save is dropped" {
		t.Fatalf("after the fail: %+v", items[1])
	}
	// The reviewer's findings reach the worker through the plan's grant.
	if inbox, _ := e.mcpCall(w1.token, "inbox", map[string]any{}); !strings.Contains(inbox, "needs fixes (round 1)") ||
		!strings.Contains(inbox, "backend/quiz/save.go:12 the error of Save is dropped") {
		t.Fatalf("the worker's inbox: %s", inbox)
	}

	// The fix: the re-review goes to the same reviewer, with the earlier
	// findings and the diff between the two commits.
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("restart: %s", text)
	}
	submit["commit"], submit["test_run"] = "bcd2345", e.passedRun(t, w1.token, item1)
	if text, isErr := e.mcpCall(w1.token, "work_submit", submit); isErr {
		t.Fatalf("resubmit: %s", text)
	}
	if inbox, _ := e.mcpCall(rev.token, "inbox", map[string]any{}); !strings.Contains(inbox, "re-review (review 2") {
		t.Fatalf("the re-review request: %s", inbox)
	}
	brief, _ = e.mcpCall(rev.token, "work_diff", map[string]any{"task": "P-1/1"})
	if !strings.Contains(brief, "git diff abc1234def bcd2345") || !strings.Contains(brief, "Findings of the review of abc1234def") ||
		!strings.Contains(brief, "the error of Save is dropped") {
		t.Fatalf("the re-review brief: %s", brief)
	}

	// The reviewer is deleted: the review moves to the other one.
	if st := e.do("DELETE", "/api/v1/agents/"+rev.id, owner, nil, nil); st/100 != 2 {
		t.Fatalf("delete the reviewer: %d", st)
	}
	items = e.items(t, planID)
	if items[1].ReviewerId == nil || items[1].ReviewerId.String() != rev2.id {
		t.Fatalf("the review did not move: %+v", items[1].ReviewerId)
	}
	if inbox, _ := e.mcpCall(rev2.token, "inbox", map[string]any{}); !strings.Contains(inbox, "P-1/1 is waiting for your re-review") {
		t.Fatalf("the second reviewer's inbox: %s", inbox)
	}
	if text, isErr := e.mcpCall(rev2.token, "review_pass", map[string]any{"task": "P-1/1", "commit": "abc1234def"}); !isErr {
		t.Fatalf("a pass of the old commit: %s", text)
	}
	if text, isErr := e.mcpCall(rev2.token, "review_pass", map[string]any{"task": "P-1/1", "commit": "bcd2345", "notes": "Fixed.",
		"suggestions": []map[string]any{{"file": "backend/quiz/save.go", "reason": "a shorter name"}}}); isErr ||
		!strings.Contains(text, "waits for integration") {
		t.Fatalf("review_pass: %v %s", isErr, text)
	}
	items = e.items(t, planID)
	if items[1].State != "integration" || items[1].Rounds != 1 || items[1].ReviewCommit != "bcd2345" ||
		len(items[1].Findings) != 1 || items[1].Findings[0].Severity != "suggested" {
		t.Fatalf("after the pass: %+v", items[1])
	}

	// The log keeps both reviews with their commits.
	var log apispec.FocusWorkItemEventList
	e.do("GET", "/api/v1/work/"+item1+"/events", owner, nil, &log)
	var reviews []string
	for _, ev := range log.Events {
		if ev.Kind == "state" && ev.FromState == "review" {
			reviews = append(reviews, ev.ToState+"@"+ev.Details["commit"].(string))
		}
	}
	if got := strings.Join(reviews, ","); got != "fix@abc1234def,integration@bcd2345" {
		t.Fatalf("the reviews in the log: %s", got)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Without reviewers in the "Mehet" a human reviews, as in F2; a reviewer
// agent may not review an item that went to nobody in particular unless it
// has the reviewer role, and a human's review needs no commit.
func TestWorkReviewWithoutReviewers(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "All of it", "size": "S",
		"refs": []string{"K1", "K2", "E1", "E2"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	item := e.items(t, planID)[1].Id.String()
	e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"})
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{"task": "P-1/1", "summary": "Done.",
		"checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "commit": "abc1234", "test_run": e.passedRun(t, w1.token, item)}); isErr {
		t.Fatalf("work_submit: %s", text)
	}
	if it := e.items(t, planID)[1]; it.ReviewerId != nil {
		t.Fatalf("a reviewer without reviewers: %+v", it.ReviewerId)
	}
	if att := e.attention(t); len(att) == 0 || att[0] != "work_review P-1/1" {
		t.Fatalf("attention: %v", att)
	}
	var it apispec.FocusWorkItem
	if st := e.do("POST", "/api/v1/work/"+item+"/review", owner, map[string]any{"pass": true, "commit": "1111111"}, nil); st != http.StatusConflict {
		t.Fatalf("a human's review of another commit: %d, want 409", st)
	}
	if st := e.do("POST", "/api/v1/work/"+item+"/review", owner, map[string]any{"pass": true, "findings": []map[string]any{
		{"severity": "blocking", "reason": "x"}}}, nil); st != http.StatusBadRequest {
		t.Fatalf("a pass with a blocking finding: %d, want 400", st)
	}
	if st := e.do("POST", "/api/v1/work/"+item+"/review", owner, map[string]any{"pass": true}, &it); st != http.StatusOK ||
		it.State != "integration" || it.ReviewCommit != "abc1234" {
		t.Fatalf("a human's pass: %d %+v", st, it)
	}
}
