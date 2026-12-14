// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/modules/git/provider"
	"colonyhall/internal/server"
)

const saveBru = `meta {
  name: Save a result
  type: http
  seq: 1
}

post {
  url: {{baseUrl}}/api/results
  body: json
  auth: none
}

body:json {
  {"score": 7}
}

assert {
  res.status: eq 201
}
`

// The Focus plan, part 12c (docs/27 10.2, 17/8): the API panel reads the
// plan's Bruno collection and CLI scenarios with the server's git token
// (the default branch until the plan branch is pushed); a human's edit of
// a request is committed on the server's own branch with a pull request to
// the plan branch (an agent cannot, a stale blob is refused, a second edit
// goes on top of the open one); the loop merges it once the checks pass,
// reports a failure once, and refuses a pull request that changes more
// than the collection.
func TestWorkAPIPanel(t *testing.T) {
	fw := newFakeWriter()
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitWriter = fw })
	owner := server.DevAdminToken
	ctx := context.Background()
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app",
		"repos": []map[string]any{{"url": "https://git.example.com/acme/quiz-app", "provider": "gitea"}}}, nil); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	base := "/api/v1/plans/" + planID
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "project": "quiz-app", "title": "Save the result",
		"size": "S", "refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	var plan apispec.FocusPlanDetail
	if st := e.do("GET", base, owner, nil, &plan); st != http.StatusOK || plan.Plan.PlanBranch == "" {
		t.Fatalf("plan: %d %+v", st, plan.Plan)
	}
	pb := plan.Plan.PlanBranch
	fw.mu.Lock()
	fw.tree["main"] = map[string]string{"bruno/ping.bru": "get {\n  url: /ping\n}\n"}
	fw.mu.Unlock()

	var col apispec.FocusApiCollection
	if st := e.do("GET", base+"/api/collection", owner, nil, &col); st != http.StatusOK || col.Ref != "main" || len(col.Requests) != 1 {
		t.Fatalf("before the plan branch: %d %+v", st, col)
	}
	fw.mu.Lock()
	fw.branches[pb] = "p1an000aaa"
	fw.tree[pb] = map[string]string{
		"bruno/collection.bru":           "meta {\n  name: quiz\n}\n",
		"bruno/results/save.bru":         saveBru,
		"bruno/results/list.bru":         "meta {\n  name: List\n  seq: 2\n}\n\nget {\n  url: {{baseUrl}}/api/results\n  body: none\n}\n",
		"bruno/environments/preview.bru": "vars {\n  baseUrl: http://localhost:8080\n}\n\nvars:secret [\n  token\n]\n",
		"tests/cli/quiz.yaml":            "name: quiz CLI\nsteps:\n  - name: help\n    run: quiz --help\n    expect: Usage\n",
		"tests/cli/README.md":            "not a scenario",
		"main.go":                        "package main\n",
	}
	fw.mu.Unlock()
	if st := e.do("GET", base+"/api/collection", owner, nil, &col); st != http.StatusOK || col.Ref != pb ||
		strings.Join(col.Requests, ",") != "bruno/results/list.bru,bruno/results/save.bru" || len(col.Environments) != 1 ||
		col.Environments[0].Name != "preview" || col.Environments[0].Secrets[0] != "token" || len(col.Scenarios) != 1 || col.PullUrl != nil {
		t.Fatalf("the collection: %d %+v", st, col)
	}

	read := func(p string) apispec.FocusApiRequest {
		t.Helper()
		var req apispec.FocusApiRequest
		if st := e.do("GET", base+"/api/request?path="+url.QueryEscape(p), owner, nil, &req); st != http.StatusOK {
			t.Fatalf("read %s: %d", p, st)
		}
		return req
	}
	req := read("bruno/results/save.bru")
	if req.Method != "post" || req.Url != "{{baseUrl}}/api/results" || req.BodyMode != "json" || req.Name != "Save a result" || len(req.Asserts) != 1 {
		t.Fatalf("the request: %+v", req)
	}
	for p, want := range map[string]int{"../main.go": http.StatusBadRequest, "main.go": http.StatusBadRequest, "bruno/nope.bru": http.StatusNotFound} {
		if st := e.do("GET", base+"/api/request?path="+url.QueryEscape(p), owner, nil, nil); st != want {
			t.Fatalf("%s: %d, want %d", p, st, want)
		}
	}
	var sc apispec.FocusCliScenario
	if st := e.do("GET", base+"/api/scenario?path=tests/cli/quiz.yaml", owner, nil, &sc); st != http.StatusOK || sc.Name != "quiz CLI" ||
		len(sc.Steps) != 1 || sc.Steps[0].Run != "quiz --help" {
		t.Fatalf("the scenario: %d %+v", st, sc)
	}

	edit := func(token, sha, u string) (int, apispec.FocusApiSaved) {
		var saved apispec.FocusApiSaved
		st := e.do("PUT", base+"/api/request", token, map[string]any{"path": "bruno/results/save.bru", "sha": sha, "method": "put", "url": u,
			"body_mode": "json", "body": "{\"score\": 9}", "asserts": []map[string]any{{"name": "res.status", "value": "eq 200", "enabled": true}}}, &saved)
		return st, saved
	}
	if st, _ := edit(orch.token, req.Sha, "{{baseUrl}}/api/results/1"); st != http.StatusForbidden {
		t.Fatalf("an agent editing: %d, want 403", st)
	}
	if st, _ := edit(owner, "blob00000000", "{{baseUrl}}/api/results/1"); st != http.StatusConflict {
		t.Fatalf("a stale blob: %d, want 409", st)
	}
	st, saved := edit(owner, req.Sha, "{{baseUrl}}/api/results/1")
	if st != http.StatusOK || !strings.HasPrefix(saved.Branch, "colony-api/p1-") || saved.PullUrl == "" {
		t.Fatalf("the edit: %d %+v", st, saved)
	}
	fw.mu.Lock()
	pulls := len(fw.pulls)
	pr := fw.pulls[pulls-1]
	planSave := fw.tree[pb]["bruno/results/save.bru"]
	fw.mu.Unlock()
	if pr.Head != saved.Branch || pr.Base != pb || planSave != saveBru {
		t.Fatalf("the pull request: %+v (the plan branch must not change yet)", pr)
	}
	// The panel reads the open edit; a second edit goes on top of it.
	req = read("bruno/results/save.bru")
	if req.Method != "put" || req.Url != "{{baseUrl}}/api/results/1" || !strings.Contains(req.Raw, "  auth: none") {
		t.Fatalf("after the edit: %+v", req)
	}
	if st, again := edit(owner, req.Sha, "{{baseUrl}}/api/results/2"); st != http.StatusOK || again.Branch != saved.Branch || len(fw.pulls) != pulls {
		t.Fatalf("a second edit: %d %+v", st, again)
	}
	var run apispec.FocusPlanRun
	if st := e.do("GET", base+"/run", owner, nil, &run); st != http.StatusOK || run.ApiPrUrl == nil || *run.ApiPrUrl != saved.PullUrl {
		t.Fatalf("the run: %d %+v", st, run)
	}

	mergeRound := func() int {
		t.Helper()
		n, err := e.app.Work.MergeAPIPulls(ctx, t.Logf)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	fw.setChecks(pr.HeadSHA, provider.ChecksPending)
	if n := mergeRound(); n != 0 {
		t.Fatalf("merged with pending checks: %d", n)
	}
	fw.setChecks(pr.HeadSHA, provider.ChecksFailure)
	if n := mergeRound(); n != 0 || len(fw.merged) != 0 {
		t.Fatalf("merged with failed checks: %d", n)
	}
	fw.setChecks(pr.HeadSHA, provider.ChecksSuccess)
	fw.files[pr.Number] = []string{"bruno/results/save.bru", "main.go"}
	if n := mergeRound(); n != 0 || len(fw.merged) != 0 {
		t.Fatal("merged a pull request outside the collection")
	}
	fw.files[pr.Number] = []string{"bruno/results/save.bru"}
	if n := mergeRound(); n != 1 || fw.merged[pr.Number] != pr.HeadSHA {
		t.Fatalf("not merged after green checks: %d %v", n, fw.merged)
	}
	var after apispec.FocusPlanRun
	if st := e.do("GET", base+"/run", owner, nil, &after); st != http.StatusOK || after.ApiPrUrl != nil {
		t.Fatalf("the merged pull request is forgotten: %+v", after)
	}
	if req = read("bruno/results/save.bru"); req.Ref != pb || req.Url != "{{baseUrl}}/api/results/2" {
		t.Fatalf("the plan branch after the merge: %+v", req)
	}
}

