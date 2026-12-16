// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/modules/git/provider"
	"colonyhall/internal/server"
)

// fakeGitHub is the in-memory writer behind github.com repository URLs.
type fakeGitHub struct{ *fakeWriter }

func (f fakeGitHub) RepoOf(raw string) (string, string, bool) {
	rest, ok := strings.CutPrefix(raw, "https://github.com/")
	parts := strings.Split(rest, "/")
	if !ok || len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// githubItemReviewed starts a plan on a GitHub project, and one item gets
// to its integration: started, pushed, submitted and reviewed.
func githubItemReviewed(t *testing.T, e *env, fw *fakeWriter) (planID string, it apispec.FocusWorkItem) {
	t.Helper()
	owner := server.DevAdminToken
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "for-humanity",
		"repos": []map[string]any{{"url": "https://github.com/acme/for-humanity", "provider": "github"}}}, nil); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	planID, _ = readyPlanIn(t, e, "for-humanity")
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"parallelism": 1, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	args := map[string]any{"plan": "P-1", "project": "for-humanity", "title": "Add the migration", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/migrations/"}}
	if text, isErr := e.mcpCall(orch.token, "work_create", args); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	it = e.items(t, planID)[1]
	if fw != nil {
		fw.push(it.Branch, "aaa1111aaa")
	}
	submit := map[string]any{"task": "P-1/1", "summary": "Added the migration.", "checklist": []map[string]any{{"item": "tests", "status": "ok"}},
		"commit": "aaa1111aaa", "test_run": e.passedRun(t, w1.token, it.Id.String())}
	if text, isErr := e.mcpCall(w1.token, "work_submit", submit); isErr {
		t.Fatalf("work_submit: %s", text)
	}
	if st := e.do("POST", "/api/v1/work/"+it.Id.String()+"/review", owner, map[string]any{"pass": true}, &it); st != http.StatusOK ||
		it.State != "integration" {
		t.Fatalf("review pass: %d %+v", st, it)
	}
	return planID, it
}

// The Focus plan, 9.2 (live test, 2026-12-16: a GitHub project's items
// stopped at their integration, since only the shared Gitea had a writer):
// with the server's GitHub token a reviewed item of a github.com
// repository gets its pull request to the plan branch, waits for its
// checks, and the server merges exactly the reviewed commit; no human card.
func TestWorkIntegrationOnGitHub(t *testing.T) {
	fw := newFakeWriter()
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitHubWriter = fakeGitHub{fw} })
	ctx := context.Background()
	planID, _ := githubItemReviewed(t, e, fw)
	integrate := func() apispec.FocusWorkItem {
		t.Helper()
		if _, err := e.app.Work.IntegrateDue(ctx, t.Logf); err != nil {
			t.Fatal(err)
		}
		return e.items(t, planID)[1]
	}

	it := integrate()
	var detail apispec.FocusPlanDetail
	e.do("GET", "/api/v1/plans/"+planID, server.DevAdminToken, nil, &detail)
	if it.State != "integration" || it.PrNumber == nil || *it.PrNumber != 1 || len(fw.pulls) != 1 ||
		fw.pulls[0].Base != detail.Plan.PlanBranch || len(fw.created) != 1 || fw.created[0] != detail.Plan.PlanBranch+"<-main" {
		t.Fatalf("the pull request on GitHub: %+v pulls=%+v created=%v", it, fw.pulls, fw.created)
	}
	if att := e.attention(t); slices.Contains(att, "work_integration P-1/1") {
		t.Fatalf("a human card while the server integrates: %v", att)
	}
	fw.setChecks("aaa1111aaa", provider.ChecksPending)
	if it = integrate(); it.State != "integration" || len(fw.merged) != 0 {
		t.Fatalf("pending checks: %+v", it)
	}
	fw.setChecks("aaa1111aaa", provider.ChecksSuccess)
	if it = integrate(); it.State != "integrated" || fw.merged[1] != "aaa1111aaa" {
		t.Fatalf("merged: %+v merged=%v", it, fw.merged)
	}
}

// Without a GitHub token the same item waits for a human's integration (the
// manual step), and the shared Gitea's writer does not take a github.com
// repository.
func TestWorkIntegrationOnGitHubWithoutToken(t *testing.T) {
	gitea := newFakeWriter() // https://git.example.com/ only
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitWriter = gitea })
	planID, _ := githubItemReviewed(t, e, nil)
	if _, err := e.app.Work.IntegrateDue(context.Background(), t.Logf); err != nil {
		t.Fatal(err)
	}
	it := e.items(t, planID)[1]
	if it.State != "integration" || it.PrNumber != nil || len(gitea.pulls) != 0 {
		t.Fatalf("no GitHub writer: %+v pulls=%+v", it, gitea.pulls)
	}
	if att := e.attention(t); !slices.Contains(att, fmt.Sprintf("work_integration P-1/%d", it.Number)) {
		t.Fatalf("the human card: %v", att)
	}
}
