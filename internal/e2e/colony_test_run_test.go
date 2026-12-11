// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"colonyhall/internal/guard"
	"colonyhall/internal/server"
	"colonyhall/internal/testreport"
)

func testdataPath(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "testreport", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// `colony test` against the server: a streamed `go test -json` run and a
// JUnit report file, as the guard's runner sends them.
func TestColonyTestUploadsTheRun(t *testing.T) {
	e := focusEnv(t)
	c := &guard.Client{BaseURL: e.srv.URL, Token: server.DevAgentToken}
	var out bytes.Buffer
	res, err := guard.RunTests(context.Background(), c, guard.TestRunOptions{Level: "unit", Format: testreport.FormatGoJSON,
		Command: "cat '" + testdataPath(t, "gotest.json") + "'; exit 1", Dir: t.TempDir(), Commit: "abc", Ref: "main",
		LockDir: t.TempDir(), Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	if res.RunID == "" || res.Status != "failed" || res.ExitCode != 1 || res.Summary.Total != 6 || res.Summary.Failed != 3 {
		t.Fatalf("go-json run = %+v", res)
	}
	if !strings.Contains(out.String(), "✗ example.com/demo › TestFail") || strings.Contains(out.String(), `"Action"`) {
		t.Fatalf("terminal output:\n%s", out.String())
	}
	var run testRunJSON
	if st := e.do("GET", "/api/v1/test-runs/"+res.RunID, server.DevAdminToken, nil, &run); st != http.StatusOK ||
		run.Status != "failed" || run.Total != 6 || run.Failed != 3 || run.Passed != 2 {
		t.Fatalf("server run: %d %+v", st, run)
	}
	var cases struct {
		Cases []struct{ Name, Location string } `json:"cases"`
	}
	e.do("GET", "/api/v1/test-runs/"+res.RunID+"/cases", server.DevAdminToken, nil, &cases)
	if len(cases.Cases) != 6 {
		t.Fatalf("server cases: %+v", cases)
	}

	res, err = guard.RunTests(context.Background(), c, guard.TestRunOptions{Level: "integration", Format: testreport.FormatJUnit,
		Command: "true", Report: testdataPath(t, "junit-pytest.xml"), Dir: t.TempDir()})
	if err != nil || res.Status == "" || res.Summary.Total == 0 {
		t.Fatalf("junit run = %+v, %v", res, err)
	}
	e.do("GET", "/api/v1/test-runs/"+res.RunID, server.DevAdminToken, nil, &run)
	if run.Total != res.Summary.Total {
		t.Fatalf("junit server total %d, local %d", run.Total, res.Summary.Total)
	}
}

// A command that cannot start still ends the run, as "error".
func TestColonyTestCommandError(t *testing.T) {
	e := focusEnv(t)
	c := &guard.Client{BaseURL: e.srv.URL, Token: server.DevAgentToken}
	res, err := guard.RunTests(context.Background(), c, guard.TestRunOptions{Level: "unit", Command: "true", Dir: "/nonexistent-dir-for-test"})
	if err != nil || res.Status != "error" {
		t.Fatalf("run = %+v, %v", res, err)
	}
}
