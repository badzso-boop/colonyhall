// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestColonyTestEnv(t *testing.T) {
	base := t.TempDir()
	optBinDir := filepath.Join(base, "opt", "colony", "bin")
	usrBinDir := filepath.Join(base, "usr", "bin")
	binDir := filepath.Join(base, "bin")
	sep := string(filepath.ListSeparator)
	basePath := usrBinDir + sep + binDir

	got := colonyTestEnv("http://srv:8280", "tok", filepath.Join(optBinDir, "colony"), basePath)
	want := []string{"COLONY_SERVER=http://srv:8280", "COLONY_TOKEN=tok", "PATH=" + optBinDir + sep + basePath}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// Already on PATH: PATH is left alone.
	got = colonyTestEnv("http://srv:8280", "tok", filepath.Join(usrBinDir, "colony"), basePath)
	if !slices.Equal(got, want[:2]) {
		t.Fatalf("on PATH: %v", got)
	}
	// os.Executable failed: the bare name, nothing to add.
	got = colonyTestEnv("http://srv:8280", "tok", "colony", "")
	if !slices.Equal(got, want[:2]) {
		t.Fatalf("bare name: %v", got)
	}
	optDir := filepath.Join(base, "opt")
	got = colonyTestEnv("http://srv:8280", "tok", filepath.Join(optDir, "colony"), "")
	if !slices.Contains(got, "PATH="+optDir) {
		t.Fatalf("empty PATH: %v", got)
	}
}

// TestDirectRunCanRunColonyTest: a Focus worker submits with a passed
// `colony test` run, which needs COLONY_SERVER and COLONY_TOKEN; the guard
// gave neither, so no agent could submit (live, P-2/1, 2026-12-16). A
// full-access run of either client gets both, with the agent's own token;
// a docs-only or sandboxed run (no terminals, no commands) gets neither.
func TestDirectRunCanRunColonyTest(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()

	run := func(t *testing.T, cfg AgentConfig, sandbox bool) []string {
		t.Helper()
		var seen DirectRequest
		ad := &directTestAdapter{}
		ad.impl = func(_ context.Context, req DirectRequest) (RunResult, error) {
			seen = req
			return RunResult{Text: "ok", SessionID: "s1", ConversationID: "c1"}, nil
		}
		cfg.HaltCheck = time.Hour
		agent := &Agent{
			Cfg:      cfg,
			Client:   &Client{BaseURL: ts.URL, Token: "col_agent_token", HTTP: ts.Client()},
			Adapter:  ad,
			StateDir: t.TempDir(),
			RootDir:  t.TempDir(),
			Sandbox:  sandbox,
			Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
			attempts: map[string]int{},
		}
		items := []Item{{ID: "it-1", AuthorKind: "human", ItemID: "m1", Channel: "eng", ChannelID: "chan-1", ThreadRootID: "root-1", Body: "do the task"}}
		if err := agent.handleDirect(context.Background(), items); err != nil {
			t.Fatal(err)
		}
		return seen.Env
	}
	has := func(env []string) bool {
		return slices.Contains(env, "COLONY_SERVER="+ts.URL) && slices.Contains(env, "COLONY_TOKEN=col_agent_token")
	}
	hasToken := func(env []string) bool {
		return slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, "COLONY_TOKEN=") })
	}

	t.Run("claude-code", func(t *testing.T) {
		if env := run(t, AgentConfig{Client: "claude-code", Mode: "direct", PermissionMode: "auto"}, false); !has(env) {
			t.Fatalf("env: %v", env)
		}
	})
	t.Run("antigravity", func(t *testing.T) {
		if env := run(t, AgentConfig{Client: "antigravity"}, false); !has(env) {
			t.Fatalf("env: %v", env)
		}
	})
	t.Run("docs-only", func(t *testing.T) {
		env := run(t, AgentConfig{Client: "claude-code", Mode: "direct", PermissionMode: "auto", WriteScope: WriteScopeDocs}, false)
		if hasToken(env) {
			t.Fatalf("a docs-only run got a token: %v", env)
		}
	})
	t.Run("sandboxed", func(t *testing.T) {
		if env := run(t, AgentConfig{Client: "claude-code", Mode: "direct", PermissionMode: "auto"}, true); hasToken(env) {
			t.Fatalf("a sandboxed run got a token: %v", env)
		}
	})
}

// TestAntigravityDirectPassesEnv: agy dropped DirectRequest.Env, so the
// guard's COLONY_* variables never reached it.
func TestAntigravityDirectPassesEnv(t *testing.T) {
	var f fakeRunner
	a := &Antigravity{Run: f.run}
	f.stdout = `{"status":"SUCCESS","response":"ok","conversation_id":"c1"}`
	if _, err := a.Direct(context.Background(), DirectRequest{Prompt: "p", Dir: "/x", Env: []string{"COLONY_TOKEN=tok"}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.env, "COLONY_TOKEN=tok") {
		t.Fatalf("env not passed: %d entries", len(f.env))
	}
	if !slices.ContainsFunc(f.env, func(e string) bool { return strings.HasPrefix(e, "PATH=") }) {
		t.Fatal("the guard's own environment must be kept")
	}
}
