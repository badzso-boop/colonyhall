// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// itemTestAgent is an agent whose WARN lines land in warn.
func itemTestAgent(handle string, warn *bytes.Buffer) *Agent {
	return &Agent{Cfg: AgentConfig{Name: handle}, Log: slog.New(slog.NewTextHandler(warn, &slog.HandlerOptions{Level: slog.LevelWarn}))}
}

// itemTestRepo is a repo whose task branch colony/coder-1/p12-1-api is
// checked out in coder-1's worktree with one commit on it, and a tester
// worktree on its own branch. It returns the repo and the commit.
func itemTestRepo(t *testing.T) (string, string) {
	t.Helper()
	ctx := context.Background()
	repo := initTestRepo(t)
	coderWT, err := EnsurePlanWorktree(ctx, repo, "coder-1", "plan/p12-quiz", "colony/coder-1/p12-1-api", "main")
	if err != nil {
		t.Fatalf("coder worktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(coderWT, "api.go"), []byte("package api\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "api.go"}, {"-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-m", "api"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = coderWT
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	sha, err := gitExec(ctx, coderWT, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := EnsureWorktree(ctx, repo, "tester-1"); err != nil {
		t.Fatalf("tester worktree: %v", err)
	}
	return repo, sha
}

func boolPtr(b bool) *bool { return &b }

// The assignee works on the item's task branch.
func TestItemWorktree_AssigneeGetsTaskBranch(t *testing.T) {
	for name, mine := range map[string]*bool{"assignee": boolPtr(true), "old server (not told)": nil} {
		t.Run(name, func(t *testing.T) {
			repo := initTestRepo(t)
			var warn bytes.Buffer
			wctx := GuardWorkContext{Ref: "P-12/1", Branch: "colony/coder-1/p12-1-api", PlanBranch: "plan/p12-quiz",
				DefaultBranch: "main", AssignedToCaller: mine}
			dir, branch, ok := itemTestAgent("coder-1", &warn).itemWorktree(context.Background(), repo, "coder-1", wctx)
			if !ok || branch != wctx.Branch || dir != filepath.Join(repo+"-worktrees", "coder-1") {
				t.Fatalf("itemWorktree = %q %q %v, warn: %s", dir, branch, ok, warn.String())
			}
			if head, err := gitExec(context.Background(), dir, "symbolic-ref", "--short", "HEAD"); err != nil || head != wctx.Branch {
				t.Fatalf("HEAD = %q (%v)", head, err)
			}
		})
	}
}

// Live test, 2026-12-16: the guard tried to check out the worker's task
// branch in the tester's (and the orchestrator's, the reviewer's) worktree;
// git refused, since the branch is the worker's worktree's, and every run
// logged a failed setup. Another agent of the item now gets its own
// worktree detached at the item's commit, and never the task branch.
func TestItemWorktree_OtherAgentGetsTheCommitDetached(t *testing.T) {
	ctx := context.Background()
	repo, sha := itemTestRepo(t)
	var warn bytes.Buffer
	wctx := GuardWorkContext{Ref: "P-12/1", Branch: "colony/coder-1/p12-1-api", PlanBranch: "plan/p12-quiz",
		DefaultBranch: "main", AssignedToCaller: boolPtr(false), CommitSHA: sha[:12]}
	dir, branch, ok := itemTestAgent("tester-1", &warn).itemWorktree(ctx, repo, "tester-1", wctx)
	if !ok || branch != "" || dir != filepath.Join(repo+"-worktrees", "tester-1") {
		t.Fatalf("itemWorktree = %q %q %v, warn: %s", dir, branch, ok, warn.String())
	}
	if head, err := gitExec(ctx, dir, "rev-parse", "HEAD"); err != nil || head != sha {
		t.Fatalf("tester HEAD = %q (%v), want %s", head, err, sha)
	}
	if _, err := gitExec(ctx, dir, "symbolic-ref", "-q", "HEAD"); err == nil {
		t.Fatal("the tester's worktree is on a branch, want detached")
	}
	if coder, err := gitExec(ctx, filepath.Join(repo+"-worktrees", "coder-1"), "symbolic-ref", "--short", "HEAD"); err != nil ||
		coder != "colony/coder-1/p12-1-api" {
		t.Fatalf("the coder's worktree moved: %q (%v)", coder, err)
	}
	if warn.Len() > 0 {
		t.Fatalf("WARN logged: %s", warn.String())
	}

	// Again: already there, nothing to do.
	if _, _, ok := itemTestAgent("tester-1", &warn).itemWorktree(ctx, repo, "tester-1", wctx); !ok {
		t.Fatal("a second run at the same commit was refused")
	}
}

// A dirty worktree is never moved, and with no commit yet nothing is tried:
// the agent runs from its root, without a WARN.
func TestItemWorktree_OtherAgentLeavesDirtyOrNoCommit(t *testing.T) {
	ctx := context.Background()
	repo, sha := itemTestRepo(t)
	tester := filepath.Join(repo+"-worktrees", "tester-1")
	before, err := gitExec(ctx, tester, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	agent := itemTestAgent("tester-1", &warn)
	wctx := GuardWorkContext{Ref: "P-12/1", Branch: "colony/coder-1/p12-1-api", PlanBranch: "plan/p12-quiz",
		DefaultBranch: "main", AssignedToCaller: boolPtr(false)}
	if _, _, ok := agent.itemWorktree(ctx, repo, "tester-1", wctx); ok {
		t.Fatal("no commit yet, but a new root")
	}

	if err := os.WriteFile(filepath.Join(tester, "notes.txt"), []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}
	wctx.CommitSHA = sha
	if _, _, ok := agent.itemWorktree(ctx, repo, "tester-1", wctx); ok {
		t.Fatal("a dirty worktree was moved")
	}
	if after, err := gitExec(ctx, tester, "rev-parse", "HEAD"); err != nil || after != before {
		t.Fatalf("tester HEAD moved: %q -> %q (%v)", before, after, err)
	}
	if _, err := CheckoutItemCommit(ctx, repo, "tester-1", sha); !errors.Is(err, ErrWorktreeDirty) {
		t.Fatalf("CheckoutItemCommit on a dirty worktree: %v, want ErrWorktreeDirty", err)
	}
	if warn.Len() > 0 {
		t.Fatalf("WARN logged: %s", warn.String())
	}
}

// Live test, 2026-12-16: a reviewer with no worktree of its own yet ran from
// the root, the repository's shared checkout, and switched it to the
// worker's task branch; the worker's next run could not check its own
// branch out. Such an agent now gets its own worktree, detached at the
// item's commit, and the shared checkout stays where it was.
func TestItemWorktree_OtherAgentWithoutWorktreeGetsOne(t *testing.T) {
	ctx := context.Background()
	repo, sha := itemTestRepo(t)
	rootHead, err := gitExec(ctx, repo, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	wctx := GuardWorkContext{Ref: "P-12/1", Branch: "colony/coder-1/p12-1-api", PlanBranch: "plan/p12-quiz",
		DefaultBranch: "main", AssignedToCaller: boolPtr(false), CommitSHA: sha}
	dir, branch, ok := itemTestAgent("reviewer-1", &warn).itemWorktree(ctx, repo, "reviewer-1", wctx)
	if !ok || branch != "" || dir != filepath.Join(repo+"-worktrees", "reviewer-1") {
		t.Fatalf("itemWorktree = %q %q %v, warn: %s", dir, branch, ok, warn.String())
	}
	if head, err := gitExec(ctx, dir, "rev-parse", "HEAD"); err != nil || head != sha {
		t.Fatalf("reviewer HEAD = %q (%v), want %s", head, err, sha)
	}
	if _, err := gitExec(ctx, dir, "symbolic-ref", "-q", "HEAD"); err == nil {
		t.Fatal("the reviewer's new worktree is on a branch, want detached")
	}
	if head, err := gitExec(ctx, repo, "symbolic-ref", "--short", "HEAD"); err != nil || head != rootHead {
		t.Fatalf("the shared checkout moved: %q -> %q (%v)", rootHead, head, err)
	}
	// The worker still gets its own branch.
	if _, err := EnsurePlanWorktree(ctx, repo, "coder-1", "plan/p12-quiz", "colony/coder-1/p12-1-api", "main"); err != nil {
		t.Fatalf("the worker's worktree: %v", err)
	}
	if warn.Len() > 0 {
		t.Fatalf("WARN logged: %s", warn.String())
	}
}