// Two first edits at the same time open two pull requests: the server
// follows the one it recorded first and says in the plan's thread that the
// other is merged by hand, so no edit is lost silently.
func TestWorkAPIPanelConcurrentFirstEdits(t *testing.T) {
	fw := newFakeWriter()
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitWriter = fw })
	owner := server.DevAdminToken
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app",
		"repos": []map[string]any{{"url": "https://git.example.com/acme/quiz-app", "provider": "gitea"}}}, nil); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	planID, _ := readyPlanIn(t, e, "quiz-app")
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	base := "/api/v1/plans/" + planID
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	var plan apispec.FocusPlanDetail
	e.do("GET", base, owner, nil, &plan)
	pb := plan.Plan.PlanBranch
	fw.mu.Lock()
	fw.branches[pb] = "p1an000aaa"
	fw.tree[pb] = map[string]string{"bruno/save.bru": saveBru}
	fw.mu.Unlock()
	var req apispec.FocusApiRequest
	if st := e.do("GET", base+"/api/request?path=bruno/save.bru", owner, nil, &req); st != http.StatusOK {
		t.Fatalf("read: %d", st)
	}
	edit := func(u string) apispec.FocusApiSaved {
		t.Helper()
		var saved apispec.FocusApiSaved
		if st := e.do("PUT", base+"/api/request", owner, map[string]any{"path": "bruno/save.bru", "sha": req.Sha, "method": "post", "url": u,
			"body_mode": "none"}, &saved); st != http.StatusOK {
			t.Fatalf("edit %s: %d", u, st)
		}
		return saved
	}
	var second apispec.FocusApiSaved
	fw.beforeOpen = func() {
		e.clock.Advance(time.Second) // its own branch name
		second = edit("/second")
	}
	first := edit("/first")
	if first.Branch == second.Branch || first.PullUrl == second.PullUrl {
		t.Fatalf("two branches and pull requests: %+v %+v", first, second)
	}
	var run apispec.FocusPlanRun
	if e.do("GET", base+"/run", owner, nil, &run); run.ApiPrUrl == nil || *run.ApiPrUrl != second.PullUrl {
		t.Fatalf("the server follows the one recorded first: %+v", run.ApiPrUrl)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range e.threadOf(plan.Plan.ThreadRootId.String()) {
		if strings.Contains(m.Body, "merge it by hand: "+first.PullUrl) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the other pull request is reported in the plan's thread: %+v", e.threadOf(plan.Plan.ThreadRootId.String()))
	}
}

