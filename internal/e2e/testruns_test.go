// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"colonyhall/internal/server"
)

type testRunJSON struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Source   string `json:"source"`
	RunnerID string `json:"runner_id"`
	HostID   string `json:"host_id"`
	Total    int    `json:"total"`
	Passed   int    `json:"passed"`
	Failed   int    `json:"failed"`
	ExitCode *int   `json:"exit_code"`
}

func focusEnv(t *testing.T) *env {
	return newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true })
}

// The test-run routes exist only behind the Focus switch (docs/27 §16.1).
func TestTestRunsNeedTheFocusSwitch(t *testing.T) {
	e := newEnv(t)
	if st, _ := e.raw("GET", "/api/v1/test-runs", server.DevAdminToken, nil); st != http.StatusNotFound {
		t.Fatalf("switch off: %d, want 404", st)
	}
}

// A guard's run: start, report cases, finish; anyone reads it.
func TestTestRunLifecycle(t *testing.T) {
	e := focusEnv(t)
	agent, admin := server.DevAgentToken, server.DevAdminToken
	var run testRunJSON
	if st := e.do("POST", "/api/v1/test-runs", agent, map[string]any{"level": "unit", "commit": "abc123", "ref": "main",
		"command": "go test -json ./...", "format": "go-json"}, &run); st != http.StatusCreated || run.Status != "running" || run.Source != "guard" || run.RunnerID == "" {
		t.Fatalf("start: %d %+v", st, run)
	}
	if st := e.do("POST", "/api/v1/test-runs", agent, map[string]any{"level": "smoke"}, nil); st != http.StatusBadRequest {
		t.Fatalf("bad level: %d, want 400", st)
	}
	var cases struct {
		Cases []struct {
			Seq     int    `json:"seq"`
			Name    string `json:"name"`
			Message string `json:"message"`
		} `json:"cases"`
		Flaky *[]struct{ Name string } `json:"flaky"`
	}
	if st := e.do("POST", "/api/v1/test-runs/"+run.ID+"/cases", agent, map[string]any{"cases": []map[string]any{
		{"file": "a_test.go", "name": "TestOK", "status": "passed", "duration_ms": 12},
		{"file": "a_test.go", "name": "TestBad", "status": "failed", "message": "want 1, got 2", "location": "a_test.go:9"},
	}}, &cases); st != http.StatusCreated || len(cases.Cases) != 2 || cases.Cases[1].Seq != 2 {
		t.Fatalf("report: %d %+v", st, cases)
	}
	// Only the runner (or an admin) reports; the admin may.
	if st := e.do("POST", "/api/v1/test-runs/"+run.ID+"/cases", admin, map[string]any{"cases": []map[string]any{
		{"file": "a_test.go", "name": "TestOK", "status": "passed"}}}, nil); st != http.StatusConflict {
		t.Fatalf("duplicate case: %d, want 409", st)
	}
	exit := 1
	if st := e.do("POST", "/api/v1/test-runs/"+run.ID+"/finish", agent, map[string]any{"status": "passed", "exit_code": exit}, &run); st != http.StatusOK ||
		run.Status != "failed" || run.Total != 2 || run.Passed != 1 || run.Failed != 1 || run.ExitCode == nil || *run.ExitCode != 1 {
		t.Fatalf("finish: %d %+v", st, run)
	}
	if st := e.do("POST", "/api/v1/test-runs/"+run.ID+"/finish", agent, map[string]any{}, nil); st != http.StatusConflict {
		t.Fatalf("finish twice: %d, want 409", st)
	}
	if st := e.do("GET", "/api/v1/test-runs/"+run.ID+"/cases", admin, nil, &cases); st != http.StatusOK || len(cases.Cases) != 2 ||
		cases.Cases[1].Message != "want 1, got 2" || cases.Flaky == nil {
		t.Fatalf("cases: %d %+v", st, cases)
	}
	var list struct {
		TestRuns []testRunJSON `json:"test_runs"`
	}
	if st := e.do("GET", "/api/v1/test-runs?commit=abc123&status=failed", admin, nil, &list); st != http.StatusOK || len(list.TestRuns) != 1 || list.TestRuns[0].ID != run.ID {
		t.Fatalf("list: %d %+v", st, list)
	}
	if st := e.do("GET", "/api/v1/test-runs?status=bogus", admin, nil, nil); st != http.StatusBadRequest {
		t.Fatalf("bad status filter: %d, want 400", st)
	}
	if st := e.do("GET", "/api/v1/test-runs/"+run.ID, admin, nil, &run); st != http.StatusOK || run.Status != "failed" {
		t.Fatalf("get: %d %+v", st, run)
	}
}

