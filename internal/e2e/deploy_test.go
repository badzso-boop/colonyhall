// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/guard"
	"colonyhall/internal/platform/db/system"
	"colonyhall/internal/server"
)

func TestDeployOffSwitch(t *testing.T) {
	e := newEnv(t)
	if st, _ := e.raw("GET", "/api/v1/deploys", server.DevAdminToken, nil); st != http.StatusNotFound {
		t.Fatalf("GET /deploys with FeatureFocus=false: %d, want 404", st)
	}
	if st, _ := e.raw("GET", "/api/v1/host/deploys", server.DevAdminToken, nil); st != http.StatusNotFound {
		t.Fatalf("GET /host/deploys with FeatureFocus=false: %d, want 404", st)
	}
}

func TestDeployE2E(t *testing.T) {
	e := focusEnv(t)
	ctx := context.Background()
	owner := server.DevAdminToken

	// 1. Pair a host machine.
	baseDir := t.TempDir()
	var pc struct{ Code string }
	if st := e.do("POST", "/api/v1/hosts/pairing-codes", owner, nil, &pc); st != http.StatusCreated {
		t.Fatalf("pairing code: %d", st)
	}
	tokFile := filepath.Join(baseDir, "host.token")
	if err := guard.Enroll(ctx, e.srv.URL, pc.Code, "deploy-host", tokFile); err != nil {
		t.Fatalf("enroll host: %v", err)
	}
	rawTok, err := os.ReadFile(tokFile)
	if err != nil {
		t.Fatal(err)
	}
	hostTok := strings.TrimSpace(string(rawTok))
	var hl struct {
		Hosts []apispec.Host `json:"hosts"`
	}
	if st := e.do("GET", "/api/v1/hosts", owner, nil, &hl); st != http.StatusOK || len(hl.Hosts) != 1 {
		t.Fatalf("hosts: %d len=%d", st, len(hl.Hosts))
	}
	hostID := hl.Hosts[0].Id.String()

	// 2. Project with staging (first-time approval + mandatory lease + TTL + secret names) and prod (human_only).
	var proj struct{ ID string }
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{
		"name":  "deploy-svc",
		"repos": []map[string]any{{"url": "https://git.example.com/deploy-svc.git", "provider": "gitea", "default_branch": "main"}},
	}, &proj); st != http.StatusCreated {
		t.Fatalf("create project: %d", st)
	}
	var stagingEnv, prodEnv struct{ ID string }
	if st := e.do("POST", "/api/v1/projects/"+proj.ID+"/environments", owner, map[string]any{
		"name":         "staging",
		"kind":         "compose-remote",
		"host_id":      hostID,
		"ref":          "deploy/compose.staging.yaml",
		"url":          "https://staging.deploy-svc.test",
		"approval":     "first",
		"lease":        "deploy-svc-staging",
		"ttl_minutes":  120,
		"secret_names": []string{"STAGING_DB_URL"},
	}, &stagingEnv); st != http.StatusCreated {
		t.Fatalf("create staging env: %d", st)
	}
	if st := e.do("POST", "/api/v1/projects/"+proj.ID+"/environments", owner, map[string]any{
		"name":         "prod",
		"kind":         "script",
		"production":   true,
		"host_id":      hostID,
		"ref":          "scripts/deploy-prod.sh",
		"secret_names": []string{"PROD_TOKEN"},
	}, &prodEnv); st != http.StatusCreated {
		t.Fatalf("create prod env: %d", st)
	}

	tester := e.newRoleAgent(t, "qa-tester", "tester")
	worker := e.newRoleAgent(t, "coder-x", "worker")
	planID, _ := readyPlan(t, e)

	// 3. Worker role cannot request deploys; tester cannot deploy to prod.
	if st := e.do("POST", "/api/v1/deploys", worker.token, map[string]any{"project_id": proj.ID, "environment_id": stagingEnv.ID}, nil); st != http.StatusForbidden {
		t.Fatalf("worker REST deploy = %d, want 403", st)
	}
	if _, isErr := e.mcpCall(tester.token, "deploy_request", map[string]any{"project": "deploy-svc", "env": "prod"}); !isErr {
		t.Fatal("expected tester agent to be blocked from production deploy")
	}

	// 4. Tester requests first staging deploy for P-1 -> enters awaiting_approval + shows up in /focus/attention.
	text, isErr := e.mcpCall(tester.token, "deploy_request", map[string]any{
		"project": "deploy-svc", "env": "staging", "plan": "P-1", "ref": "plan/p1-quiz-results",
	})
	if isErr || !strings.Contains(text, "awaiting_approval") {
		t.Fatalf("tester 1st staging deploy_request: err=%v text=%s", isErr, text)
	}
	var att apispec.FocusAttentionList
	if st := e.do("GET", "/api/v1/focus/attention", owner, nil, &att); st != http.StatusOK {
		t.Fatalf("GET /focus/attention: %d", st)
	}
	var deployID string
	for _, it := range att.Items {
		if it.Kind == apispec.DeployApproval && it.DeployId != nil {
			deployID = it.DeployId.String()
		}
	}
	if deployID == "" {
		t.Fatalf("expected deploy_approval item in /focus/attention, got %+v", att.Items)
	}

	// 5. While another agent holds the lease, approving fails with 409 Conflict.
	if _, errText := e.mcpCall(server.DevAgentToken, "lease_acquire", map[string]any{"resource": "deploy-svc-staging", "ttl_minutes": 15}); errText {
		t.Fatal("lease_acquire failed")
	}
	if st := e.do("POST", "/api/v1/deploys/"+deployID+"/approve", owner, map[string]any{"reason": "blocked?"}, nil); st != http.StatusConflict {
		t.Fatalf("approve with held lease = %d, want 409", st)
	}
	if _, errText := e.mcpCall(server.DevAgentToken, "lease_release", map[string]any{"resource": "deploy-svc-staging"}); errText {
		t.Fatal("lease_release failed")
	}

	// 6. Approve -> queued + lease acquired; guard claims, logs, and finishes -> succeeded + lease released.
	var dep apispec.DeployRequest
	if st := e.do("POST", "/api/v1/deploys/"+deployID+"/approve", owner, map[string]any{"reason": "approved for QA"}, &dep); st != http.StatusOK || dep.State != apispec.DeployStateQueued || dep.LeaseId == nil {
		t.Fatalf("approve = %d %+v", st, dep)
	}
	var hostQueue apispec.DeployList
	if st := e.do("GET", "/api/v1/host/deploys", hostTok, nil, &hostQueue); st != http.StatusOK || len(hostQueue.Deploys) != 1 {
		t.Fatalf("host queue = %d %+v", st, hostQueue)
	}
	if st := e.do("POST", "/api/v1/host/deploys/"+deployID+"/claim", hostTok, nil, &dep); st != http.StatusOK || dep.State != apispec.DeployStateRunning {
		t.Fatalf("claim = %d %+v", st, dep)
	}
	if st := e.do("POST", "/api/v1/host/deploys/"+deployID+"/logs", hostTok, map[string]any{
		"entries": []map[string]any{{"stream": "stdout", "line": "started compose staging"}},
	}, nil); st != http.StatusNoContent {
		t.Fatalf("append logs = %d", st)
	}
	zero := 0
	if st := e.do("POST", "/api/v1/host/deploys/"+deployID+"/finish", hostTok, map[string]any{
		"status": "succeeded", "exit_code": zero, "commit_sha": "abc1234",
	}, &dep); st != http.StatusOK || dep.State != apispec.DeployStateSucceeded || dep.ExpiresAt == nil {
		t.Fatalf("finish = %d %+v", st, dep)
	}
	var logs apispec.DeployLogList
	if st := e.do("GET", "/api/v1/deploys/"+deployID+"/logs", owner, nil, &logs); st != http.StatusOK || len(logs.Logs) != 1 || logs.Logs[0].Line != "started compose staging" {
		t.Fatalf("logs = %d %+v", st, logs)
	}

	// 7. Second tester deploy on SAME plan + staging skips approval ("first" mode -> straight to queued).
	text2, isErr2 := e.mcpCall(tester.token, "deploy_request", map[string]any{
		"project": "deploy-svc", "env": "staging", "plan": "P-1", "ref": "plan/p1-quiz-results",
	})
	if isErr2 || !strings.Contains(text2, "queued") {
		t.Fatalf("2nd staging deploy should auto-queue: err=%v text=%s", isErr2, text2)
	}

	// 8. Human can deploy to prod; TTL stop triggers teardown when expired.
	var prodDep apispec.DeployRequest
	if st := e.do("POST", "/api/v1/deploys", owner, map[string]any{
		"project_id": proj.ID, "environment_id": prodEnv.ID, "git_ref": "main",
	}, &prodDep); st != http.StatusCreated || prodDep.State != apispec.DeployStateQueued || !prodDep.Production {
		t.Fatalf("human prod deploy = %d %+v", st, prodDep)
	}

	e.clock.Advance(125 * time.Minute)
	if n, err := e.app.Deploy.ExpireDue(system.Context(ctx)); err != nil || n != 1 {
		t.Fatalf("ExpireDue = %d err=%v", n, err)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}

	// 9. Audit chain recorded deploy lifecycle events.
	var aud struct {
		Entries []struct {
			Action string `json:"action"`
		} `json:"entries"`
	}
	if st := e.do("GET", "/api/v1/admin/audit?limit=30", owner, nil, &aud); st != http.StatusOK {
		t.Fatalf("GET /admin/audit: %d", st)
	}
	seenDeployAudit := false
	for _, entry := range aud.Entries {
		if strings.HasPrefix(entry.Action, "deploy.") {
			seenDeployAudit = true
			break
		}
	}
	if !seenDeployAudit {
		t.Fatalf("expected deploy.* entry in audit log: %+v", aud.Entries)
	}
	_ = planID
}
