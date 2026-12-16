// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWithBackgroundWorkHint(t *testing.T) {
	if WithBackgroundWorkHint("rules", false) != "rules" {
		t.Fatal("hint added to a run without colony-terminal")
	}
	if got := WithBackgroundWorkHint("# Rules\n", true); got != "# Rules\n\n"+BackgroundWorkHint {
		t.Fatalf("got %q", got)
	}
	if WithBackgroundWorkHint("  ", true) != BackgroundWorkHint {
		t.Fatal("empty rules: want the hint alone")
	}
	for _, want := range []string{"term_start", "foreground", "Never end a run saying you are waiting"} {
		if !strings.Contains(BackgroundWorkHint, want) {
			t.Fatalf("hint lacks %q", want)
		}
	}
}

func rulesServer(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/v1/agent/instructions"):
			_ = json.NewEncoder(w).Encode(map[string]any{"version": 1, "text": "Shared Rules"})
		case strings.HasSuffix(r.URL.Path, "/inbox/ack"):
			_ = json.NewEncoder(w).Encode(map[string]any{"acked": 1})
		case strings.HasSuffix(r.URL.Path, "/messages"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "msg-reply"})
		case strings.HasSuffix(r.URL.Path, "/runs"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "run-1"})
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

// The hint goes with the colony-terminal server: a normal run gets both, a
// docs-only run neither.
func TestBackgroundWorkHint_FollowsTerminalServer(t *testing.T) {
	ts := rulesServer(t)
	for _, tc := range []struct {
		name     string
		scope    string
		wantHint bool
	}{{"normal", "", true}, {"docs-only", WriteScopeDocs, false}} {
		t.Run(tc.name, func(t *testing.T) {
			var seen DirectRequest
			var mcpDoc mcpConfigDoc
			ad := &directTestAdapter{}
			ad.impl = func(_ context.Context, req DirectRequest) (RunResult, error) {
				seen = req
				if raw, err := os.ReadFile(req.MCPConfigPath); err == nil {
					_ = json.Unmarshal(raw, &mcpDoc)
				}
				return RunResult{Text: "ok", SessionID: "sess-1"}, nil
			}
			agent := &Agent{
				Cfg:      AgentConfig{Client: "claude-code", Mode: "direct", Approvals: "chat", WriteScope: tc.scope, PermissionMode: "auto", HaltCheck: time.Hour},
				Client:   &Client{BaseURL: ts.URL, Token: "t", HTTP: ts.Client()},
				Adapter:  ad,
				StateDir: t.TempDir(),
				RootDir:  t.TempDir(),
				Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
				attempts: map[string]int{},
			}
			items := []Item{{ID: "it-1", AuthorKind: "human", ItemID: "m1", Channel: "eng", ChannelID: "chan-1", ThreadRootID: "root-1", Body: "go"}}
			if err := agent.handleDirect(context.Background(), items); err != nil {
				t.Fatal(err)
			}
			_, terminal := mcpDoc.MCPServers["colony-terminal"]
			hint := strings.Contains(seen.Rules, BackgroundWorkHint)
			if terminal != tc.wantHint || hint != tc.wantHint {
				t.Fatalf("terminal server=%v hint=%v, want both %v", terminal, hint, tc.wantHint)
			}
			if !strings.HasPrefix(seen.Rules, "Shared Rules") {
				t.Fatalf("rules lost the server's text: %q", seen.Rules)
			}
		})
	}
}

// An agy conversation that got its rules before the hint existed (same
// server rules version) gets them again once, with the hint.
func TestBackgroundWorkHint_ResentToOlderAgyConversation(t *testing.T) {
	ts := rulesServer(t)
	var lastArgs []string
	var f fakeRunner
	f.stdout = `{"status":"SUCCESS","response":"ok","conversation_id":"conv-1"}`
	stateDir := t.TempDir()
	agent := &Agent{
		Cfg:    AgentConfig{Client: "antigravity", Name: "agybot", HaltCheck: time.Hour},
		Client: &Client{BaseURL: ts.URL, Token: "tok", HTTP: ts.Client()},
		Adapter: &Antigravity{Run: func(ctx context.Context, dir, name string, args, env []string) ([]byte, []byte, error) {
			lastArgs = slices.Clone(args)
			return f.run(ctx, dir, name, args, env)
		}},
		StateDir: stateDir,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		attempts: map[string]int{},
	}
	ctx := context.Background()
	run := func(id string) string {
		t.Helper()
		items := []Item{{ID: "it-" + id, AuthorKind: "human", ItemID: id, ThreadRootID: "m1", Channel: "dev", ChannelID: "c1", Body: "go on"}}
		if err := agent.handleDirect(ctx, items); err != nil {
			t.Fatal(err)
		}
		p, _ := flagValue(lastArgs, "-p")
		return p
	}
	if p := run("m1"); !strings.Contains(p, BackgroundWorkHint) {
		t.Fatalf("first run: want the hint in the rules, got:\n%s", p)
	}
	// The state an older guard left: same version, no hash of the text.
	stFile := stateDir + "/direct_state.json"
	st, err := LoadDirectState(stFile)
	if err != nil {
		t.Fatal(err)
	}
	delete(st.RulesHashes, "m1")
	if err := st.Save(stFile); err != nil {
		t.Fatal(err)
	}
	if p := run("m2"); !strings.Contains(p, "<colonyhall_rules") || !strings.Contains(p, BackgroundWorkHint) {
		t.Fatalf("older conversation: want the rules sent again with the hint, got:\n%s", p)
	}
	if p := run("m3"); strings.Contains(p, "<colonyhall_rules") {
		t.Fatalf("unchanged rules: want none sent, got:\n%s", p)
	}
}

// The run report says whether a colony-terminal terminal of the agent still
// runs in the run's conversation: the server does not nudge it then.
func TestTerminalRunningIn(t *testing.T) {
	tm := NewTerminalManager(t.TempDir(), nil, t.TempDir())
	put := func(name, channel, thread string, finished bool) {
		t.Helper()
		m := &TerminalMeta{Handle: "coder", Name: name, ChannelID: channel, ThreadRootID: thread, StartedAt: time.Now()}
		if finished {
			at := time.Now()
			m.FinishedAt = &at
		}
		if err := os.MkdirAll(tm.terminalDir("coder", name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := tm.saveMetaLocked(m); err != nil {
			t.Fatal(err)
		}
	}
	put("tests", "c1", "t1", false)
	put("old", "c1", "t2", true)
	put("chan", "c2", "", false)
	a := &Agent{Cfg: AgentConfig{Name: "coder"}, Terminals: tm}
	for _, c := range []struct {
		channel, thread string
		want            bool
	}{{"c1", "t1", true}, {"c1", "t2", false}, {"c1", "t3", false}, {"c2", "", true}, {"c1", "", false}} {
		if got := a.terminalRunningIn(c.channel, c.thread); got != c.want {
			t.Errorf("%s/%s: %v, want %v", c.channel, c.thread, got, c.want)
		}
	}
	if (&Agent{Cfg: AgentConfig{Name: "coder"}}).terminalRunningIn("c1", "t1") {
		t.Error("no terminal manager: want false")
	}
}