// "Run again": a person queues a run on a machine; the guard sees
// testrun.requested on /ws/ui, finds it in the queue and claims it.
func TestTestRunRequestAndClaim(t *testing.T) {
	e := focusEnv(t)
	agent, admin := server.DevAgentToken, server.DevAdminToken
	hostID, _ := e.enroll("test-pc")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws := e.dialUI(ctx, agent)

	if st := e.do("POST", "/api/v1/test-runs/request", agent, map[string]any{"level": "e2e", "host_id": hostID}, nil); st != http.StatusForbidden {
		t.Fatalf("agent request: %d, want 403", st)
	}
	if st := e.do("POST", "/api/v1/test-runs/request", admin, map[string]any{"level": "e2e"}, nil); st != http.StatusBadRequest {
		t.Fatalf("request without a machine: %d, want 400", st)
	}
	var run testRunJSON
	if st := e.do("POST", "/api/v1/test-runs/request", admin, map[string]any{"level": "e2e", "host_id": hostID}, &run); st != http.StatusCreated ||
		run.Status != "queued" || run.Source != "human" || run.RunnerID != "" {
		t.Fatalf("request: %d %+v", st, run)
	}
	for {
		var f map[string]any
		if err := wsjson.Read(ctx, ws, &f); err != nil {
			t.Fatalf("no testrun.requested for the agent: %v", err)
		}
		if f["type"] == "event" && f["event_type"] == "testrun.requested" {
			break
		}
	}
	var list struct {
		TestRuns []testRunJSON `json:"test_runs"`
	}
	if st := e.do("GET", "/api/v1/test-runs?status=queued&host_id="+hostID, agent, nil, &list); st != http.StatusOK || len(list.TestRuns) != 1 {
		t.Fatalf("queue: %d %+v", st, list)
	}
	if st := e.do("POST", "/api/v1/test-runs/"+run.ID+"/cases", agent, map[string]any{"cases": []map[string]any{
		{"name": "x", "status": "passed"}}}, nil); st != http.StatusConflict {
		t.Fatalf("report before claim: %d, want 409", st)
	}
	if st := e.do("POST", "/api/v1/test-runs/"+run.ID+"/claim", agent, nil, &run); st != http.StatusOK || run.Status != "running" || run.RunnerID == "" {
		t.Fatalf("claim: %d %+v", st, run)
	}
	if st := e.do("POST", "/api/v1/test-runs/"+run.ID+"/claim", agent, nil, nil); st != http.StatusConflict {
		t.Fatalf("claim twice: %d, want 409", st)
	}
	if st := e.do("GET", "/api/v1/test-runs/00000000-0000-7000-8000-000000000000", agent, nil, nil); st != http.StatusNotFound {
		t.Fatalf("unknown run: %d, want 404", st)
	}
}

// A run on another workspace's machine is refused as an unknown machine.
func TestTestRunOnForeignMachine(t *testing.T) {
	acme, beta := mtEnv(t, func(o *server.Options) { o.FeatureFocus = true })
	hostID, _ := acme.enroll("acme-pc")
	if st := beta.do("POST", "/api/v1/test-runs/request", betaOwnerToken, map[string]any{"level": "unit", "host_id": hostID}, nil); st != http.StatusBadRequest {
		t.Fatalf("beta request on acme's machine: %d, want 400", st)
	}
	if st := acme.do("POST", "/api/v1/test-runs/request", server.DevAdminToken, map[string]any{"level": "unit", "host_id": hostID}, nil); st != http.StatusCreated {
		t.Fatalf("acme request on its machine: %d", st)
	}
}
