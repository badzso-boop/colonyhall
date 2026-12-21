// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMain(m *testing.M) {
	if os.Getenv("COLONY_TEST_STDIO_MCP") == "1" {
		runFakeStdioMCP()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runFakeStdioMCP() {
	if sec := os.Getenv("MY_SECRET"); sec != "" {
		fmt.Fprintf(os.Stderr, "startup log leaked=%s\n", sec)
	}
	if os.Getenv("CRASH_ON_START") == "1" {
		fmt.Fprintln(os.Stderr, "fatal crash on startup")
		os.Exit(2)
	}
	type echoIn struct {
		Text string `json:"text"`
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "test-stdio-mcp", Version: "1.0.0"}, nil)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "echo",
		Description: "Echo input text",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "echo:" + in.Text}}}, nil, nil
	})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "dump_env",
		Description: "Return child environment variables",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Join(os.Environ(), "\n")}}}, nil, nil
	})
	_ = s.Run(context.Background(), &mcp.StdioTransport{})
}

func waitMCPState(t *testing.T, mgr *MCPManager, id, want string, timeout time.Duration) MCPServerReport {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, r := range mgr.Report() {
			if r.ConnectorID == id && r.State == want {
				return r
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s state=%q; report=%+v", id, want, mgr.Report())
	return MCPServerReport{}
}

func TestMCPManagerListCallCleanEnvAndRedactLogs(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Put a sensitive guard env var into the parent process; child must NOT inherit it.
	t.Setenv("GUARD_HOST_SECRET_TOKEN", "do-not-inherit-this-value")

	const secretVal = "super-secret-env-value-98765"
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:          true,
		AllowUnsandboxed: true,
		FetchSecrets: func(_ context.Context, connectorID string) (map[string]string, error) {
			return map[string]string{"MY_SECRET": secretVal}, nil
		},
		Backoff: func(int) time.Duration { return 5 * time.Millisecond },
	})
	defer mgr.StopAll()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr.Reconcile(ctx, []HostMCPServer{{
		ConnectorID:   "conn-1",
		Slug:          "local",
		Command:       exe,
		Args:          []string{},
		Env:           map[string]string{"COLONY_TEST_STDIO_MCP": "1", "MY_PLAIN": "hello"},
		SecretEnvKeys: []string{"MY_SECRET"},
		Sandbox:       false,
		Revision:      "rev1",
	}})

	waitMCPState(t, mgr, "conn-1", mcpStateRunning, 5*time.Second)

	// 1. List tools.
	tools, err := mgr.ListTools(ctx, "conn-1")
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %+v", tools)
	}

	// 2. Call echo tool.
	text, isErr, err := mgr.CallTool(ctx, "conn-1", "echo", map[string]any{"text": "world"})
	if err != nil || isErr || text != "echo:world" {
		t.Fatalf("CallTool echo: text=%q isErr=%v err=%v", text, isErr, err)
	}

	// 3. Verify guard env is NOT inherited, while own plain env IS passed and secret env is redacted from output.
	envOut, isErr, err := mgr.CallTool(ctx, "conn-1", "dump_env", nil)
	if err != nil || isErr {
		t.Fatalf("CallTool dump_env: %v", err)
	}
	if strings.Contains(envOut, "GUARD_HOST_SECRET_TOKEN") || strings.Contains(envOut, "colh_must_never_inherit") {
		t.Fatalf("child inherited guard environment:\n%s", envOut)
	}
	if !strings.Contains(envOut, "MY_PLAIN=hello") {
		t.Fatalf("child missing own plain env:\n%s", envOut)
	}
	if strings.Contains(envOut, secretVal) {
		t.Fatalf("secret env value leaked in tool output:\n%s", envOut)
	}

	// 4. Verify stderr logs redacted the secret value.
	deadline := time.Now().Add(2 * time.Second)
	var rep MCPServerReport
	for time.Now().Before(deadline) {
		for _, r := range mgr.Report() {
			if r.ConnectorID == "conn-1" && len(r.Stderr) > 0 {
				rep = r
			}
		}
		if len(rep.Stderr) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	joined := strings.Join(rep.Stderr, "\n")
	if !strings.Contains(joined, "startup log leaked=[secret]") || strings.Contains(joined, secretVal) {
		t.Fatalf("expected redacted stderr log, got: %q", joined)
	}
}

func TestMCPManagerCrashRestartLimit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:          true,
		AllowUnsandboxed: true,
		Backoff:          func(int) time.Duration { return 5 * time.Millisecond },
	})
	defer mgr.StopAll()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr.Reconcile(ctx, []HostMCPServer{{
		ConnectorID: "crash-1",
		Slug:        "crashy",
		Command:     exe,
		Env:         map[string]string{"COLONY_TEST_STDIO_MCP": "1", "CRASH_ON_START": "1"},
		Sandbox:     false,
		Revision:    "rev1",
	}})

	rep := waitMCPState(t, mgr, "crash-1", mcpStateCrashed, 10*time.Second)
	if rep.State != mcpStateCrashed {
		t.Fatalf("expected crashed state, got %+v", rep)
	}
	mgr.mu.Lock()
	inst := mgr.servers["crash-1"]
	mgr.mu.Unlock()
	inst.mu.Lock()
	nRestarts := len(inst.restarts)
	inst.mu.Unlock()
	if nRestarts != mcpMaxRestarts {
		t.Fatalf("expected %d restarts before giving up, got %d", mcpMaxRestarts, nRestarts)
	}
}