// A human adds a request to the collection and removes another from the
// panel: both go on the panel's own branch with one pull request, and land
// on the plan branch with its merge.
func TestWorkAPIPanelCreateDelete(t *testing.T) {
	fw := newFakeWriter()
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitWriter = fw })
	owner := server.DevAdminToken
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app",
		"repos": []map[string]any{{"url": "https://git.example.com/acme/quiz-app", "provider": "gitea"}}}, nil); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	planID, _ := readyPlanIn(t, e, "quiz-app")
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	base := "/api/v1/plans/" + planID
	if st := e.do("POST", base+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	var plan apispec.FocusPlanDetail
	e.do("GET", base, owner, nil, &plan)
	pb := plan.Plan.PlanBranch
	const list = "meta {\n  name: List\n  seq: 2\n}\n\nget {\n  url: {{baseUrl}}/api/results\n  body: none\n}\n"
	fw.mu.Lock()
	fw.branches[pb] = "p1an000aaa"
	fw.tree[pb] = map[string]string{"bruno/results/save.bru": saveBru, "bruno/results/list.bru": list}
	fw.mu.Unlock()

	create := func(token, p, name string) (int, apispec.FocusApiSaved) {
		var saved apispec.FocusApiSaved
		st := e.do("POST", base+"/api/request", token, map[string]any{"path": p, "name": name, "method": "delete",
			"url": "{{baseUrl}}/api/results/1", "body_mode": "none",
			"asserts": []map[string]any{{"name": "res.status", "value": "eq 204", "enabled": true}}}, &saved)
		return st, saved
	}
	for _, c := range []struct {
		token, path, name string
		want              int
	}{
		{orch.token, "bruno/results/remove.bru", "Remove", http.StatusForbidden},
		{owner, "main.go", "Remove", http.StatusBadRequest},
		{owner, "bruno/environments/x.bru", "Remove", http.StatusBadRequest},
		{owner, "bruno/a/b/c/d/remove.bru", "Remove", http.StatusBadRequest},
		{owner, "bruno/results/remove.bru", "two\nlines", http.StatusBadRequest},
		{owner, "bruno/results/save.bru", "Save again", http.StatusConflict},
	} {
		if st, _ := create(c.token, c.path, c.name); st != c.want {
			t.Fatalf("create %s %q: %d, want %d", c.path, c.name, st, c.want)
		}
	}
	fw.mu.Lock()
	if len(fw.pulls) != 0 || len(fw.tree) != 1 {
		t.Fatalf("a refused create left a branch or a pull request: %d %v", len(fw.pulls), len(fw.tree))
	}
	fw.mu.Unlock()
	st, added := create(owner, "bruno/results/remove.bru", "Remove a result")
	if st != http.StatusCreated || !strings.HasPrefix(added.Branch, "colony-api/p1-") || added.PullUrl == "" {
		t.Fatalf("the create: %d %+v", st, added)
	}
	var req apispec.FocusApiRequest
	if st := e.do("GET", base+"/api/request?path=bruno/results/remove.bru", owner, nil, &req); st != http.StatusOK ||
		req.Ref != added.Branch || req.Name != "Remove a result" || req.Seq != 3 || req.Method != "delete" || len(req.Asserts) != 1 {
		t.Fatalf("the new request: %d %+v", st, req)
	}

	del := func(token, p, sha string) (int, apispec.FocusApiSaved) {
		var saved apispec.FocusApiSaved
		st := e.do("DELETE", base+"/api/request?path="+url.QueryEscape(p)+"&sha="+url.QueryEscape(sha), token, nil, &saved)
		return st, saved
	}
	blob := blobOf(list)
	for _, c := range []struct {
		token, path, sha string
		want             int
	}{
		{orch.token, "bruno/results/list.bru", blob, http.StatusForbidden},
		{owner, "bruno/results/list.bru", "blob00000000", http.StatusConflict},
		{owner, "bruno/results/nope.bru", blob, http.StatusNotFound},
		{owner, "bruno/collection.bru", blob, http.StatusBadRequest},
		{owner, "bruno/results/list.bru", "", http.StatusBadRequest},
	} {
		if st, _ := del(c.token, c.path, c.sha); st != c.want {
			t.Fatalf("delete %s: %d, want %d", c.path, st, c.want)
		}
	}
	st, removed := del(owner, "bruno/results/list.bru", blob)
	if st != http.StatusOK || removed.Branch != added.Branch || removed.PullUrl != added.PullUrl || len(fw.pulls) != 1 {
		t.Fatalf("the delete goes on the open pull request: %d %+v", st, removed)
	}
	var col apispec.FocusApiCollection
	if st := e.do("GET", base+"/api/collection", owner, nil, &col); st != http.StatusOK ||
		strings.Join(col.Requests, ",") != "bruno/results/remove.bru,bruno/results/save.bru" {
		t.Fatalf("the collection on the panel's branch: %d %+v", st, col)
	}

	fw.mu.Lock()
	pr := fw.pulls[0]
	fw.files[pr.Number] = []string{"bruno/results/list.bru", "bruno/results/remove.bru"}
	head := pr.HeadSHA
	fw.mu.Unlock()
	fw.setChecks(head, provider.ChecksSuccess)
	if n, err := e.app.Work.MergeAPIPulls(context.Background(), t.Logf); err != nil || n != 1 {
		t.Fatalf("merge: %d %v", n, err)
	}
	if st := e.do("GET", base+"/api/collection", owner, nil, &col); st != http.StatusOK || col.Ref != pb ||
		strings.Join(col.Requests, ",") != "bruno/results/remove.bru,bruno/results/save.bru" {
		t.Fatalf("the plan branch after the merge: %d %+v", st, col)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range e.threadOf(plan.Plan.ThreadRootId.String()) {
		if strings.Contains(m.Body, "added `bruno/results/remove.bru` in the API panel") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the plan's thread tells about the new request: %+v", e.threadOf(plan.Plan.ThreadRootId.String()))
	}
}
