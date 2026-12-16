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

// The Focus plan, 5.1 (live test, 2026-12-16: an architect started P-2
// without a project, and the server had no repository to integrate its
// items into): a plan started without a project gets its channel's project
// when the channel has exactly one; with two it gets none.
func TestPlanDefaultProjectFromChannel(t *testing.T) {
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true })
	owner, agent := server.DevAdminToken, server.DevAgentToken
	general := e.generalID()
	var quiz apispec.Project
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app", "channel_id": general}, &quiz); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "elsewhere"}, nil); st != http.StatusCreated {
		t.Fatalf("project without a channel: %d", st)
	}
	create := func(title string) apispec.FocusPlan {
		t.Helper()
		ask, _ := e.send(owner, general, map[string]any{"body": "Let's plan " + title})
		if text, isErr := e.mcpCall(agent, "plan_create", map[string]any{"title": title, "message": ask.ID}); isErr {
			t.Fatalf("plan_create: %s", text)
		}
		var list apispec.FocusPlanList
		e.do("GET", "/api/v1/plans", owner, nil, &list)
		return list.Plans[0]
	}
	if p := create("Quiz results"); p.ProjectId == nil || *p.ProjectId != quiz.Id {
		t.Fatalf("the channel's only project: %+v", p.ProjectId)
	}
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-admin", "channel_id": general}, nil); st != http.StatusCreated {
		t.Fatalf("second project: %d", st)
	}
	if p := create("Quiz admin"); p.ProjectId != nil {
		t.Fatalf("two projects in the channel: %v, want none", *p.ProjectId)
	}
}

// The Focus plan, 9.2: a running plan without a project cannot be
// integrated. The server tells the human who said "Mehet" once (not on
// every round), a human sets the project, and the next round opens the
// pull request on its own. Agents may not set it; a set project does not
// change under a running plan.
func TestWorkIntegrationAfterPlanProjectSet(t *testing.T) {
	fw := newFakeWriter()
	e := newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true; o.GitHubWriter = fakeGitHub{fw} })
	ctx := context.Background()
	owner := server.DevAdminToken
	var gh apispec.Project
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "for-humanity",
		"repos": []map[string]any{{"url": "https://github.com/acme/for-humanity", "provider": "github"}}}, &gh); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	var other apispec.Project
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "other-app"}, &other); st != http.StatusCreated {
		t.Fatalf("project: %d", st)
	}
	planID, _ := readyPlan(t, e) // no project: the general channel has none
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	w1 := e.newRoleAgent(t, "coder-1", "worker")
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id, "worker_ids": []string{w1.id},
		"parallelism": 1, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Add the migration", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/migrations/"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	it := e.items(t, planID)[1]
	fw.push(it.Branch, "aaa1111aaa")
	submit := map[string]any{"task": "P-1/1", "summary": "Added the migration.", "checklist": []map[string]any{{"item": "tests", "status": "ok"}},
		"commit": "aaa1111aaa", "test_run": e.passedRun(t, w1.token, it.Id.String())}
	if text, isErr := e.mcpCall(w1.token, "work_submit", submit); isErr {
		t.Fatalf("work_submit: %s", text)
	}
	if st := e.do("POST", "/api/v1/work/"+it.Id.String()+"/review", owner, map[string]any{"pass": true}, &it); st != http.StatusOK ||
		it.State != "integration" {
		t.Fatalf("review pass: %d %+v", st, it)
	}
	integrate := func() apispec.FocusWorkItem {
		t.Helper()
		if _, err := e.app.Work.IntegrateDue(ctx, t.Logf); err != nil {
			t.Fatal(err)
		}
		return e.items(t, planID)[1]
	}
	var plan apispec.FocusPlanDetail
	e.do("GET", "/api/v1/plans/"+planID, owner, nil, &plan)
	notices := func() int {
		t.Helper()
		if _, err := e.app.Work.SuperviseDue(ctx, t.Logf); err != nil {
			t.Fatal(err)
		}
		if err := e.app.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, m := range e.threadOf(plan.Plan.ThreadRootId.String()) {
			if strings.Contains(m.Body, "[integration_blocked]") && strings.Contains(m.Body, "has no project") {
				n++
			}
		}
		return n
	}

	if it = integrate(); it.State != "integration" || it.PrNumber != nil || len(fw.pulls) != 0 {
		t.Fatalf("no project, no pull request: %+v pulls=%+v", it, fw.pulls)
	}
	if n := notices(); n != 1 {
		t.Fatalf("the human's notice: %d, want 1", n)
	}
	integrate()
	if n := notices(); n != 1 {
		t.Fatalf("the notice again on the next round: %d, want 1", n)
	}

	base := "/api/v1/plans/" + planID + "/project"
	if st := e.do("PUT", base, w1.token, map[string]any{"project_id": gh.Id}, nil); st != http.StatusForbidden {
		t.Fatalf("an agent sets the project: %d, want 403", st)
	}
	if st := e.do("PUT", base, owner, map[string]any{"project_id": "00000000-0000-0000-0000-00000000ffff"}, nil); st != http.StatusBadRequest {
		t.Fatalf("an unknown project: %d, want 400", st)
	}
	var set apispec.FocusPlan
	if st := e.do("PUT", base, owner, map[string]any{"project_id": gh.Id}, &set); st != http.StatusOK ||
		set.ProjectId == nil || *set.ProjectId != gh.Id {
		t.Fatalf("a human sets the project: %d %+v", st, set.ProjectId)
	}
	if st := e.do("PUT", base, owner, map[string]any{"project_id": gh.Id}, nil); st != http.StatusOK {
		t.Fatalf("the same project again: %d, want 200", st)
	}
	if st := e.do("PUT", base, owner, map[string]any{"project_id": other.Id}, nil); st != http.StatusConflict {
		t.Fatalf("another project under a running plan: %d, want 409", st)
	}
	if it = integrate(); it.PrNumber == nil || *it.PrNumber != 1 || len(fw.pulls) != 1 || fw.pulls[0].Base != plan.Plan.PlanBranch {
		t.Fatalf("the pull request after the project was set: %+v pulls=%+v", it, fw.pulls)
	}
}
