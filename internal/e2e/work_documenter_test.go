// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// The Focus plan, part 17 (docs/27 9.5): the "Mehet" names a documenter;
// the breakdown is refused while a code item has no documentation item
// depending on it, and a documentation item without a documenter is
// refused. The code item's worker must give a documentation impact line;
// the documentation item goes to the documenter only after the code is
// integrated, its frame carries the integrated item, its impact line and
// the Documentation rules; it needs no test run, its declared files must be
// documentation paths, its deviations reach the orchestrator; a reviewer
// passes it, and the integration refuses a pull request that touches code
// before it merges the documentation-only one.
func TestWorkDocumenter(t *testing.T) {
	fw := newFakeWriter()
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitWriter = fw })
	owner := server.DevAdminToken
	ctx := context.Background()
	var pr apispec.Project
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app",
		"repos": []map[string]any{{"url": "https://git.example.com/acme/quiz-app", "provider": "gitea"}}}, &pr); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	rules := map[string]any{"base_version": 0, "sections": []map[string]any{
		{"key": "documentation", "title": "Documentation", "body": "- `docs/`: the guides\n- `README.md`: the overview\n- `CHANGELOG.md`: every user-facing change"},
	}}
	if st := e.do("POST", "/api/v1/projects/"+pr.Id.String()+"/rules", owner, rules, nil); st != http.StatusCreated {
		t.Fatalf("rules: %d", st)
	}
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	doc := e.newRoleAgent(t, "doc-1", "documenter")
	rev := e.newRoleAgent(t, "rev-1", "reviewer")
	base := "/api/v1/plans/" + planID

	// The documenter is a documenter (or general) agent, and no worker.
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"documenter_id": w1.id}, nil); st != http.StatusBadRequest {
		t.Fatalf("a worker as documenter: %d, want 400", st)
	}
	var run apispec.FocusPlanRun
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"reviewer_ids": []string{rev.id}, "documenter_id": doc.id, "approve_breakdown": false}, &run); st != http.StatusCreated ||
		run.DocumenterId == nil || run.DocumenterId.String() != doc.id {
		t.Fatalf("Mehet: %d %+v", st, run)
	}
	for _, args := range []map[string]any{
		{"title": "Save the result", "size": "S", "refs": []string{"K1", "E1"}, "areas": []string{"backend/quiz/"}},
		{"title": "List the results", "size": "S", "refs": []string{"K2", "E2"}, "areas": []string{"backend/list/"}},
	} {
		args["plan"], args["project"] = "P-1", "quiz-app"
		if text, isErr := e.mcpCall(orch.token, "work_create", args); isErr {
			t.Fatalf("work_create: %s", text)
		}
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); !isErr ||
		!strings.Contains(text, "docs_uncovered") && !strings.Contains(text, "no documentation item depends on it") {
		t.Fatalf("a breakdown without documentation: %v %s", isErr, text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "project": "quiz-app", "kind": "docs",
		"title": "Document the results", "size": "S", "refs": []string{"K1", "K2"}, "areas": []string{"docs/"}, "depends_on": []string{"1", "2"}}); isErr {
		t.Fatalf("the documentation item: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("the breakdown with documentation: %s", text)
	}
	items := e.items(t, planID)
	if *items[3].Kind != "docs" || !items[3].SkipTest || items[3].State != "new" || items[1].State != "assigned" {
		t.Fatalf("items: %+v %+v", items[1], items[3])
	}

	// The worker's submit needs a documentation impact line.
	integrate := func() {
		t.Helper()
		if _, err := e.app.Work.IntegrateDue(ctx, t.Logf); err != nil {
			t.Fatal(err)
		}
	}
	codeItem := func(n int, ref, sha string) {
		t.Helper()
		id := items[n].Id.String()
		if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": ref}); isErr {
			t.Fatalf("work_start %s: %s", ref, text)
		}
		cur := e.items(t, planID)[n]
		fw.push(cur.Branch, sha)
		submit := map[string]any{"task": ref, "summary": "Did " + ref + ".", "checklist": []map[string]any{{"item": "tests", "status": "ok"}},
			"commit": sha, "test_run": e.passedRun(t, w1.token, id)}
		if text, isErr := e.mcpCall(w1.token, "work_submit", submit); !isErr || !strings.Contains(text, "doc_impact") {
			t.Fatalf("a submit without doc_impact: %v %s", isErr, text)
		}
		submit["doc_impact"] = "users see their " + ref + " results on the results page"
		if text, isErr := e.mcpCall(w1.token, "work_submit", submit); isErr {
			t.Fatalf("work_submit %s: %s", ref, text)
		}
		if text, isErr := e.mcpCall(rev.token, "review_pass", map[string]any{"task": ref, "commit": sha}); isErr {
			t.Fatalf("review_pass %s: %s", ref, text)
		}
		integrate() // the pull request
		integrate() // no checks: merged
		if got := e.items(t, planID)[n]; got.State != "integrated" || got.DocImpact == nil {
			t.Fatalf("%s integrated: %+v", ref, got)
		}
	}
	codeItem(1, "P-1/1", "aaa1111aaa")
	if got := e.items(t, planID)[3]; got.State != "new" {
		t.Fatalf("the documentation item waits for both code items: %+v", got)
	}
	codeItem(2, "P-1/2", "bbb2222bbb")

	// The documentation item goes to the documenter with what to document.
	items = e.items(t, planID)
	if items[3].State != "assigned" || items[3].AssigneeId == nil || items[3].AssigneeId.String() != doc.id {
		t.Fatalf("the documentation item: %+v", items[3])
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	inbox, _ := e.mcpCall(doc.token, "inbox", map[string]any{})
	for _, want := range []string{"Integrated work to document", "users see their P-1/1 results", "pulls/1", "docs/, README.md, CHANGELOG.md"} {
		if !strings.Contains(inbox, want) {
			t.Fatalf("the documenter's frame lacks %q: %s", want, inbox)
		}
	}
	if text, isErr := e.mcpCall(doc.token, "work_start", map[string]any{"task": "P-1/3"}); isErr {
		t.Fatalf("documenter work_start: %s", text)
	}
	fw.push(items[3].Branch, "ccc3333ccc")
	submit := map[string]any{"task": "P-1/3", "summary": "Documented the results page.", "checklist": []map[string]any{{"item": "docs", "status": "ok"}},
		"commit": "ccc3333ccc", "files": []string{"docs/results.md", "backend/quiz/save.go"}}
	if text, isErr := e.mcpCall(doc.token, "work_submit", submit); !isErr || !strings.Contains(text, "backend/quiz/save.go") {
		t.Fatalf("a documentation submit touching code: %v %s", isErr, text)
	}
	submit["files"] = []string{"docs/results.md", "CHANGELOG.md"}
	submit["deviations"] = []string{"K2 lists only the last 10 results, the plan says all"}
	if text, isErr := e.mcpCall(doc.token, "work_submit", submit); isErr {
		t.Fatalf("the documentation submit (no test run needed): %s", text)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if inbox, _ := e.mcpCall(orch.token, "inbox", map[string]any{}); !strings.Contains(inbox, "deviates from the plan") ||
		!strings.Contains(inbox, "only the last 10 results") {
		t.Fatalf("the deviations reach the orchestrator: %s", inbox)
	}

	// Reviewed like code; the integration checks the pull request's files.
	if text, isErr := e.mcpCall(rev.token, "review_pass", map[string]any{"task": "P-1/3", "commit": "ccc3333ccc"}); isErr {
		t.Fatalf("review of the documentation: %s", text)
	}
	if got := e.items(t, planID)[3]; got.State != "integration" {
		t.Fatalf("no test step for documentation: %+v", got)
	}
	integrate() // the pull request (number 3)
	fw.files[3] = []string{"docs/results.md", "backend/quiz/save.go"}
	integrate()
	if got := e.items(t, planID)[3]; got.State != "fix" || !strings.Contains(got.Findings[0].Reason, "backend/quiz/save.go") || len(fw.merged) != 2 {
		t.Fatalf("a pull request touching code: %+v merged=%v", got, fw.merged)
	}
	if text, isErr := e.mcpCall(doc.token, "work_start", map[string]any{"task": "P-1/3"}); isErr {
		t.Fatalf("documenter restart: %s", text)
	}
	fw.push(items[3].Branch, "ddd4444ddd")
	fw.files[3] = []string{"docs/results.md", "CHANGELOG.md"}
	submit["commit"], submit["deviations"] = "ddd4444ddd", nil
	if text, isErr := e.mcpCall(doc.token, "work_submit", submit); isErr {
		t.Fatalf("resubmit: %s", text)
	}
	if text, isErr := e.mcpCall(rev.token, "review_pass", map[string]any{"task": "P-1/3", "commit": "ddd4444ddd"}); isErr {
		t.Fatalf("re-review: %s", text)
	}
	integrate()
	if got := e.items(t, planID)[3]; got.State != "integrated" || fw.merged[3] != "ddd4444ddd" {
		t.Fatalf("the documentation merged: %+v merged=%v", got, fw.merged)
	}
	if att := e.attention(t); !slices.Contains(att, "work_final_pr") {
		t.Fatalf("the final pull request after the documentation: %v", att)
	}
}

// Without a documenter a documentation item is refused, and a worker's
// submit needs no documentation impact line.
func TestWorkWithoutDocumenter(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "kind": "docs", "title": "Docs", "size": "S",
		"refs": []string{"K1"}}); !isErr || !strings.Contains(text, "no documenter") {
		t.Fatalf("a documentation item without a documenter: %v %s", isErr, text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	it := e.items(t, planID)[1]
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{"task": "P-1/1", "summary": "Done.",
		"checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "commit": "abc1234",
		"test_run": e.passedRun(t, w1.token, it.Id.String())}); isErr {
		t.Fatalf("a submit without doc_impact: %s", text)
	}
}