func TestMCPManagerDisabledRefuses(t *testing.T) {
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:          false,
		AllowUnsandboxed: true,
	})
	defer mgr.StopAll()

	mgr.Reconcile(context.Background(), []HostMCPServer{{
		ConnectorID: "disabled-1",
		Slug:        "local",
		Command:     "echo",
		Sandbox:     false,
		Revision:    "rev1",
	}})
	rep := waitMCPState(t, mgr, "disabled-1", mcpStateRefused, time.Second)
	if !strings.Contains(rep.Error, "disabled") {
		t.Fatalf("unexpected refused error: %+v", rep)
	}
	if _, err := mgr.ListTools(context.Background(), "disabled-1"); err == nil || !strings.Contains(err.Error(), "refused by the machine") {
		t.Fatalf("expected refused error from ListTools, got %v", err)
	}
}

func TestMCPManagerUnsandboxedWithoutAllowRefuses(t *testing.T) {
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:          true,
		AllowUnsandboxed: false,
	})
	defer mgr.StopAll()

	mgr.Reconcile(context.Background(), []HostMCPServer{{
		ConnectorID: "unsandboxed-1",
		Slug:        "local",
		Command:     "echo",
		Sandbox:     false,
		Revision:    "rev1",
	}})
	rep := waitMCPState(t, mgr, "unsandboxed-1", mcpStateRefused, time.Second)
	if !strings.Contains(rep.Error, "allow_unsandboxed") {
		t.Fatalf("unexpected refused error: %+v", rep)
	}
	if _, _, err := mgr.CallTool(context.Background(), "unsandboxed-1", "ping", nil); err == nil || !strings.Contains(err.Error(), "refused by the machine") {
		t.Fatalf("expected refused error from CallTool, got %v", err)
	}
}

func TestMCPManagerBuildSandboxedCommandHidesSecrets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bubblewrap sandbox is Linux-only")
	}
	base := t.TempDir()
	colonyBin := filepath.Join(base, "colony")
	if err := os.WriteFile(colonyBin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	mgr := NewMCPManager(MCPManagerConfig{
		Enabled:  true,
		StateDir: filepath.Join(base, "state"),
		Sandbox: &Sandbox{
			Bwrap:     "/usr/bin/bwrap",
			Home:      home,
			Root:      filepath.Join(base, "sandbox-root"),
			ColonyBin: colonyBin,
		},
	})
	const secretVal = "super-secret-bwrap-env-value-42"
	envSlice := []string{"MY_PLAIN=hello", "MY_SECRET=" + secretVal}

	cases := []struct {
		name      string
		network   []string
		wantProxy bool
	}{
		{name: "no-network", network: nil, wantProxy: false},
		{name: "with-network", network: []string{"api.example.com:443"}, wantProxy: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, proxy, err := mgr.buildSandboxedCommand(context.Background(), HostMCPServer{
				ConnectorID: "conn-" + tc.name,
				Slug:        "srv",
				Command:     "/usr/bin/node",
				Args:        []string{"server.js"},
				Sandbox:     true,
				Network:     tc.network,
			}, "/usr/bin/node", []string{"server.js"}, envSlice, "")
			if err != nil {
				t.Fatalf("buildSandboxedCommand: %v", err)
			}
			if proxy != nil {
				defer func() { _ = proxy.Close() }()
			}
			for _, arg := range cmd.Args {
				if strings.Contains(arg, secretVal) {
					t.Fatalf("secret value leaked into cmd.Args: %v", cmd.Args)
				}
				if arg == "--setenv" || arg == "--clearenv" {
					t.Fatalf("unexpected %s in cmd.Args: %v", arg, cmd.Args)
				}
			}
			if !slices.Contains(cmd.Env, "MY_SECRET="+secretVal) {
				t.Fatalf("expected MY_SECRET in cmd.Env, got %v", cmd.Env)
			}
			if !slices.Contains(cmd.Env, "MY_PLAIN=hello") {
				t.Fatalf("expected MY_PLAIN in cmd.Env, got %v", cmd.Env)
			}
			hasProxy := slices.Contains(cmd.Env, "HTTPS_PROXY=http://127.0.0.1:3128")
			if hasProxy != tc.wantProxy {
				t.Fatalf("HTTPS_PROXY present=%v, want %v (env=%v)", hasProxy, tc.wantProxy, cmd.Env)
			}
		})
	}

	// Commands inside $HOME fail immediately with an actionable explanation.
	homeCmd := filepath.Join(home, ".nvm", "versions", "node", "bin", "npx")
	_, _, err := mgr.buildSandboxedCommand(context.Background(), HostMCPServer{
		ConnectorID: "conn-home",
		Slug:        "homecmd",
		Command:     homeCmd,
		Sandbox:     true,
	}, homeCmd, nil, envSlice, "")
	if err == nil || !strings.Contains(err.Error(), "home directory") {
		t.Fatalf("expected clear home-directory sandbox error, got %v", err)
	}
}
