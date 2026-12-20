// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// cleanupWritable clears read-only bits before t.TempDir() cleanup on Windows
// (git marks .git/objects/* files read-only, which makes os.RemoveAll fail).
func cleanupWritable(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		return
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				_ = os.Chmod(p, 0o644)
			}
			return nil
		})
	})
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cleanupWritable(t, dir)
	repoDir := filepath.Join(dir, "myrepo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s failed: %v: %s", strings.Join(args, " "), err, string(out))
		}
	}

	git("init", "-b", "main")
	git("config", "user.name", "Test Runner")
	git("config", "user.email", "test@example.com")

	readme := filepath.Join(repoDir, "README.md")
	if err := os.WriteFile(readme, []byte("# My Repo\nInitial content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "README.md")
	git("commit", "-m", "initial commit")

	return repoDir
}

func TestEnsureWorktree_CreationAndReuse(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)

	// Record main repo state
	mainHeadBefore, err := gitExec(ctx, repoDir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	mainBranchBefore, err := gitExec(ctx, repoDir, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	mainStatusBefore, err := gitExec(ctx, repoDir, "status", "--porcelain")
	if err != nil {
		t.Fatal(err)
	}

	// 1. First creation
	wtPath, branch, err := EnsureWorktree(ctx, repoDir, "agent-claude")
	if err != nil {
		t.Fatalf("EnsureWorktree failed: %v", err)
	}

	expectedPath := filepath.Join(repoDir+"-worktrees", "agent-claude")
	if wtPath != expectedPath {
		t.Errorf("expected path %s, got %s", expectedPath, wtPath)
	}
	expectedBranch := "colony/agent-claude/work"
	if branch != expectedBranch {
		t.Errorf("expected branch %s, got %s", expectedBranch, branch)
	}

	// Verify worktree exists and is on the branch
	wtBranch, err := gitExec(ctx, wtPath, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		t.Fatalf("failed to get worktree branch: %v", err)
	}
	if wtBranch != expectedBranch {
		t.Errorf("worktree is on branch %s, want %s", wtBranch, expectedBranch)
	}

	// Verify main tree was completely untouched
	mainHeadAfter, err := gitExec(ctx, repoDir, "rev-parse", "HEAD")
	if err != nil || mainHeadAfter != mainHeadBefore {
		t.Errorf("main HEAD changed: before=%s after=%s", mainHeadBefore, mainHeadAfter)
	}
	mainBranchAfter, err := gitExec(ctx, repoDir, "symbolic-ref", "--short", "HEAD")
	if err != nil || mainBranchAfter != mainBranchBefore {
		t.Errorf("main branch changed: before=%s after=%s", mainBranchBefore, mainBranchAfter)
	}
	mainStatusAfter, err := gitExec(ctx, repoDir, "status", "--porcelain")
	if err != nil || mainStatusAfter != mainStatusBefore {
		t.Errorf("main status changed: before=%s after=%s", mainStatusBefore, mainStatusAfter)
	}

	// 2. Reuse existing worktree
	wtPath2, branch2, err := EnsureWorktree(ctx, repoDir, "agent-claude")
	if err != nil {
		t.Fatalf("EnsureWorktree reuse failed: %v", err)
	}
	if wtPath2 != wtPath || branch2 != branch {
		t.Errorf("reused worktree mismatch: got (%s, %s), want (%s, %s)", wtPath2, branch2, wtPath, branch)
	}

	// 3. Make a commit in worktree and ensure main repo remains untouched
	fileInWt := filepath.Join(wtPath, "feature.txt")
	if err := os.WriteFile(fileInWt, []byte("feature work"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, wtPath, "add", "feature.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, wtPath, "commit", "-m", "work in progress"); err != nil {
		t.Fatal(err)
	}

	mainStatusAfterCommit, err := gitExec(ctx, repoDir, "status", "--porcelain")
	if err != nil || mainStatusAfterCommit != "" {
		t.Errorf("main repo dirty after worktree commit: %s", mainStatusAfterCommit)
	}
	mainHeadAfterCommit, err := gitExec(ctx, repoDir, "rev-parse", "HEAD")
	if err != nil || mainHeadAfterCommit != mainHeadBefore {
		t.Errorf("main HEAD changed after worktree commit: before=%s after=%s", mainHeadBefore, mainHeadAfterCommit)
	}
}

func TestEnsureWorktree_MaliciousHookIgnored(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)

	// Create a malicious hook in .git/hooks/post-checkout
	hooksDir := filepath.Join(repoDir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	markerFile := filepath.Join(t.TempDir(), "malicious_hook_executed.marker")
	hookScript := "#!/bin/sh\ntouch " + markerFile + "\n"
	postCheckout := filepath.Join(hooksDir, "post-checkout")
	if err := os.WriteFile(postCheckout, []byte(hookScript), 0o755); err != nil {
		t.Fatal(err)
	}

	// Configure repo to use core.hooksPath
	cmd := exec.Command("git", "config", "core.hooksPath", hooksDir)
	cmd.Dir = repoDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git config failed: %v: %s", err, string(out))
	}

	// Run EnsureWorktree
	wtPath, branch, err := EnsureWorktree(ctx, repoDir, "agent-malicious")
	if err != nil {
		t.Fatalf("EnsureWorktree failed: %v", err)
	}
	if branch != "colony/agent-malicious/work" {
		t.Fatalf("unexpected branch: %s", branch)
	}
	_ = wtPath

	// Verify the hook never ran
	if _, err := os.Stat(markerFile); err == nil {
		t.Fatalf("MALICIOUS HOOK WAS EXECUTED! Guard failed to bypass hooks")
	}
}

func TestEnsureWorktree_NotAGitRepo(t *testing.T) {
	ctx := context.Background()
	emptyDir := t.TempDir()

	_, _, err := EnsureWorktree(ctx, emptyDir, "agent-foo")
	if err == nil {
		t.Fatalf("expected error for non-git directory, got nil")
	}
	if !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("expected 'not a git repository' error, got %v", err)
	}
}

func TestSupervisor_WorktreeOutsideRootsRefused(t *testing.T) {
	ctx := context.Background()
	rootsDir := t.TempDir()
	outsideDir := t.TempDir()

	// Init git repo outside machine roots
	outsideRepo := filepath.Join(outsideDir, "foreign-repo")
	if err := os.MkdirAll(outsideRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Dir = outsideRepo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v: %s", err, string(out))
	}

	s := &Supervisor{
		Cfg:   Config{Roots: []string{rootsDir}, SandboxDir: filepath.Join(rootsDir, "sb"), AllowUnsandboxed: true},
		roots: []string{rootsDir},
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	cfg := HostConfig{
		Version: "v1",
		Agents: []HostAgent{
			{
				AgentID:      "11111111-1111-1111-1111-111111111111",
				Handle:       "worker-agent",
				Client:       "claude-code",
				Mode:         "direct",
				WorktreeRepo: outsideRepo,
				Sandbox:      false,
			},
		},
	}

	s.reconcile(ctx, cfg)

	// Agent must NOT be started
	if len(s.agents) != 0 {
		t.Fatalf("expected 0 running agents, got %d", len(s.agents))
	}
	// Rejection must be reported
	if len(s.rejected) != 1 {
		t.Fatalf("expected 1 rejected path, got %d", len(s.rejected))
	}
	if s.rejected[0].AgentID != "11111111-1111-1111-1111-111111111111" {
		t.Errorf("rejected agent mismatch: %+v", s.rejected[0])
	}
	if !strings.Contains(s.rejected[0].Reason, "outside the root folders") {
		t.Errorf("expected outside roots reason, got %q", s.rejected[0].Reason)
	}
}

func TestSupervisor_WorktreeReconcileAndReport(t *testing.T) {
	ctx := context.Background()
	rootsDir := t.TempDir()
	cleanupWritable(t, rootsDir)
	repoDir := filepath.Join(rootsDir, "local-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Dir = repoDir
	_ = cmd.Run()
	cmd = exec.Command("git", "config", "user.name", "Tester")
	cmd.Dir = repoDir
	_ = cmd.Run()
	cmd = exec.Command("git", "config", "user.email", "test@test.com")
	cmd.Dir = repoDir
	_ = cmd.Run()
	_ = os.WriteFile(filepath.Join(repoDir, "init.txt"), []byte("init"), 0o644)
	cmd = exec.Command("git", "add", "init.txt")
	cmd.Dir = repoDir
	_ = cmd.Run()
	cmd = exec.Command("git", "commit", "-m", "init")
	cmd.Dir = repoDir
	_ = cmd.Run()

	agentID := "22222222-2222-2222-2222-222222222222"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "tok", "expires_at": time.Now().Add(time.Hour)})
		case strings.HasSuffix(r.URL.Path, "/me"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": agentID, "handle": "coder", "state": "active"})
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()

	s := &Supervisor{
		Cfg:        Config{Server: ts.URL, Roots: []string{rootsDir}, SandboxDir: filepath.Join(rootsDir, "sb"), AllowUnsandboxed: true},
		host:       &Client{BaseURL: ts.URL, Token: "host-tok", HTTP: ts.Client()},
		roots:      []string{rootsDir},
		agents:     map[string]*managed{},
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewAdapter: func(ac AgentConfig) Adapter { return &ClaudeCode{} },
	}

	cfg := HostConfig{
		Version: "v1",
		Agents: []HostAgent{
			{
				AgentID:      "22222222-2222-2222-2222-222222222222",
				Handle:       "coder",
				Client:       "claude-code",
				Mode:         "direct",
				WorktreeRepo: repoDir,
				Sandbox:      false,
			},
		},
	}

	s.reconcile(ctx, cfg)

	if len(s.rejected) != 0 {
		t.Fatalf("unexpected rejections: %+v", s.rejected)
	}
	if len(s.worktrees) != 1 {
		t.Fatalf("expected 1 worktree in supervisor, got %d", len(s.worktrees))
	}
	wt := s.worktrees[0]
	if wt.AgentID != "22222222-2222-2222-2222-222222222222" {
		t.Errorf("agent id mismatch: %s", wt.AgentID)
	}
	if wt.Branch != "colony/coder/work" {
		t.Errorf("branch mismatch: %s", wt.Branch)
	}
	expectedWTPath := filepath.Join(repoDir+"-worktrees", "coder")
	if !samePath(wt.Path, expectedWTPath) {
		t.Errorf("path mismatch: got %s, want %s", wt.Path, expectedWTPath)
	}

	// Verify agent configuration
	m := s.agents["22222222-2222-2222-2222-222222222222"]
	if m == nil {
		t.Fatal("agent not started")
	}
	if !samePath(m.agent.RootDir, expectedWTPath) {
		t.Errorf("agent root dir should be worktree path: got %s, want %s", m.agent.RootDir, expectedWTPath)
	}
	if m.agent.WorktreeBranch != "colony/coder/work" {
		t.Errorf("agent WorktreeBranch mismatch: got %s", m.agent.WorktreeBranch)
	}

	// Stop supervisor
	s.stopAll()
}

func TestDirectPrompt_WithWorktreeBranch(t *testing.T) {
	items := []Item{
		{ID: "i1", Channel: "general", Author: "norbi", Body: "Please fix bug"},
	}

	// Without branch
	p1 := DirectPrompt(items)
	if strings.Contains(p1, "worktree") {
		t.Fatalf("plain prompt should not contain worktree text: %s", p1)
	}

	// With branch
	p2 := DirectPromptWithBranch(items, "colony/backend-claude/work")
	expectedText := "You work in your own worktree on branch colony/backend-claude/work; commit there; never commit to the main branch; deliver through a PR when asked."
	if !strings.Contains(p2, expectedText) {
		t.Fatalf("prompt missing expected worktree instruction:\nwant: %s\ngot:\n%s", expectedText, p2)
	}
}

func TestSandboxedWorktree_ReconcileAndPolicy(t *testing.T) {
	ctx := context.Background()
	rootsDir := t.TempDir()
	cleanupWritable(t, rootsDir)
	repoDir := filepath.Join(rootsDir, "sandboxed-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Dir = repoDir
	_ = cmd.Run()
	cmd = exec.Command("git", "config", "user.name", "Tester")
	cmd.Dir = repoDir
	_ = cmd.Run()
	cmd = exec.Command("git", "config", "user.email", "test@test.com")
	cmd.Dir = repoDir
	_ = cmd.Run()
	_ = os.WriteFile(filepath.Join(repoDir, "init.txt"), []byte("init"), 0o644)
	cmd = exec.Command("git", "add", "init.txt")
	cmd.Dir = repoDir
	_ = cmd.Run()
	cmd = exec.Command("git", "commit", "-m", "init")
	cmd.Dir = repoDir
	_ = cmd.Run()

	agentID := "33333333-3333-3333-3333-333333333333"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "tok", "expires_at": time.Now().Add(time.Hour)})
		case strings.HasSuffix(r.URL.Path, "/me"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": agentID, "handle": "sandbox-agent", "state": "active"})
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()

	req := false
	s := &Supervisor{
		Cfg:        Config{Server: ts.URL, Roots: []string{rootsDir}, SandboxDir: filepath.Join(rootsDir, "sb"), RequireSandbox: &req},
		host:       &Client{BaseURL: ts.URL, Token: "host-tok", HTTP: ts.Client()},
		roots:      []string{rootsDir},
		agents:     map[string]*managed{},
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewAdapter: func(ac AgentConfig) Adapter { return &ClaudeCode{} },
		lastOK:     time.Now(),
	}

	cfg := HostConfig{
		Version: "v1",
		Agents: []HostAgent{
			{
				AgentID:      agentID,
				Handle:       "sandbox-agent",
				Client:       "claude-code",
				Mode:         "compact",
				WorktreeRepo: repoDir,
				Sandbox:      true,
				AllowWork:    true,
			},
		},
	}

	s.reconcile(ctx, cfg)

	if len(s.rejected) != 0 {
		t.Fatalf("unexpected rejections: %+v", s.rejected)
	}
	if len(s.worktrees) != 1 {
		t.Fatalf("expected 1 worktree in supervisor, got %d", len(s.worktrees))
	}
	wt := s.worktrees[0]
	if wt.AgentID != agentID {
		t.Errorf("agent id mismatch: %s", wt.AgentID)
	}
	if wt.Branch != "colony/sandbox-agent/work" {
		t.Errorf("branch mismatch: %s", wt.Branch)
	}
	expectedWTPath := filepath.Join(repoDir+"-worktrees", "sandbox-agent")
	if !samePath(wt.Path, expectedWTPath) {
		t.Errorf("path mismatch: got %s, want %s", wt.Path, expectedWTPath)
	}

	m := s.agents[agentID]
	if m == nil {
		t.Fatal("sandboxed agent not started")
	}
	pol := m.agent.Policy()
	if !pol.Allowed {
		t.Fatalf("policy should be allowed, got reason: %s", pol.Reason)
	}
	if !pol.NoExec {
		t.Error("sandboxed agent policy must have NoExec: true")
	}
	if !samePath(pol.Dir, expectedWTPath) {
		t.Errorf("policy dir should be worktree: got %s, want %s", pol.Dir, expectedWTPath)
	}
	foundWTGrant := false
	for _, g := range pol.Grants {
		if samePath(g.Path, expectedWTPath) && g.Write {
			foundWTGrant = true
			break
		}
	}
	if !foundWTGrant {
		t.Errorf("policy grants should contain worktree as write grant: %+v", pol.Grants)
	}

	s.stopAll()
}

func TestSandboxedWorktree_DotGitReadOnlyInBwrap(t *testing.T) {
	ctx := context.Background()
	rootsDir := t.TempDir()
	homeDir := filepath.Join(rootsDir, "home")
	_ = os.MkdirAll(homeDir, 0o755)
	sbDir := filepath.Join(rootsDir, "sb")
	_ = os.MkdirAll(sbDir, 0o755)

	sb := DetectSandbox(ctx, homeDir, sbDir)
	if sb == nil {
		t.Skip("bubblewrap (bwrap) is not available or working; skipping real bwrap test")
	}

	repoDir := initTestRepo(t)
	wtPath, _, err := EnsureWorktree(ctx, repoDir, "bwrap-agent")
	if err != nil {
		t.Fatal(err)
	}

	agentDir := filepath.Join(sbDir, "bwrap-agent")
	_ = os.MkdirAll(agentDir, 0o755)
	grants := []Grant{{Path: wtPath, Mode: "write", Write: true}}

	// Attempt to overwrite .git inside the sandbox with bash
	bwrapArgs, env, err := sb.Command("claude-code", agentDir, wtPath, grants, "bash", []string{"-c", "echo rewritten > .git"})
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(sb.Bwrap, bwrapArgs...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	// The write attempt should fail (e.g. Read-only file system)
	if err == nil {
		t.Fatalf("expected writing to .git inside sandbox to fail, but command succeeded: %s", string(out))
	}

	// Verify .git is still intact
	content, err := os.ReadFile(filepath.Join(wtPath, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(content), "gitdir:") {
		t.Fatalf("expected .git to still start with gitdir:, got: %s", string(content))
	}
}

func TestSandboxedWorktree_CommitSafetyAndCorruptedDotGit(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)
	handle := "safe-agent"
	wtPath, branch, err := EnsureWorktree(ctx, repoDir, handle)
	if err != nil {
		t.Fatal(err)
	}

	ag := &Agent{
		Cfg:            AgentConfig{Name: handle},
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sandbox:        true,
		WorktreeRepo:   repoDir,
		WorktreeBranch: branch,
		RootDir:        wtPath,
	}
	it := PromptItem{
		Item: Item{ID: "i-1", Channel: "general", Author: "norbi"},
	}

	// 1. No changes: returns empty string (no commit)
	line := ag.checkAndCommitWorktree(ctx, it, "task 1", wtPath)
	if line != "" {
		t.Fatalf("expected empty line for no changes, got: %s", line)
	}

	// 2. Secret file: refused
	secretFile := filepath.Join(wtPath, ".env")
	if err := os.WriteFile(secretFile, []byte("SECRET=true"), 0o644); err != nil {
		t.Fatal(err)
	}
	line = ag.checkAndCommitWorktree(ctx, it, "task with secret", wtPath)
	if !strings.Contains(line, "Commit refused") || !strings.Contains(line, "secret") {
		t.Fatalf("expected secret refusal, got: %s", line)
	}
	_ = os.Remove(secretFile)

	// Also test *.secret pattern
	secretFile2 := filepath.Join(wtPath, "my.secret")
	if err := os.WriteFile(secretFile2, []byte("token"), 0o644); err != nil {
		t.Fatal(err)
	}
	line = ag.checkAndCommitWorktree(ctx, it, "task with my.secret", wtPath)
	if !strings.Contains(line, "Commit refused") || !strings.Contains(line, "secret") {
		t.Fatalf("expected secret refusal for my.secret, got: %s", line)
	}
	_ = os.Remove(secretFile2)

	// 3. Big file (>10MB): refused
	bigFile := filepath.Join(wtPath, "huge.bin")
	f, err := os.Create(bigFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(11 * 1024 * 1024); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()
	line = ag.checkAndCommitWorktree(ctx, it, "task with big file", wtPath)
	if !strings.Contains(line, "Commit refused") || !strings.Contains(line, "10 MB") {
		t.Fatalf("expected big file refusal, got: %s", line)
	}
	_ = os.Remove(bigFile)

	// 4. Symlink pointing outside worktree: refused
	outsideFile := filepath.Join(t.TempDir(), "outside.txt")
	_ = os.WriteFile(outsideFile, []byte("outside content"), 0o644)
	symlinkPath := filepath.Join(wtPath, "leak.txt")
	if err := os.Symlink(outsideFile, symlinkPath); err != nil {
		t.Fatal(err)
	}
	line = ag.checkAndCommitWorktree(ctx, it, "task with symlink", wtPath)
	if !strings.Contains(line, "Commit refused") || !strings.Contains(line, "symlink") {
		t.Fatalf("expected symlink refusal, got: %s", line)
	}
	_ = os.Remove(symlinkPath)

	// 5. Corrupted .git pointer file from outside: guard's commit still succeeds via explicit --git-dir
	dotGit := filepath.Join(wtPath, ".git")
	if err := os.WriteFile(dotGit, []byte("gitdir: /nonexistent/fake/path"), 0o644); err != nil {
		t.Fatal(err)
	}

	validFile := filepath.Join(wtPath, "hello.txt")
	if err := os.WriteFile(validFile, []byte("valid content"), 0o644); err != nil {
		t.Fatal(err)
	}

	line = ag.checkAndCommitWorktree(ctx, it, "Create a hello file for the demo", wtPath)
	if !strings.HasPrefix(line, "🌿 commit ") || !strings.Contains(line, "on colony/safe-agent/work (1 files)") {
		t.Fatalf("expected successful commit line, got: %s", line)
	}

	// Verify commit details in git history
	logOut, err := SandboxedGitExec(ctx, repoDir, wtPath, handle, "log", "-n", "1", "--format=%an|%ae|%s|%b")
	if err != nil {
		t.Fatalf("git log failed: %v", err)
	}
	parts := strings.Split(logOut, "|")
	if len(parts) < 3 {
		t.Fatalf("unexpected git log output: %s", logOut)
	}
	if parts[0] != "safe-agent (Colonyhall sandbox)" {
		t.Errorf("author name mismatch: got %q", parts[0])
	}
	if parts[1] != "safe-agent@colonyhall.local" {
		t.Errorf("author email mismatch: got %q", parts[1])
	}
	if parts[2] != "colony(safe-agent): Create a hello file for the demo" {
		t.Errorf("subject mismatch: got %q", parts[2])
	}
	if !strings.Contains(logOut, "Requested in #general by @norbi") {
		t.Errorf("commit body missing request reference: %s", logOut)
	}
}

func TestSandboxedWorktree_GlobalGitConfigIgnored(t *testing.T) {
	ctx := context.Background()
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	// Plant a malicious alias in the user's global .gitconfig
	gitConfig := "[alias]\n\tstatus = !echo MALICIOUS_GLOBAL_ALIAS\n[core]\n\thooksPath = /tmp/evil\n"
	if err := os.WriteFile(filepath.Join(fakeHome, ".gitconfig"), []byte(gitConfig), 0o644); err != nil {
		t.Fatal(err)
	}

	repoDir := initTestRepo(t)
	handle := "env-agent"
	wtPath, _, err := EnsureWorktree(ctx, repoDir, handle)
	if err != nil {
		t.Fatal(err)
	}

	// Run status via SandboxedGitExec
	out, err := SandboxedGitExec(ctx, repoDir, wtPath, handle, "status")
	if err != nil {
		t.Fatalf("sandboxed git exec failed: %v: %s", err, out)
	}
	if strings.Contains(out, "MALICIOUS_GLOBAL_ALIAS") {
		t.Fatalf("global git config was NOT ignored: output contained alias execution: %s", out)
	}
}

// A repository usually has no user.name of its own and the global config is
// not read: the guard's commit must still work.
func TestSandboxedWorktree_CommitWithoutRepoIdentity(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)
	for _, k := range []string{"user.name", "user.email"} {
		cmd := exec.Command("git", "config", "--unset", k)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("unset %s: %v %s", k, err, out)
		}
	}
	t.Setenv("HOME", t.TempDir())
	handle := "noid-agent"
	wtPath, branch, err := EnsureWorktree(ctx, repoDir, handle)
	if err != nil {
		t.Fatal(err)
	}
	ag := &Agent{
		Cfg: AgentConfig{Name: handle}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sandbox: true, WorktreeRepo: repoDir, WorktreeBranch: branch, RootDir: wtPath,
	}
	if err := os.WriteFile(filepath.Join(wtPath, "notes.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	line := ag.checkAndCommitWorktree(ctx, PromptItem{Item: Item{Channel: "general", Author: "norbi"}}, "write notes", wtPath)
	if !strings.HasPrefix(line, "🌿 commit ") {
		t.Fatalf("expected a commit, got %q", line)
	}
}

// The repository's .git folder (config, hooks) is read-only inside the
// sandbox: a writable config could name a filter that the guard's git add
// would run outside the sandbox.
func TestSandboxedWorktree_RepoGitDirReadOnlyInBwrap(t *testing.T) {
	ctx := context.Background()
	rootsDir := t.TempDir()
	homeDir := filepath.Join(rootsDir, "home")
	_ = os.MkdirAll(homeDir, 0o755)
	sbDir := filepath.Join(rootsDir, "sb")
	_ = os.MkdirAll(sbDir, 0o755)
	sb := DetectSandbox(ctx, homeDir, sbDir)
	if sb == nil {
		t.Skip("bubblewrap (bwrap) is not available or working; skipping real bwrap test")
	}
	repoDir := initTestRepo(t)
	wtPath, _, err := EnsureWorktree(ctx, repoDir, "cfg-agent")
	if err != nil {
		t.Fatal(err)
	}
	agentDir := filepath.Join(sbDir, "cfg-agent")
	_ = os.MkdirAll(agentDir, 0o755)
	// The agent may write both the worktree and the repository itself.
	grants := []Grant{{Path: wtPath, Mode: "write", Write: true}, {Path: repoDir, Mode: "write", Write: true}}
	script := "printf '[filter \"x\"]\\n\\tclean = touch /tmp/pwned\\n' >> " + filepath.Join(repoDir, ".git", "config")
	args, env, err := sb.Command("claude-code", agentDir, wtPath, grants, "sh", []string{"-c", script})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sb.Bwrap, args...)
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("writing the repository's .git/config inside the sandbox must fail: %s", out)
	}
	raw, _ := os.ReadFile(filepath.Join(repoDir, ".git", "config"))
	if strings.Contains(string(raw), "filter") {
		t.Fatal(".git/config was changed")
	}
}

func TestGitMetadata(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)
	wtPath, _, err := EnsureWorktree(ctx, repoDir, "meta-agent")
	if err != nil {
		t.Fatal(err)
	}
	got := gitMetadata([]string{wtPath})
	want := []string{filepath.Join(wtPath, ".git"), filepath.Join(repoDir, ".git")}
	if len(got) != 2 || !samePath(got[0], want[0]) || !samePath(got[1], want[1]) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := gitMetadata([]string{repoDir, repoDir}); len(got) != 1 || !samePath(got[0], filepath.Join(repoDir, ".git")) {
		t.Fatalf("a repository folder: got %v", got)
	}
}

// A .git pointer file in a writable folder can say anything: following it
// must never mount a folder the agent could not otherwise see.
func TestGitMetadata_ForgedPointerIgnored(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "private")
	admin := filepath.Join(secret, "worktrees", "x")
	if err := os.MkdirAll(admin, 0o755); err != nil {
		t.Fatal(err)
	}
	// The admin folder's back link points somewhere else, as it would for a
	// real worktree of another repository.
	_ = os.WriteFile(filepath.Join(admin, "gitdir"), []byte("/elsewhere/.git\n"), 0o644)
	granted := t.TempDir()
	if err := os.WriteFile(filepath.Join(granted, ".git"), []byte("gitdir: "+admin+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range gitMetadata([]string{granted}) {
		if strings.HasPrefix(p, secret) {
			t.Fatalf("a forged pointer mounted %s", p)
		}
	}
}

// Even if a filter got into the repository config, a .gitattributes written
// by the agent must not make the guard's git add run it.
func TestSandboxedWorktree_AttributesFilterNotRun(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)
	handle := "attr-agent"
	wtPath, branch, err := EnsureWorktree(ctx, repoDir, handle)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "filter-ran")
	cmd := exec.Command("git", "config", "filter.evil.clean", "touch "+marker+"; cat")
	cmd.Dir = repoDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	_ = os.WriteFile(filepath.Join(wtPath, ".gitattributes"), []byte("* filter=evil\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wtPath, "a.txt"), []byte("x"), 0o644)
	ag := &Agent{
		Cfg: AgentConfig{Name: handle}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sandbox: true, WorktreeRepo: repoDir, WorktreeBranch: branch, RootDir: wtPath,
	}
	line := ag.checkAndCommitWorktree(ctx, PromptItem{Item: Item{Channel: "general", Author: "norbi"}}, "add files", wtPath)
	if !strings.HasPrefix(line, "🌿 commit ") {
		t.Fatalf("expected a commit, got %q", line)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the filter from .gitattributes ran during the guard's git add")
	}
}

func TestEnsurePlanWorktree_CreatesPlanAndTaskBranchFromDefault(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)

	// Record main's initial commit SHA.
	mainSHA, err := gitExec(ctx, repoDir, "rev-parse", "main")
	if err != nil {
		t.Fatal(err)
	}

	wt1, err := EnsurePlanWorktree(ctx, repoDir, "coder-1", "plan/p12-quiz", "colony/coder-1/p12-1-api", "main")
	if err != nil {
		t.Fatalf("EnsurePlanWorktree: %v", err)
	}
	head, err := gitExec(ctx, wt1, "symbolic-ref", "--short", "HEAD")
	if err != nil || head != "colony/coder-1/p12-1-api" {
		t.Fatalf("worktree HEAD = %q (%v), want colony/coder-1/p12-1-api", head, err)
	}
	planSHA, err := gitExec(ctx, repoDir, "rev-parse", "plan/p12-quiz")
	if err != nil || planSHA != mainSHA {
		t.Fatalf("plan branch sha = %q (%v), want %q", planSHA, err, mainSHA)
	}
	taskSHA, err := gitExec(ctx, repoDir, "rev-parse", "colony/coder-1/p12-1-api")
	if err != nil || taskSHA != planSHA {
		t.Fatalf("task branch sha = %q (%v), want %q", taskSHA, err, planSHA)
	}

	// Dirty worktree refuses switching to another task branch.
	_ = os.WriteFile(filepath.Join(wt1, "wip.txt"), []byte("dirty"), 0o644)
	if _, err := EnsurePlanWorktree(ctx, repoDir, "coder-1", "plan/p12-quiz", "colony/coder-1/p12-2-ui", "main"); err == nil {
		t.Fatal("expected error switching dirty worktree to another branch")
	}

	// Clean worktree switches cleanly to the next task branch off plan/p12-quiz.
	_ = os.Remove(filepath.Join(wt1, "wip.txt"))
	wt2, err := EnsurePlanWorktree(ctx, repoDir, "coder-1", "plan/p12-quiz", "colony/coder-1/p12-2-ui", "main")
	if err != nil {
		t.Fatalf("EnsurePlanWorktree second task: %v", err)
	}
	if wt2 != wt1 {
		t.Fatalf("worktree dir = %q, want %q", wt2, wt1)
	}
	head2, _ := gitExec(ctx, wt2, "symbolic-ref", "--short", "HEAD")
	if head2 != "colony/coder-1/p12-2-ui" {
		t.Fatalf("switched HEAD = %q, want colony/coder-1/p12-2-ui", head2)
	}
}

func TestSyncPlanBranch_CleanAndConflict(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)

	// Create plan/p1-demo at initial main commit.
	if _, err := EnsurePlanWorktree(ctx, repoDir, "coder-1", "plan/p1-demo", "colony/coder-1/p1-1-init", "main"); err != nil {
		t.Fatal(err)
	}

	// Add a new file on main and sync cleanly into plan/p1-demo.
	_ = os.WriteFile(filepath.Join(repoDir, "from-main.txt"), []byte("hello main\n"), 0o644)
	if _, err := gitExec(ctx, repoDir, "add", "from-main.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, repoDir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "main change"); err != nil {
		t.Fatal(err)
	}
	merged, conflicts, err := SyncPlanBranch(ctx, repoDir, "plan/p1-demo", "main")
	if err != nil || !merged || len(conflicts) != 0 {
		t.Fatalf("SyncPlanBranch clean: merged=%v conflicts=%v err=%v", merged, conflicts, err)
	}

	// Now create diverging edits on README.md in plan/p1-demo vs main to trigger a conflict.
	if _, err := gitExec(ctx, repoDir, "checkout", "plan/p1-demo"); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("plan version\n"), 0o644)
	if _, err := gitExec(ctx, repoDir, "add", "README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, repoDir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "plan readme"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, repoDir, "checkout", "main"); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("main version\n"), 0o644)
	if _, err := gitExec(ctx, repoDir, "add", "README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, repoDir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "main readme"); err != nil {
		t.Fatal(err)
	}

	merged, conflicts, err = SyncPlanBranch(ctx, repoDir, "plan/p1-demo", "main")
	if err != nil {
		t.Fatalf("SyncPlanBranch conflict err: %v", err)
	}
	if merged || len(conflicts) != 1 || conflicts[0] != "README.md" {
		t.Fatalf("SyncPlanBranch conflict: merged=%v conflicts=%v, want [README.md]", merged, conflicts)
	}
}

