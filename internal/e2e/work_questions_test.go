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

// The Focus plan, part 7 (docs/27 7.4): a worker's question to humans goes
// to the plan's orchestrator; the orchestrator answers only from the plan,
// with a checked verbatim quote; a question the plan does not answer is
// escalated to a human with options; a repeated question is merged and the
// human's one answer reaches both workers; an unanswered question goes to
// humans after the orchestrator's timeout. The item's open_questions
// follows all of it.
func TestWorkQuestionRouting(t *testing.T) {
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
	for _, args := range []map[string]any{
		{"plan": "P-1", "title": "Save", "size": "S", "refs": []string{"E1"}, "areas": []string{"save.go"}},
		{"plan": "P-1", "title": "List", "size": "S", "refs": []string{"E2"}, "areas": []string{"list.go"}},
	} {
		if text, isErr := e.mcpCall(orch.token, "work_create", args); isErr {
			t.Fatalf("work_create: %s", text)
		}
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	items := e.items(t, planID)
	if items[1].ThreadRootId == nil || items[2].ThreadRootId == nil {
		t.Fatalf("items not assigned: %+v", items)
	}
	byAssignee := map[string]string{}
	for _, it := range items {
		byAssignee[it.AssigneeId.String()] = it.ThreadRootId.String()
	}
	thread1, thread2 := byAssignee[w1.id], byAssignee[w2.id]
	number := func(w string) int {
		for n, it := range e.items(t, planID) {
			if it.AssigneeId.String() == w {
				return n
			}
		}
		return 0
	}
	n1, n2 := number(w1.id), number(w2.id)
	ask := func(tok, thread, text string) string {
		t.Helper()
		out, isErr := e.mcpCall(tok, "ask", map[string]any{"question": text, "thread": thread})
		if isErr || !strings.HasPrefix(out, "Q-") {
			t.Fatalf("ask: %v %s", isErr, out)
		}
		return out
	}
	get := func(ref string) apispec.Question {
		t.Helper()
		if err := e.app.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
		var l apispec.QuestionList
		e.do("GET", "/api/v1/questions", owner, nil, &l)
		for _, q := range l.Questions {
			if q.FormattedNumber == ref {
				return q
			}
		}
		t.Fatalf("no %s", ref)
		return apispec.Question{}
	}

	// 1. To humans -> to the orchestrator, with the plan and the item.
	q1 := ask(w1.token, thread1, "Which table do I save the result in?")
	got := get(q1)
	if got.ToHuman || got.ToActorId == nil || got.ToActorId.String() != orch.id || got.PlanId == nil || got.PlanId.String() != planID ||
		got.WorkItemId == nil || got.Routed == nil || !*got.Routed {
		t.Fatalf("routed question: %+v", got)
	}
	if it := e.items(t, planID)[n1]; it.OpenQuestions != 1 {
		t.Fatalf("open questions after asking: %d", it.OpenQuestions)
	}
	if inbox, _ := e.mcpCall(orch.token, "inbox", map[string]any{}); !strings.Contains(inbox, q1) {
		t.Fatalf("the orchestrator was not woken: %s", inbox)
	}

	// 2. No ref, a wrong quote, a superseded or missing block: refused.
	if text, isErr := e.mcpCall(orch.token, "answer", map[string]any{"question": q1, "answer": "quiz_result"}); !isErr || !strings.Contains(text, "needs refs") {
		t.Fatalf("an answer without refs: %v %s", isErr, text)
	}
	if text, isErr := e.mcpCall(orch.token, "answer", map[string]any{"question": q1, "answer": "quiz_result",
		"refs": []map[string]any{{"block": "K1", "quote": "The result is deleted."}}}); !isErr || !strings.Contains(text, "not verbatim") {
		t.Fatalf("a wrong quote: %v %s", isErr, text)
	}
	if text, isErr := e.mcpCall(orch.token, "answer", map[string]any{"question": q1, "answer": "quiz_result",
		"refs": []map[string]any{{"block": "K9", "quote": "The result is saved."}}}); !isErr || !strings.Contains(text, "no such block") {
		t.Fatalf("a missing block: %v %s", isErr, text)
	}
	// A worker may not answer its own routed question.
	if _, isErr := e.mcpCall(w2.token, "answer", map[string]any{"question": q1, "answer": "x"}); !isErr {
		t.Fatal("another worker answered")
	}
	text, isErr := e.mcpCall(orch.token, "answer", map[string]any{"question": q1, "answer": "Save it as K1 says.",
		"refs": []map[string]any{{"block": "K1", "quote": "The   result is\nsaved."}}})
	if isErr {
		t.Fatalf("an answer from the plan: %s", text)
	}
	got = get(q1)
	if got.State != apispec.QuestionStateAnswered || got.FromPlan == nil || !*got.FromPlan || got.Refs == nil || len(*got.Refs) != 1 ||
		(*got.Refs)[0].Number == nil || (*got.Refs)[0].Block == "K1" {
		t.Fatalf("answered from the plan: %+v", got)
	}
	if it := e.items(t, planID)[n1]; it.OpenQuestions != 0 {
		t.Fatalf("open questions after the answer: %d", it.OpenQuestions)
	}

	// 3. The plan does not answer: escalate with options; a repeat is merged.
	q2 := ask(w2.token, thread2, "Paginate the list by 20 or 50?")
	q3 := ask(w1.token, thread1, "Page size of the list: 20 or 50?")
	if text, isErr := e.mcpCall(orch.token, "question_merge", map[string]any{"question": q3, "into": q2}); isErr {
		t.Fatalf("merge: %s", text)
	}
	if got = get(q3); got.State != apispec.QuestionStateMerged || got.MergedInto == nil {
		t.Fatalf("merged: %+v", got)
	}
	if text, isErr := e.mcpCall(orch.token, "question_escalate", map[string]any{"question": q2, "summary": "Page size is not in the plan; P-1/1 and P-1/2 wait.",
		"options": []string{"20", "50"}, "default": "20"}); isErr {
		t.Fatalf("escalate: %s", text)
	}
	got = get(q2)
	if got.State != apispec.QuestionStateEscalated || !got.ToHuman || got.EscalationNote == nil || len(got.Options) != 2 ||
		got.DefaultOption == nil || *got.DefaultOption != "20" {
		t.Fatalf("escalated: %+v", got)
	}
	// The orchestrator may not answer it any more; a human does.
	if _, isErr := e.mcpCall(orch.token, "answer", map[string]any{"question": q2, "answer": "20"}); !isErr {
		t.Fatal("the orchestrator answered an escalated question")
	}
	if st := e.do("POST", "/api/v1/questions/"+got.Id.String()+"/answer", owner, map[string]any{"answer": "50"}, nil); st != http.StatusOK {
		t.Fatalf("the human's answer: %d", st)
	}
	if got = get(q3); got.State != apispec.QuestionStateAnswered || got.Answer == nil || *got.Answer != "50" {
		t.Fatalf("the merged question did not get the answer: %+v", got)
	}
	items = e.items(t, planID)
	if items[n1].OpenQuestions != 0 || items[n2].OpenQuestions != 0 {
		t.Fatalf("open questions after the merged answer: %d %d", items[n1].OpenQuestions, items[n2].OpenQuestions)
	}

	// 4. The orchestrator does not answer in 15 minutes: to humans.
	q4 := ask(w2.token, thread2, "Sort the list by date?")
	e.clock.Advance(14 * time.Minute)
	if _, err := e.app.Question.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got = get(q4); got.State != apispec.QuestionStateOpen {
		t.Fatalf("escalated too early: %+v", got)
	}
	e.clock.Advance(2 * time.Minute)
	if _, err := e.app.Question.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got = get(q4); got.State != apispec.QuestionStateEscalated || !got.ToHuman || got.EscalationNote == nil ||
		!strings.Contains(*got.EscalationNote, "did not answer") {
		t.Fatalf("timeout escalation: %+v", got)
	}
	// The workspace sets its own timeout (13.15): 40 minutes, past the
	// 30 minutes of an agent's question; not before.
	var set apispec.FocusBudgetSettings
	if st := e.do("PATCH", "/api/v1/focus/budget/settings", owner, map[string]any{"supervisor": map[string]any{"question_timeout_min": 40}},
		&set); st != http.StatusOK || set.Supervisor.QuestionTimeoutMin != 40 || set.Supervisor.StallAfterSMin != 180 {
		t.Fatalf("the timeout setting: %d %+v", st, set.Supervisor)
	}
	if st := e.do("PATCH", "/api/v1/focus/budget/settings", owner, map[string]any{"supervisor": map[string]any{"question_timeout_min": 2}},
		nil); st != http.StatusBadRequest {
		t.Fatalf("a timeout under 5 minutes: %d, want 400", st)
	}
	q4b := ask(w1.token, thread1, "Sort the list by name?")
	for _, step := range []time.Duration{16 * time.Minute, 16 * time.Minute} {
		e.clock.Advance(step)
		if _, err := e.app.Question.RunDue(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got = get(q4b); got.State != apispec.QuestionStateOpen {
			t.Fatalf("escalated before the workspace's timeout: %+v", got)
		}
	}
	e.clock.Advance(9 * time.Minute)
	if _, err := e.app.Question.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got = get(q4b); got.State != apispec.QuestionStateEscalated || got.EscalationNote == nil ||
		!strings.Contains(*got.EscalationNote, "within 40 minutes") {
		t.Fatalf("the workspace's timeout: %+v", got)
	}

	// 5. Outside the plan's threads a worker's question still goes to humans.
	out, isErr := e.mcpCall(w1.token, "ask", map[string]any{"question": "Lunch?", "channel": "#general"})
	if isErr {
		t.Fatalf("ask outside: %s", out)
	}
	// Without a thread the worker's only item is the route: w1 has one.
	if got = get(out); got.PlanId == nil {
		t.Fatalf("a worker with one open item asks without a thread: %+v", got)
	}

	// A wrong quote over REST is the client's error, not the server's.
	if st := e.do("POST", "/api/v1/questions/"+q4+"/answer", owner, map[string]any{"answer": "Yes.",
		"refs": []map[string]any{{"block": "K1", "quote": "not a sentence of the plan"}}}, nil); st != http.StatusBadRequest {
		t.Fatalf("an answer with a wrong quote: %d", st)
	}

	// 6. Part 7b: the plan's Questions tab, the daily digest and the
	// "wrong" mark (7.4/8, 12.3, 12.4/9).
	var byPlan apispec.QuestionList
	if st := e.do("GET", "/api/v1/questions?plan_id="+planID, owner, nil, &byPlan); st != http.StatusOK || len(byPlan.Questions) < 4 {
		t.Fatalf("questions of the plan: %d %d", st, len(byPlan.Questions))
	}
	for _, q := range byPlan.Questions {
		if q.PlanId == nil || q.PlanId.String() != planID {
			t.Fatalf("another plan's question in the list: %+v", q)
		}
	}
	if st := e.do("GET", "/api/v1/questions?plan_id=nope", owner, nil, nil); st != http.StatusBadRequest {
		t.Fatalf("a bad plan_id: %d", st)
	}
	digest := func() *apispec.FocusAttentionItem {
		t.Helper()
		var att apispec.FocusAttentionList
		if st := e.do("GET", "/api/v1/focus/attention", owner, nil, &att); st != http.StatusOK {
			t.Fatalf("attention: %d", st)
		}
		for i, it := range att.Items {
			if it.Kind == apispec.QuestionDigest {
				return &att.Items[i]
			}
		}
		return nil
	}
	a1 := get(q1)
	d := digest()
	if d == nil || d.Priority != 9 || d.WaitingCount == nil || *d.WaitingCount != 1 || d.QuestionIds == nil ||
		len(*d.QuestionIds) != 1 || (*d.QuestionIds)[0] != a1.Id {
		t.Fatalf("the daily digest: %+v", d)
	}
	flag := func(tok, ref string, body any) int {
		t.Helper()
		return e.do("POST", "/api/v1/questions/"+ref+"/flag", tok, body, nil)
	}
	if st := flag(orch.token, q1, map[string]any{}); st != http.StatusForbidden {
		t.Fatalf("an agent marked an answer wrong: %d", st)
	}
	if st := flag(owner, q2, map[string]any{}); st != http.StatusConflict {
		t.Fatalf("a human's answer marked wrong: %d", st)
	}
	if st := flag(owner, q1, map[string]any{"note": "K1 is about the cache, not the table."}); st != http.StatusOK {
		t.Fatalf("mark wrong: %d", st)
	}
	if got = get(q1); got.FlaggedAt == nil || got.FlaggedByHandle == nil || got.FlagNote == nil || !strings.Contains(*got.FlagNote, "cache") {
		t.Fatalf("flagged: %+v", got)
	}
	if st := flag(owner, q1, nil); st != http.StatusConflict {
		t.Fatalf("marked wrong twice: %d", st)
	}
	if inbox, _ := e.mcpCall(orch.token, "inbox", map[string]any{}); !strings.Contains(inbox, "marked the answer to "+q1+" wrong") {
		t.Fatalf("the orchestrator did not get the mark: %s", inbox)
	}
	if d := digest(); d != nil {
		t.Fatalf("the digest after the mark: %+v", d)
	}
}
