// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"colonyhall/internal/apispec"
	"colonyhall/internal/testreport"
)

const testCompose = `services:
  db:
    image: postgres:17
    ports:
      - "5432"
  web-app:
    image: nginx
    ports:
      - "8080:80"
      - "9000"
`

func writeTestCompose(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, TestComposeFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestNeedsTestStack(t *testing.T) {
	dir := t.TempDir()
	if needsTestStack(dir, "integration") {
		t.Fatal("no compose.test.yaml, but a stack is needed")
	}
	writeTestCompose(t, dir, testCompose)
	if needsTestStack(dir, "unit") {
		t.Fatal("the unit level must not start the stack")
	}
	if !needsTestStack(dir, "integration") || !needsTestStack(dir, "e2e") {
		t.Fatal("integration and e2e start the stack")
	}
	link := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, TestComposeFile), filepath.Join(link, TestComposeFile)); err != nil {
		t.Skip("no symlinks")
	}
	if needsTestStack(link, "e2e") {
		t.Fatal("a symlinked compose.test.yaml is followed")
	}
}

// The stack gets ports from the preview range, its services' addresses go
// to the test command, and Stop removes it with its volumes and frees the
// ports and the override.
func TestStartTestStack(t *testing.T) {
	dir, state := t.TempDir(), t.TempDir()
	writeTestCompose(t, dir, testCompose)
	pool, err := NewPortPool("42000-42099")
	if err != nil {
		t.Fatal(err)
	}
	runner := &FakeDockerRunner{}
	runID := uuid.NewString()
	stack, err := startTestStack(context.Background(), runner, pool, "", dir, state, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.UpCalls) != 1 || !strings.HasPrefix(runner.UpCalls[0], testStackProject(runID)+"|") {
		t.Fatalf("up calls = %v", runner.UpCalls)
	}
	override := filepath.Join(state, "test-stacks", runID, "override.yaml")
	b, err := os.ReadFile(override)
	if err != nil || !strings.Contains(string(b), "127.0.0.1:") || !strings.Contains(string(b), "!override") {
		t.Fatalf("override = %q, %v", b, err)
	}
	env := map[string]string{}
	for _, kv := range stack.Env {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	for _, k := range []string{"COLONY_TEST_HOST", "COLONY_TEST_DB_PORT", "COLONY_TEST_DB_PORT_5432",
		"COLONY_TEST_WEB_APP_PORT", "COLONY_TEST_WEB_APP_PORT_80", "COLONY_TEST_WEB_APP_PORT_9000"} {
		if env[k] == "" {
			t.Fatalf("%s missing from %v", k, stack.Env)
		}
	}
	if env["COLONY_TEST_WEB_APP_PORT_80"] == "8080" {
		t.Fatal("the compose file's own host port was kept")
	}
	if !strings.Contains(string(b), env["COLONY_TEST_DB_PORT"]+":5432") {
		t.Fatalf("override does not publish the db port: %q", b)
	}

	stack.Stop()
	stack.Stop() // twice is fine
	if len(runner.DownCalls) != 1 {
		t.Fatalf("down calls = %v", runner.DownCalls)
	}
	for _, kv := range stack.Env[1:] {
		_, v, _ := strings.Cut(kv, "=")
		var port int
		for _, c := range v {
			port = port*10 + int(c-'0')
		}
		if pool.IsUsed(port) {
			t.Fatalf("port %d still allocated", port)
		}
	}
	if _, err := os.Stat(filepath.Dir(override)); !os.IsNotExist(err) {
		t.Fatalf("override folder left behind: %v", err)
	}
}

// A stack that fails to start is removed at once; a compose file the
// preview rules refuse never starts.
func TestStartTestStackFailures(t *testing.T) {
	pool, _ := NewPortPool("42100-42199")
	dir, state := t.TempDir(), t.TempDir()
	writeTestCompose(t, dir, testCompose)
	runner := &FakeDockerRunner{UpErr: errors.New("pull failed")}
	if _, err := startTestStack(context.Background(), runner, pool, "", dir, state, uuid.NewString()); err == nil {
		t.Fatal("a failed up was accepted")
	}
	if len(runner.DownCalls) != 1 {
		t.Fatalf("a half-started stack was not removed: %v", runner.DownCalls)
	}

	bad := t.TempDir()
	writeTestCompose(t, bad, "services:\n  x:\n    image: nginx\n    privileged: true\n")
	runner = &FakeDockerRunner{}
	if _, err := startTestStack(context.Background(), runner, pool, "", bad, state, uuid.NewString()); err == nil || len(runner.UpCalls) != 0 {
		t.Fatalf("a privileged test stack: err %v, up %v", err, runner.UpCalls)
	}
	if _, err := startTestStack(context.Background(), nil, pool, "", dir, state, uuid.NewString()); err == nil {
		t.Fatal("no runner, but a stack started")
	}
}

func TestRunTestsEnv(t *testing.T) {
	var out bytes.Buffer
	res, err := RunTests(context.Background(), nil, TestRunOptions{Level: "integration", Format: testreport.FormatRaw,
		Command: `echo "$COLONY_TEST_DB_PORT"`, Dir: t.TempDir(), Offline: true, Env: []string{"COLONY_TEST_DB_PORT=42001"}, Stdout: &out})
	if err != nil || res.Status != "passed" || out.String() != "42001\n" {
		t.Fatalf("env run = %+v, %v, %q", res, err, out.String())
	}
}

// A queued integration run with a compose.test.yaml starts the stack,
// gives the command its ports and removes the stack; a stack that does
// not start ends the run as an error without running the command.
func TestDrainTestQueueTestStack(t *testing.T) {
	dir, _ := twoCommitRepo(t)
	writeTestCompose(t, dir, testCompose)
	project := uuid.New()
	run := apispec.TestRun{Id: uuid.New(), ProjectId: &project, Level: "integration", Status: "queued",
		Command: `echo "db at $COLONY_TEST_HOST:$COLONY_TEST_DB_PORT"`}
	q := &fakeQueue{runs: []apispec.TestRun{run}, finished: map[string]string{}, exit: map[string]int{}}
	srv := httptest.NewServer(q)
	defer srv.Close()

	state := t.TempDir()
	runner := &FakeDockerRunner{}
	ps, err := NewPreviewSupervisor(nil, runner, nil, "", "42200-42299", discardLog())
	if err != nil {
		t.Fatal(err)
	}
	s := &Supervisor{Log: discardLog(), Cfg: Config{SandboxDir: filepath.Join(state, "sandbox")},
		host: &Client{BaseURL: srv.URL, Token: "colh_host"}, previews: ps}
	s.projectLocs = []ProjectLocation{{ProjectID: project.String(), Path: dir}}
	s.projectsScanned = true
	s.drainTestQueue(context.Background())

	q.mu.Lock()
	st, done := q.finished[run.Id.String()]
	q.mu.Unlock()
	if !done || st != "" {
		t.Fatalf("run finished %v %q", done, st)
	}
	if len(runner.UpCalls) != 1 || len(runner.DownCalls) != 1 {
		t.Fatalf("stack up %v, down %v", runner.UpCalls, runner.DownCalls)
	}
	b, _ := os.ReadFile(filepath.Join(state, "test-runs", run.Id.String()+".log"))
	if !strings.Contains(string(b), "db at 127.0.0.1:422") {
		t.Fatalf("the command did not get the stack's address: %q", b)
	}

	failing := apispec.TestRun{Id: uuid.New(), ProjectId: &project, Level: "e2e", Status: "queued", Command: "echo ran"}
	q.mu.Lock()
	q.runs = []apispec.TestRun{failing}
	q.mu.Unlock()
	runner.UpErr = errors.New("no docker")
	s.drainTestQueue(context.Background())
	q.mu.Lock()
	defer q.mu.Unlock()
	if st := q.finished[failing.Id.String()]; st != "error" {
		t.Fatalf("a run whose stack failed finished as %q, want error", st)
	}
	b, _ = os.ReadFile(filepath.Join(state, "test-runs", failing.Id.String()+".log"))
	if strings.Contains(string(b), "ran") || !strings.Contains(string(b), "could not start") {
		t.Fatalf("log of the failed stack run = %q", b)
	}
	if !slices.Contains(q.claimed, failing.Id.String()) {
		t.Fatalf("claimed = %v", q.claimed)
	}
}