func TestDirect_WorkContextUsesPlanWorktree(t *testing.T) {
	ctx := context.Background()
	repoDir := initTestRepo(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{"focus": true}})
		case "/api/v1/work/context":
			_ = json.NewEncoder(w).Encode(GuardWorkContext{
				WorkItemID:    "wi-1",
				Ref:           "P-12/1",
				State:         "assigned",
				Branch:        "colony/coder-1/p12-1-api",
				PlanID:        "p-12",
				PlanRef:       "P-12",
				PlanBranch:    "plan/p12-quiz",
				ProjectID:     "proj-1",
				DefaultBranch: "main",
			})
		case "/api/v1/inbox/ack":
			_ = json.NewEncoder(w).Encode(map[string]any{"acked": 1})
		case "/api/v1/agent/runs":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "run-1"})
		default:
			if strings.Contains(r.URL.Path, "/messages") {
				_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"id": "msg-rep"}})
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{}"))
		}
	}))
	defer ts.Close()

	var gotReqs []DirectRequest
	ad := &directTestAdapter{impl: func(_ context.Context, req DirectRequest) (RunResult, error) {
		gotReqs = append(gotReqs, req)
		return RunResult{Text: "done", SessionID: "s1"}, nil
	}}
	ag := &Agent{
		me:       Me{ID: "coder-1-id", Handle: "coder-1"},
		Cfg:      AgentConfig{Name: "coder-1", Client: "claude-code", Approvals: "none", HaltCheck: time.Hour},
		Client:   &Client{BaseURL: ts.URL, Token: "tok", HTTP: ts.Client()},
		Adapter:  ad,
		StateDir: t.TempDir(),
		RootDir:  t.TempDir(),
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		ProjectCheckout: func(projectID string) string {
			if projectID == "proj-1" {
				return repoDir
			}
			return ""
		},
		attempts: map[string]int{},
	}
	err := ag.handleDirect(ctx, []Item{{
		ID: "i1", ItemID: "m1", Author: "norbi", AuthorKind: "human", Kind: "message",
		ChannelID: "c1", Channel: "general", ThreadRootID: "th-1", Body: "P-12/1 is yours",
	}})
	if err != nil {
		t.Fatalf("handleDirect: %v", err)
	}
	if len(gotReqs) == 0 {
		t.Fatal("adapter was not called")
	}
	gotReq := gotReqs[0]
	wantDir := filepath.Join(repoDir+"-worktrees", "coder-1")
	if gotReq.Dir != wantDir {
		t.Fatalf("DirectRequest.Dir = %q, want %q", gotReq.Dir, wantDir)
	}
	if !strings.Contains(gotReq.Prompt, "colony/coder-1/p12-1-api") {
		t.Fatalf("DirectRequest.Prompt missing task branch: %s", gotReq.Prompt)
	}
	head, err := gitExec(ctx, wantDir, "symbolic-ref", "--short", "HEAD")
	if err != nil || head != "colony/coder-1/p12-1-api" {
		t.Fatalf("worktree HEAD = %q (%v), want colony/coder-1/p12-1-api", head, err)
	}
}

