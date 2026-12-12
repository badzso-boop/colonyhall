// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGuardSession_InjectReaskStaleAndFailed(t *testing.T) {
	var (
		mu             sync.Mutex
		version        = 1
		staleCalled    bool
		failedCalled   bool
		failedErrorID  string
		ensureCalled   bool
		prompts        []string
		resumes        []bool
		sessionBlock   = "<colonyhall_session name=\"fix-oauth-callback-prod\" version=\"1\" status=\"active\">\nGoal: Fix OAuth\n</colonyhall_session>"
		readOnlyMirror = "<!-- read-only, use session_state_set -->\n# Session: fix-oauth-callback-prod"
	)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/version":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{"focus": true}})
		case r.URL.Path == "/api/v1/sessions/context":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session": map[string]any{
					"id":              "sess-1",
					"name":            "fix-oauth-callback-prod",
					"status":          "active",
					"current_version": version,
				},
				"prompt_block": sessionBlock,
				"read_only_md": readOnlyMirror,
			})
		case r.URL.Path == "/api/v1/sessions/ensure":
			ensureCalled = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session": map[string]any{"id": "sess-1", "name": "fix-oauth-callback-prod", "current_version": version},
			})
		case r.URL.Path == "/api/v1/sessions/sess-1/stale":
			staleCalled = true
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sess-1", "stale": true})
		case r.URL.Path == "/api/v1/sessions/sess-1/run-failed":
			failedCalled = true
			var body struct {
				ErrorID string `json:"error_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			failedErrorID = body.ErrorID
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "log-1"})
		case strings.HasSuffix(r.URL.Path, "/api/v1/agent/instructions"):
			_ = json.NewEncoder(w).Encode(map[string]any{"version": 1, "text": "Rules"})
		case strings.HasSuffix(r.URL.Path, "/inbox/ack"):
			_ = json.NewEncoder(w).Encode(map[string]any{"acked": 1})
		case strings.HasSuffix(r.URL.Path, "/messages"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "msg-reply"})
		case strings.HasSuffix(r.URL.Path, "/runs"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "run-42"})
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer ts.Close()

	// 1. Agent does NOT update state -> guard re-asks once -> agent still does not update -> stale=true.
	callCount := 0
	cc := &ClaudeCode{
		hasAppendPromptChecked: true,
		hasAppendPrompt:        true,
		Run: func(ctx context.Context, dir, name string, args, env []string) ([]byte, []byte, error) {
			mu.Lock()
			callCount++
			p, _ := flagValue(args, "-p")
			prompts = append(prompts, p)
			_, hasResume := flagValue(args, "--resume")
			resumes = append(resumes, hasResume)
			mu.Unlock()
			return []byte(`{"type":"result","result":"**Result:** Done.\n**Changes:**\n1. Checked code","session_id":"s-1"}`), nil, nil
		},
	}

	agent := &Agent{
		Cfg:      AgentConfig{Client: "claude-code", Name: "coder-1", HaltCheck: time.Hour},
		Client:   &Client{BaseURL: ts.URL, Token: "tok", HTTP: ts.Client()},
		Adapter:  cc,
		StateDir: t.TempDir(),
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		attempts: map[string]int{},
	}

	item1 := []Item{{ID: "it-1", AuthorKind: "human", ItemID: "m1", Channel: "general", ChannelID: "c1", Body: "check oauth"}}
	if err := agent.handleDirect(context.Background(), item1); err != nil {
		t.Fatal(err)
	}
	if callCount != 2 {
		t.Fatalf("expected initial run + 1 re-ask = 2 calls, got %d", callCount)
	}
	if !strings.Contains(prompts[0], "<colonyhall_session") {
		t.Fatalf("expected <colonyhall_session> in prompt 0, got:\n%s", prompts[0])
	}
	if prompts[1] != ReaskSessionPrompt || !resumes[1] {
		t.Fatalf("expected re-ask prompt with resume=true, got prompt=%q resume=%v", prompts[1], resumes[1])
	}
	if !ensureCalled || !staleCalled {
		t.Fatalf("expected ensure=%v and stale=%v", ensureCalled, staleCalled)
	}

	// 2. Next run: agent updates state on first call -> NO re-ask, NOT stale, <colonyhall_session> still injected!
	mu.Lock()
	staleCalled = false
	ensureCalled = false
	prompts = nil
	callCount = 0
	mu.Unlock()

	cc.Run = func(ctx context.Context, dir, name string, args, env []string) ([]byte, []byte, error) {
		mu.Lock()
		callCount++
		p, _ := flagValue(args, "-p")
		prompts = append(prompts, p)
		version++ // simulate MCP session_state_set during run
		mu.Unlock()
		return []byte(`{"type":"result","result":"**Result:** Updated.\n**Changes:**\n1. Fixed bug","session_id":"s-1"}`), nil, nil
	}
	item2 := []Item{{ID: "it-2", AuthorKind: "human", ItemID: "m2", ThreadRootID: "m1", Channel: "general", ChannelID: "c1", Body: "continue"}}
	if err := agent.handleDirect(context.Background(), item2); err != nil {
		t.Fatal(err)
	}
	if callCount != 1 {
		t.Fatalf("expected 1 call when state updated, got %d", callCount)
	}
	if staleCalled {
		t.Fatalf("did not expect stale when state updated")
	}
	if !strings.Contains(prompts[0], "<colonyhall_session") {
		t.Fatalf("expected <colonyhall_session> injected on resumed run too")
	}

	// 3. Failed run -> records run_failed log entry, does not invent state.
	cc.Run = func(ctx context.Context, dir, name string, args, env []string) ([]byte, []byte, error) {
		return nil, nil, errors.New("boom")
	}
	item3 := []Item{{ID: "it-3", AuthorKind: "human", ItemID: "m3", ThreadRootID: "m1", Channel: "general", ChannelID: "c1", Body: "fail"}}
	if err := agent.handleDirect(context.Background(), item3); err == nil {
		t.Fatal("expected error from failing run")
	}
	if !failedCalled {
		t.Fatalf("expected RecordSessionRunFailed to be called on failed run; errorID=%q", failedErrorID)
	}
}

func TestWriteReadOnlySessionMirror(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "<!-- read-only, use session_state_set -->\n# Session: fix-oauth-callback-prod"
	if err := WriteReadOnlySessionMirror(dir, content); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".colony", "session.md"))
	if err != nil || string(got) != content {
		t.Fatalf("unexpected mirror content: %q err=%v", string(got), err)
	}
	excl, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil || !strings.Contains(string(excl), ".colony/") {
		t.Fatalf("expected .colony/ in .git/info/exclude, got %q err=%v", string(excl), err)
	}
	// Idempotent second call does not duplicate .colony/.
	if err := WriteReadOnlySessionMirror(dir, content); err != nil {
		t.Fatal(err)
	}
	excl2, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if strings.Count(string(excl2), ".colony/") != 1 {
		t.Fatalf("expected .colony/ once in exclude, got %q", string(excl2))
	}
}
