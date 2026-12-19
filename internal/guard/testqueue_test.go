// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"colonyhall/internal/apispec"
)

func twoCommitRepo(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	cleanupWritable(t, dir)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "v.txt"), []byte("one"), 0o600))
	run("add", "v.txt")
	run("commit", "-q", "-m", "one")
	first := run("rev-parse", "HEAD")
	must(os.WriteFile(filepath.Join(dir, "v.txt"), []byte("two"), 0o600))
	run("commit", "-q", "-am", "two")
	return dir, first
}

// A run at another commit gets a temporary worktree; the checkout itself
// is never switched, and the worktree is gone afterwards.
func TestCheckoutAt(t *testing.T) {
	dir, first := twoCommitRepo(t)
	ctx := context.Background()
	tmp := filepath.Join(t.TempDir(), "wt")

	for _, ref := range []string{"", "main"} {
		got, cleanup, err := checkoutAt(ctx, dir, ref, "", tmp)
		if err != nil || got != dir {
			t.Fatalf("ref %q: %q, %v; want the checkout itself", ref, got, err)
		}
		cleanup()
	}
	got, cleanup, err := checkoutAt(ctx, dir, "main", first, tmp)
	if err != nil || got != tmp {
		t.Fatalf("older commit: %q, %v", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(got, "v.txt")); string(b) != "one" {
		t.Fatalf("worktree content = %q, want the older commit", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "v.txt")); string(b) != "two" {
		t.Fatalf("the checkout moved: %q", b)
	}
	cleanup()
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("worktree left behind: %v", err)
	}
	// A dirty checkout is not used for a ref it is at: the run gets a
	// clean worktree.
	if err := os.WriteFile(filepath.Join(dir, "v.txt"), []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, cleanup, err = checkoutAt(ctx, dir, "main", "", tmp)
	if err != nil || got != tmp {
		t.Fatalf("dirty checkout: %q, %v", got, err)
	}
	cleanup()
	if _, _, err := checkoutAt(ctx, dir, "--upload-pack=x", "", tmp); err == nil {
		t.Fatal("an option as ref was accepted")
	}
	if _, _, err := checkoutAt(ctx, dir, "no-such-branch", "", tmp); err == nil {
		t.Fatal("an unknown ref was accepted")
	}
}

// fakeQueue serves the guard's host test-run routes.
type fakeQueue struct {
	mu       sync.Mutex
	runs     []apispec.TestRun
	claimed  []string
	cases    int
	finished map[string]string // run id → status sent ("" = derived)
	exit     map[string]int
}

func (f *fakeQueue) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer colh_host" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/host/test-runs"), "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/host/test-runs":
		_ = json.NewEncoder(w).Encode(apispec.TestRunList{TestRuns: f.runs})
	case len(parts) == 3 && parts[2] == "claim":
		for _, run := range f.runs {
			if run.Id.String() == parts[1] {
				f.claimed = append(f.claimed, parts[1])
				run.Status = "running"
				_ = json.NewEncoder(w).Encode(run)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	case len(parts) == 3 && parts[2] == "cases":
		var in apispec.ReportTestCasesRequest
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.cases += len(in.Cases)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"cases":[]}`))
	case len(parts) == 3 && parts[2] == "finish":
		var in apispec.FinishTestRunRequest
		_ = json.NewDecoder(r.Body).Decode(&in)
		st := ""
		if in.Status != nil {
			st = string(*in.Status)
		}
		f.finished[parts[1]] = st
		if in.ExitCode != nil {
			f.exit[parts[1]] = *in.ExitCode
		}
		_ = json.NewEncoder(w).Encode(apispec.TestRun{Id: uuid.MustParse(parts[1]), Status: "passed"})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// The guard claims each queued run, runs the project's command in its
// checkout and finishes it; a run of a project without a checkout here is
// finished as an error, not left queued.
func TestDrainTestQueue(t *testing.T) {
	dir, _ := twoCommitRepo(t)
	project, lost := uuid.New(), uuid.New()
	ok := apispec.TestRun{Id: uuid.New(), ProjectId: &project, Level: "unit", Status: "queued",
		Command: `printf '%s\n' '{"Action":"pass","Package":"p","Test":"TestA","Elapsed":0.1}'`, Format: "go-json"}
	nowhere := apispec.TestRun{Id: uuid.New(), ProjectId: &lost, Level: "unit", Status: "queued", Command: "true"}
	q := &fakeQueue{runs: []apispec.TestRun{ok, nowhere}, finished: map[string]string{}, exit: map[string]int{}}
	srv := httptest.NewServer(q)
	defer srv.Close()

	state := t.TempDir()
	s := &Supervisor{Log: discardLog(), Cfg: Config{SandboxDir: filepath.Join(state, "sandbox")},
		host: &Client{BaseURL: srv.URL, Token: "colh_host"}}
	s.projectLocs = []ProjectLocation{{ProjectID: project.String(), Path: dir}}
	s.projectsScanned = true
	s.drainTestQueue(context.Background())

	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.claimed) != 2 {
		t.Fatalf("claimed = %v, want both", q.claimed)
	}
	if st, done := q.finished[ok.Id.String()]; !done || st != "" || q.exit[ok.Id.String()] != 0 || q.cases != 1 {
		t.Fatalf("run in the checkout: finished %v %q, exit %d, cases %d", done, st, q.exit[ok.Id.String()], q.cases)
	}
	if st := q.finished[nowhere.Id.String()]; st != "error" {
		t.Fatalf("run without a checkout finished as %q, want error", st)
	}
	if b, err := os.ReadFile(filepath.Join(state, "test-runs", ok.Id.String()+".log")); err != nil || !strings.Contains(string(b), "TestA") {
		t.Fatalf("run log = %q, %v", b, err)
	}
}

// Before the first project scan the queue is left alone.
func TestDrainTestQueueWaitsForTheScan(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the queue was fetched before the projects were scanned")
	}))
	defer srv.Close()
	s := &Supervisor{Log: discardLog(), host: &Client{BaseURL: srv.URL, Token: "colh_host"}}
	s.drainTestQueue(context.Background())
}