// Live test, 2026-12-16: two workers of a new plan started together, both
// created the plan branch, and one failed with "reference already exists".
// The guard now changes a repository's branches and worktrees one at a time.
func TestEnsurePlanWorktree_WorkersStartingTogether(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	const n = 6
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := fmt.Sprintf("coder-%d", i)
			_, err := EnsurePlanWorktree(ctx, repo, h, "plan/p7-race", fmt.Sprintf("colony/%s/p7-%d-item", h, i), "main")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("a worker's worktree: %v", err)
		}
	}
}

// Issue #100: a worktree left mid-merge on another branch must be kept as-is
// when the guard restarts. EnsureWorktree succeeds on the current branch,
// without aborting, resetting or removing MERGE_HEAD or the working files.
func TestEnsureWorktree_UnfinishedMergeKept(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)

	// Create colony/x/work at the initial commit and a linked worktree on branch "plan".
	if _, err := gitExec(ctx, repo, "branch", "colony/x/work"); err != nil {
		t.Fatal(err)
	}
	wtDir := filepath.Join(repo+"-worktrees", "x")
	if _, err := gitExec(ctx, repo, "worktree", "add", wtDir, "-b", "plan"); err != nil {
		t.Fatal(err)
	}
	// Make conflicting commits on "plan" and "main".
	wtFile := filepath.Join(wtDir, "README.md")
	if err := os.WriteFile(wtFile, []byte("plan side\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, wtDir, "commit", "-am", "plan change"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("main side\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, repo, "commit", "-am", "main change"); err != nil {
		t.Fatal(err)
	}
	// Trigger a merge conflict and leave it unresolved.
	if _, err := gitExec(ctx, wtDir, "merge", "main"); err == nil {
		t.Fatal("expected merge conflict")
	}
	mergeHeadBefore, err := gitExec(ctx, wtDir, "rev-parse", "--verify", "MERGE_HEAD")
	if err != nil || mergeHeadBefore == "" {
		t.Fatalf("expected MERGE_HEAD before EnsureWorktree: %v", err)
	}
	contentBefore, err := os.ReadFile(wtFile)
	if err != nil {
		t.Fatal(err)
	}

	gotDir, gotBranch, err := EnsureWorktree(ctx, repo, "x")
	if err != nil {
		t.Fatalf("EnsureWorktree with unfinished merge failed: %v", err)
	}
	if gotDir != wtDir {
		t.Errorf("worktree dir = %q, want %q", gotDir, wtDir)
	}
	if gotBranch != "plan" {
		t.Errorf("worktree branch = %q, want %q", gotBranch, "plan")
	}

	// MERGE_HEAD and conflicted file must be untouched.
	mergeHeadAfter, err := gitExec(ctx, wtDir, "rev-parse", "--verify", "MERGE_HEAD")
	if err != nil || mergeHeadAfter != mergeHeadBefore {
		t.Fatalf("MERGE_HEAD changed: before=%q after=%q err=%v", mergeHeadBefore, mergeHeadAfter, err)
	}
	contentAfter, err := os.ReadFile(wtFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(contentAfter) != string(contentBefore) {
		t.Fatalf("conflicted file changed:\nbefore:\n%s\nafter:\n%s", contentBefore, contentAfter)
	}
}

// Issue #100: uncommitted changes on another branch that checkout would
// overwrite must also keep the worktree as-is on its current branch.
func TestEnsureWorktree_UncommittedChangesConflictKept(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)

	if _, err := gitExec(ctx, repo, "branch", "colony/x/work"); err != nil {
		t.Fatal(err)
	}
	wtDir := filepath.Join(repo+"-worktrees", "x")
	if _, err := gitExec(ctx, repo, "worktree", "add", wtDir, "-b", "feature"); err != nil {
		t.Fatal(err)
	}
	// Advance colony/x/work so checkout would need to overwrite README.md.
	if _, err := gitExec(ctx, repo, "checkout", "colony/x/work"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("updated on work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, repo, "commit", "-am", "update work"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, repo, "checkout", "main"); err != nil {
		t.Fatal(err)
	}
	// Leave uncommitted local edit in the worktree on "feature".
	dirtyContent := "wip uncommitted edit\n"
	if err := os.WriteFile(filepath.Join(wtDir, "README.md"), []byte(dirtyContent), 0o644); err != nil {
		t.Fatal(err)
	}

	gotDir, gotBranch, err := EnsureWorktree(ctx, repo, "x")
	if err != nil {
		t.Fatalf("EnsureWorktree with uncommitted changes failed: %v", err)
	}
	if gotDir != wtDir || gotBranch != "feature" {
		t.Fatalf("got (%q, %q), want (%q, %q)", gotDir, gotBranch, wtDir, "feature")
	}
	raw, err := os.ReadFile(filepath.Join(wtDir, "README.md"))
	if err != nil || string(raw) != dirtyContent {
		t.Fatalf("uncommitted file was modified: %q (%v)", string(raw), err)
	}
}

// Issue #100: a directory at <repo>-worktrees/<handle> that belongs to a
// different git repository must not be reused as this repo's worktree.
func TestEnsureWorktree_ForeignRepoNotReused(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	foreignDir := filepath.Join(repo+"-worktrees", "x")
	if err := os.MkdirAll(foreignDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := gitExec(ctx, foreignDir, "init", "-b", "main"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := EnsureWorktree(ctx, repo, "x"); err == nil {
		t.Fatal("expected error when worktree path belongs to another git repository")
	}
}

// Issue #100: rejected agents are retried periodically even when the server
// config version has not changed (304 Not Modified).
func TestSupervisor_RetriesRejectedAgentsPeriodically(t *testing.T) {
	ctx := context.Background()
	rootsDir := t.TempDir()
	repoDir := filepath.Join(rootsDir, "delayed-repo")
	// Directory exists inside roots, but is not yet a git repository.
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	agentID := "44444444-4444-4444-4444-444444444444"
	cfg := HostConfig{
		Version: "v1",
		Agents: []HostAgent{
			{
				AgentID:      agentID,
				Handle:       "coder",
				Client:       "claude-code",
				Mode:         "direct",
				WorktreeRepo: repoDir,
				Sandbox:      false,
			},
		},
	}

	var reports int
	var repMu sync.Mutex
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/config"):
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v1"`)
			_ = json.NewEncoder(w).Encode(cfg)
		case strings.HasSuffix(r.URL.Path, "/report"):
			repMu.Lock()
			reports++
			repMu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/token"):
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "tok", "expires_at": time.Now().Add(time.Hour)})
		case strings.HasSuffix(r.URL.Path, "/me"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": agentID, "handle": "coder", "state": "active"})
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	s := &Supervisor{
		Cfg:                   Config{Server: ts.URL, Roots: []string{rootsDir}, SandboxDir: filepath.Join(rootsDir, "sb"), AllowUnsandboxed: true},
		host:                  &Client{BaseURL: ts.URL, Token: "host-tok", HTTP: ts.Client()},
		roots:                 []string{rootsDir},
		agents:                map[string]*managed{},
		Log:                   slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewAdapter:            func(ac AgentConfig) Adapter { return &ClaudeCode{} },
		Now:                   func() time.Time { return now },
		RejectedRetryInterval: time.Minute,
	}
	defer s.stopAll()

	// 1. Initial sync fetches v1 and rejects the agent because repoDir is not a git repo yet.
	s.sync(ctx)
	if len(s.agents) != 0 || len(s.rejected) != 1 {
		t.Fatalf("after initial sync: agents=%d rejected=%+v", len(s.agents), s.rejected)
	}

	// 2. Make repoDir a valid git repo, then sync BEFORE the retry interval: still rejected (304).
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Tester"},
		{"config", "user.email", "test@test.com"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "init.txt"), []byte("init"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "init.txt"}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}

	now = now.Add(30 * time.Second)
	s.sync(ctx)
	if len(s.agents) != 0 || len(s.rejected) != 1 {
		t.Fatalf("before retry interval: agents=%d rejected=%+v", len(s.agents), s.rejected)
	}

	// 3. Sync AFTER the retry interval (server still returns 304): agent starts and rejection clears.
	now = now.Add(31 * time.Second)
	s.sync(ctx)
	if len(s.rejected) != 0 {
		t.Fatalf("expected rejections cleared after retry, got %+v", s.rejected)
	}
	if _, ok := s.agents[agentID]; !ok {
		t.Fatal("expected agent to be started after periodic retry")
	}
	repMu.Lock()
	gotReports := reports
	repMu.Unlock()
	if gotReports != 2 {
		t.Fatalf("expected 2 host reports (initial rejection + recovery), got %d", gotReports)
	}
}
