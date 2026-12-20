// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// gitTimeout is the timeout for each git command run by the guard.
const gitTimeout = 30 * time.Second

func gitExecRaw(ctx context.Context, dir string, args ...string) ([]byte, error) {
	tctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()

	cmdArgs := append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false"}, args...)
	cmd := exec.CommandContext(tctx, "git", cmdArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0")
	return cmd.CombinedOutput()
}

// gitExec runs a git command with hooks and user/system git config hooks disabled:
// -c core.hooksPath=/dev/null, GIT_CONFIG_NOSYSTEM=1, GIT_CONFIG_GLOBAL=/dev/null, no shell, arguments as slice, timeout.
// core.fsmonitor is off too: a repo's own config could name a command there,
// and git would run it on checkout or status.
func gitExec(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitExecRaw(ctx, dir, args...)
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		if trimmed != "" {
			return trimmed, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, trimmed)
		}
		return trimmed, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return trimmed, nil
}

// emptyTree is git's well-known empty tree object.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// WorktreeGitDir returns the explicit path to the worktree's git administrative
// directory inside the repository (<repo>/.git/worktrees/<handle>).
func WorktreeGitDir(repoPath, handle string) string {
	cleanRepo := filepath.Clean(repoPath)
	gitDir := filepath.Join(cleanRepo, ".git")
	if fi, err := os.Stat(gitDir); err == nil && fi.IsDir() {
		return filepath.Join(gitDir, "worktrees", handle)
	}
	return filepath.Join(cleanRepo, "worktrees", handle)
}

// SandboxedGitExec executes a git command targeting a sandboxed worktree, passing
// --git-dir and --work-tree explicitly so git never reads the worktree's .git pointer file.
func SandboxedGitExec(ctx context.Context, repoPath, worktreePath, handle string, args ...string) (string, error) {
	gitDir := WorktreeGitDir(repoPath, handle)
	// Attributes come from the empty tree, so a .gitattributes written by the
	// agent cannot switch on a filter, diff or textconv driver: a second line
	// of defence behind the read-only .git in the sandbox.
	fullArgs := append([]string{
		"-c", "core.quotepath=false",
		"-c", "core.attributesFile=" + os.DevNull,
		"--attr-source=" + emptyTree,
		"--git-dir=" + gitDir,
		"--work-tree=" + worktreePath,
	}, args...)
	return gitExec(ctx, worktreePath, fullArgs...)
}

// IsGitRepo reports whether dir points to a valid git repository.
func IsGitRepo(ctx context.Context, dir string) bool {
	_, err := gitExec(ctx, dir, "rev-parse", "--git-dir")
	return err == nil
}

// EnsureWorktree ensures the agent has a git worktree at <repo>-worktrees/<handle>
// on branch colony/<handle>/work.
// It creates the branch from the repo's current default branch if missing,
// reuses an existing worktree if present, and never touches the main working tree.
// When an existing worktree of this repo cannot switch branches (e.g. an
// unfinished merge or uncommitted changes), it is returned as-is on its
// current branch so the agent starts and can finish its work.
func EnsureWorktree(ctx context.Context, repoPath, handle string) (string, string, error) {
	return ensureWorktree(ctx, repoPath, handle, slog.Default())
}

func ensureWorktree(ctx context.Context, repoPath, handle string, log *slog.Logger) (string, string, error) {
	cleanRepo := filepath.Clean(repoPath)
	if !IsGitRepo(ctx, cleanRepo) {
		return "", "", fmt.Errorf("not a git repository")
	}
	defer lockRepo(cleanRepo)()

	worktreeDir := filepath.Join(cleanRepo+"-worktrees", handle)
	branch := "colony/" + handle + "/work"

	// Check if an existing worktree directory is present on disk.
	if fi, err := os.Stat(worktreeDir); err == nil && fi.IsDir() {
		if _, err := gitExec(ctx, worktreeDir, "rev-parse", "--is-inside-work-tree"); err == nil && sameGitRepo(ctx, worktreeDir, cleanRepo) {
			// Worktree directory already exists and belongs to this repo.
			head, headErr := gitExec(ctx, worktreeDir, "symbolic-ref", "--short", "HEAD")
			if headErr == nil && head == branch {
				return worktreeDir, branch, nil
			}
			// If on a different branch (or detached), try switching to the target branch.
			var checkoutErr error
			if branchExists(ctx, cleanRepo, branch) {
				_, checkoutErr = gitExec(ctx, worktreeDir, "checkout", branch)
			} else {
				def := defaultBranch(ctx, cleanRepo)
				_, checkoutErr = gitExec(ctx, worktreeDir, "checkout", "-b", branch, def)
			}
			if checkoutErr == nil {
				return worktreeDir, branch, nil
			}
			// Checkout failed (e.g. unfinished merge or uncommitted changes):
			// keep the worktree as-is on its current branch/HEAD instead of
			// falling through to `git worktree add` or discarding work (issue #100).
			current := head
			if headErr != nil || current == "" {
				if sha, err := gitExec(ctx, worktreeDir, "rev-parse", "--short", "HEAD"); err == nil && sha != "" {
					current = sha
				} else {
					current = "HEAD"
				}
			}
			if log != nil {
				log.Warn("guard: worktree checkout failed; keeping current branch",
					"agent", "@"+handle, "worktree", worktreeDir, "target_branch", branch, "current_branch", current, "err", checkoutErr)
			}
			return worktreeDir, current, nil
		}
	}

	// Prune missing or stale worktree metadata in the repository.
	_, _ = gitExec(ctx, cleanRepo, "worktree", "prune")

	// Ensure parent directory exists.
	if err := os.MkdirAll(filepath.Dir(worktreeDir), 0o755); err != nil {
		return "", "", fmt.Errorf("mkdir worktrees parent: %w", err)
	}

	if branchExists(ctx, cleanRepo, branch) {
		if _, err := gitExec(ctx, cleanRepo, "worktree", "add", worktreeDir, branch); err != nil {
			return "", "", fmt.Errorf("git worktree add: %w", err)
		}
	} else {
		def := defaultBranch(ctx, cleanRepo)
		if _, err := gitExec(ctx, cleanRepo, "worktree", "add", "-b", branch, worktreeDir, def); err != nil {
			return "", "", fmt.Errorf("git worktree add -b: %w", err)
		}
	}

	return worktreeDir, branch, nil
}

// sameGitRepo reports whether dirA and dirB share the same git common dir
// (e.g. a main checkout and one of its linked worktrees).
func sameGitRepo(ctx context.Context, dirA, dirB string) bool {
	commonDir := func(d string) (string, bool) {
		out, err := gitExec(ctx, d, "rev-parse", "--git-common-dir")
		if err != nil || out == "" {
			return "", false
		}
		if !filepath.IsAbs(out) {
			out = filepath.Join(d, out)
		}
		if real, err := filepath.EvalSymlinks(out); err == nil {
			out = real
		}
		return filepath.Clean(out), true
	}
	a, okA := commonDir(dirA)
	b, okB := commonDir(dirB)
	return okA && okB && a == b
}

// EnsurePlanWorktree ensures a worker's worktree at <repo>-worktrees/<handle>
// is checked out on taskBranch, creating taskBranch off planBranch (and creating
// planBranch off baseBranch / the repo's default branch if needed).
func EnsurePlanWorktree(ctx context.Context, repoPath, handle, planBranch, taskBranch, baseBranch string) (string, error) {
	cleanRepo := filepath.Clean(repoPath)
	if !IsGitRepo(ctx, cleanRepo) {
		return "", fmt.Errorf("not a git repository")
	}
	if strings.TrimSpace(planBranch) == "" || strings.TrimSpace(taskBranch) == "" || strings.TrimSpace(handle) == "" {
		return "", fmt.Errorf("planBranch, taskBranch and handle are required")
	}
	defer lockRepo(cleanRepo)()
	if hasRemote(ctx, cleanRepo, "origin") {
		_, _ = gitExec(ctx, cleanRepo, "fetch", "origin", "--prune")
	}
	baseRef := resolveBaseRef(ctx, cleanRepo, baseBranch)
	if err := ensurePlanBranchRef(ctx, cleanRepo, planBranch, baseRef); err != nil {
		return "", err
	}
	if !branchExists(ctx, cleanRepo, taskBranch) {
		startRef := planBranch
		if remoteBranchExists(ctx, cleanRepo, taskBranch) {
			startRef = "refs/remotes/origin/" + taskBranch
		}
		if _, err := gitExec(ctx, cleanRepo, "branch", taskBranch, startRef); err != nil && !branchExists(ctx, cleanRepo, taskBranch) {
			return "", fmt.Errorf("create task branch %s: %w", taskBranch, err)
		}
	}

	worktreeDir := filepath.Join(cleanRepo+"-worktrees", handle)
	if fi, err := os.Stat(worktreeDir); err == nil && fi.IsDir() {
		if _, err := gitExec(ctx, worktreeDir, "rev-parse", "--is-inside-work-tree"); err == nil {
			head, err := gitExec(ctx, worktreeDir, "symbolic-ref", "--short", "HEAD")
			if err == nil && head == taskBranch {
				return worktreeDir, nil
			}
			status, stErr := gitExec(ctx, worktreeDir, "status", "--porcelain")
			if stErr != nil || strings.TrimSpace(status) != "" {
				return "", fmt.Errorf("worktree %s has uncommitted changes on %s", worktreeDir, head)
			}
			if _, err := gitExec(ctx, worktreeDir, "checkout", taskBranch); err != nil {
				return "", fmt.Errorf("checkout task branch %s: %w", taskBranch, err)
			}
			return worktreeDir, nil
		}
	}

	_, _ = gitExec(ctx, cleanRepo, "worktree", "prune")
	if err := os.MkdirAll(filepath.Dir(worktreeDir), 0o755); err != nil {
		return "", fmt.Errorf("mkdir worktrees parent: %w", err)
	}
	if _, err := gitExec(ctx, cleanRepo, "worktree", "add", worktreeDir, taskBranch); err != nil {
		return "", fmt.Errorf("git worktree add %s: %w", taskBranch, err)
	}
	return worktreeDir, nil
}

// ErrWorktreeDirty is returned when the agent's worktree has uncommitted
// changes: the guard never moves it then.
var ErrWorktreeDirty = errors.New("worktree has uncommitted changes")

// CheckoutItemCommit puts the agent's own worktree at <repo>-worktrees/<handle>
// on the item's commit, detached: for an agent of a work item that is not
// its assignee (reviewer, tester). The task branch itself stays the
// assignee's: git refuses a branch checked out in two worktrees (live
// test, 2026-12-16). A dirty worktree is left alone (ErrWorktreeDirty), and
// a missing worktree is not created: the agent then runs from its root.
func CheckoutItemCommit(ctx context.Context, repoPath, handle, commit string) (string, error) {
	cleanRepo := filepath.Clean(repoPath)
	commit = strings.TrimSpace(commit)
	if commit == "" || strings.TrimSpace(handle) == "" || strings.HasPrefix(commit, "-") {
		return "", fmt.Errorf("commit and handle are required")
	}
	defer lockRepo(cleanRepo)()
	worktreeDir := filepath.Join(cleanRepo+"-worktrees", handle)
	if _, err := os.Stat(worktreeDir); errors.Is(err, os.ErrNotExist) {
		// No worktree of its own yet (a reviewer's or tester's first run on
		// this repo): make one, detached at the commit. Running from the
		// root instead put the agent in the shared checkout, where it
		// switched branches and took the worker's task branch (live test,
		// 2026-12-16).
		return addDetachedWorktree(ctx, cleanRepo, worktreeDir, commit)
	}
	if fi, err := os.Stat(worktreeDir); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("no worktree at %s", worktreeDir)
	}
	if _, err := gitExec(ctx, worktreeDir, "rev-parse", "--is-inside-work-tree"); err != nil {
		return "", fmt.Errorf("not a worktree: %s", worktreeDir)
	}
	if head, err := gitExec(ctx, worktreeDir, "rev-parse", "HEAD"); err == nil && strings.HasPrefix(head, commit) {
		return worktreeDir, nil
	}
	status, err := gitExec(ctx, worktreeDir, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) != "" {
		return "", ErrWorktreeDirty
	}
	if _, err := gitExec(ctx, worktreeDir, "cat-file", "-e", commit+"^{commit}"); err != nil && hasRemote(ctx, cleanRepo, "origin") {
		_, _ = gitExec(ctx, cleanRepo, "fetch", "origin", "--prune")
	}
	if _, err := gitExec(ctx, worktreeDir, "checkout", "--detach", commit); err != nil {
		return "", fmt.Errorf("checkout %s: %w", commit, err)
	}
	return worktreeDir, nil
}

// addDetachedWorktree creates worktreeDir detached at commit, fetching
// origin first when the commit is not here yet.
func addDetachedWorktree(ctx context.Context, repo, worktreeDir, commit string) (string, error) {
	if _, err := gitExec(ctx, repo, "cat-file", "-e", commit+"^{commit}"); err != nil && hasRemote(ctx, repo, "origin") {
		_, _ = gitExec(ctx, repo, "fetch", "origin", "--prune")
	}
	_, _ = gitExec(ctx, repo, "worktree", "prune")
	if err := os.MkdirAll(filepath.Dir(worktreeDir), 0o755); err != nil {
		return "", fmt.Errorf("mkdir worktrees parent: %w", err)
	}
	if _, err := gitExec(ctx, repo, "worktree", "add", "--detach", worktreeDir, commit); err != nil {
		return "", fmt.Errorf("git worktree add --detach %s: %w", commit, err)
	}
	return worktreeDir, nil
}

// repoLocks serializes this guard's branch and worktree changes per
// repository: agents of one plan run at the same time, and two workers
// creating the plan branch together made one fail with "reference already
// exists" (live test, 2026-12-16).
var repoLocks sync.Map // clean repo path -> *sync.Mutex

// lockRepo locks repo for this guard and returns the unlock.
func lockRepo(repo string) func() {
	m, _ := repoLocks.LoadOrStore(repo, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// SyncPlanBranch merges baseBranch (or the repo's default branch) into
// planBranch in an isolated temporary worktree without touching the main
// working tree. When conflicts occur, it aborts the merge and returns
// merged=false alongside the conflicting relative file paths.
func SyncPlanBranch(ctx context.Context, repoPath, planBranch, baseBranch string) (bool, []string, error) {
	cleanRepo := filepath.Clean(repoPath)
	if !IsGitRepo(ctx, cleanRepo) {
		return false, nil, fmt.Errorf("not a git repository")
	}
	defer lockRepo(cleanRepo)()
	if hasRemote(ctx, cleanRepo, "origin") {
		_, _ = gitExec(ctx, cleanRepo, "fetch", "origin", "--prune")
	}
	baseRef := resolveBaseRef(ctx, cleanRepo, baseBranch)
	if err := ensurePlanBranchRef(ctx, cleanRepo, planBranch, baseRef); err != nil {
		return false, nil, err
	}
	tmp, err := os.MkdirTemp("", "colony-sync-*")
	if err != nil {
		return false, nil, err
	}
	defer func() {
		_, _ = gitExec(context.Background(), cleanRepo, "worktree", "remove", "--force", tmp)
		_, _ = gitExec(context.Background(), cleanRepo, "worktree", "prune")
		_ = os.RemoveAll(tmp)
	}()
	// Remove empty temp dir so git worktree add creates it cleanly.
	_ = os.RemoveAll(tmp)
	if _, err := gitExec(ctx, cleanRepo, "worktree", "add", "--detach", tmp, planBranch); err != nil {
		return false, nil, fmt.Errorf("sync worktree add: %w", err)
	}
	if _, err := gitExec(ctx, tmp,
		"-c", "user.name=Colonyhall", "-c", "user.email=colonyhall@colonyhall.local", "-c", "commit.gpgsign=false",
		"merge", "--no-edit", baseRef); err != nil {
		out, _ := gitExec(ctx, tmp, "diff", "--name-only", "--diff-filter=U")
		_, _ = gitExec(ctx, tmp, "merge", "--abort")
		var conflicts []string
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if f := strings.TrimSpace(line); f != "" {
				conflicts = append(conflicts, f)
			}
		}
		if len(conflicts) > 0 {
			return false, conflicts, nil
		}
		return false, nil, fmt.Errorf("merge %s into %s: %w", baseRef, planBranch, err)
	}
	headSHA, err := gitExec(ctx, tmp, "rev-parse", "HEAD")
	if err != nil {
		return false, nil, err
	}
	if _, err := gitExec(ctx, cleanRepo, "branch", "-f", planBranch, headSHA); err != nil {
		return false, nil, fmt.Errorf("update %s: %w", planBranch, err)
	}
	return true, nil, nil
}

func hasRemote(ctx context.Context, repo, name string) bool {
	_, err := gitExec(ctx, repo, "remote", "get-url", name)
	return err == nil
}

func remoteBranchExists(ctx context.Context, repo, branch string) bool {
	_, err := gitExec(ctx, repo, "rev-parse", "--verify", "refs/remotes/origin/"+branch)
	return err == nil
}

func resolveBaseRef(ctx context.Context, repo, baseBranch string) string {
	candidates := []string{}
	if b := strings.TrimSpace(baseBranch); b != "" {
		candidates = append(candidates, "refs/remotes/origin/"+b, "refs/heads/"+b)
	}
	def := defaultBranch(ctx, repo)
	candidates = append(candidates, "refs/remotes/origin/"+def, "refs/heads/"+def, def)
	for _, c := range candidates {
		if _, err := gitExec(ctx, repo, "rev-parse", "--verify", c); err == nil {
			return c
		}
	}
	return def
}

func ensurePlanBranchRef(ctx context.Context, repo, planBranch, baseRef string) error {
	hasLocal := branchExists(ctx, repo, planBranch)
	hasRemote := remoteBranchExists(ctx, repo, planBranch)
	if !hasLocal {
		startRef := baseRef
		if hasRemote {
			startRef = "refs/remotes/origin/" + planBranch
		}
		if _, err := gitExec(ctx, repo, "branch", planBranch, startRef); err != nil && !branchExists(ctx, repo, planBranch) {
			return fmt.Errorf("create plan branch %s: %w", planBranch, err)
		}
		return nil
	}
	if hasRemote {
		remoteRef := "refs/remotes/origin/" + planBranch
		if _, err := gitExec(ctx, repo, "merge-base", "--is-ancestor", "refs/heads/"+planBranch, remoteRef); err == nil {
			_, _ = gitExec(ctx, repo, "branch", "-f", planBranch, remoteRef)
		}
	}
	return nil
}

// branchExists reports whether a local branch exists in the repo.
func branchExists(ctx context.Context, repo, branch string) bool {
	_, err := gitExec(ctx, repo, "rev-parse", "--verify", "refs/heads/"+branch)
	return err == nil
}

// defaultBranch determines the default branch of the repository.
// It checks origin/HEAD, then the current HEAD branch of the repo,
// then refs/heads/main or refs/heads/master, falling back to HEAD.
func defaultBranch(ctx context.Context, repo string) string {
	if out, err := gitExec(ctx, repo, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && out != "" {
		return strings.TrimPrefix(out, "origin/")
	}
	if out, err := gitExec(ctx, repo, "symbolic-ref", "--short", "HEAD"); err == nil && out != "" {
		return out
	}
	if _, err := gitExec(ctx, repo, "rev-parse", "--verify", "refs/heads/main"); err == nil {
		return "main"
	}
	if _, err := gitExec(ctx, repo, "rev-parse", "--verify", "refs/heads/master"); err == nil {
		return "master"
	}
	return "HEAD"
}

// checkAndCommitWorktree checks changes in a sandboxed agent's worktree after a run.
// If any change violates safety rules (secret file, >10MB, external symlink), it refuses to commit
// and returns a one-line explanation for the chat reply.
// If valid changes exist, it commits them with the guard's author and message and returns
// a line formatted as: "🌿 commit <sha> on colony/<handle>/work (<n> files)".
// If no files were changed, it returns an empty string.
func (a *Agent) checkAndCommitWorktree(ctx context.Context, it PromptItem, task, worktreeDir string) string {
	if !a.Sandbox || a.WorktreeRepo == "" || worktreeDir == "" {
		return ""
	}
	handle := a.Cfg.Name
	if handle == "" {
		handle = a.getMe().Handle
	}

	// 1. Check status with porcelain -u
	statusOut, err := SandboxedGitExec(ctx, a.WorktreeRepo, worktreeDir, handle, "status", "--porcelain", "-u")
	if err != nil {
		a.Log.Warn("guard: could not check git status for sandboxed worktree", "agent", a.logName(), "err", err)
		return "⚠️ Commit failed: could not check git status; changes left uncommitted in the worktree."
	}
	statusOut = strings.TrimSpace(statusOut)
	if statusOut == "" {
		return ""
	}

	lines := strings.Split(statusOut, "\n")
	var changedFiles []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if len(l) < 3 {
			continue
		}
		filePath := strings.TrimSpace(l[2:])
		if idx := strings.Index(filePath, " -> "); idx != -1 {
			filePath = filePath[idx+4:]
		}
		filePath = strings.Trim(filePath, "\"")
		if filePath != "" && !isCodeGraphPath(filePath) {
			changedFiles = append(changedFiles, filePath)
		}
	}
	if len(changedFiles) == 0 {
		return ""
	}

	cleanWorktree := filepath.Clean(worktreeDir)

	// 2. Safety checks on changed files
	for _, relPath := range changedFiles {
		// Secret name check
		base := filepath.Base(relPath)
		if isSecretName(base) {
			a.Log.Warn("guard: commit refused: changed file matches secret pattern", "agent", a.logName(), "file", relPath)
			return "⚠️ Commit refused: changed file matches secret pattern; changes left uncommitted in the worktree."
		}
		for _, part := range strings.Split(filepath.ToSlash(relPath), "/") {
			if isSecretName(part) {
				a.Log.Warn("guard: commit refused: path contains secret pattern", "agent", a.logName(), "file", relPath)
				return "⚠️ Commit refused: changed file matches secret pattern; changes left uncommitted in the worktree."
			}
		}

		fullPath := filepath.Join(cleanWorktree, relPath)
		fi, err := os.Lstat(fullPath)
		if err != nil {
			if os.IsNotExist(err) {
				// Deleted file, allowed unless it was a symlink pointing outside
				continue
			}
			a.Log.Warn("guard: commit refused: could not stat changed file", "agent", a.logName(), "file", relPath, "err", err)
			return "⚠️ Commit refused: could not stat changed file; changes left uncommitted in the worktree."
		}

		// Symlink pointing outside the worktree check
		if fi.Mode()&os.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(fullPath)
			if err != nil {
				a.Log.Warn("guard: commit refused: invalid symlink", "agent", a.logName(), "file", relPath, "err", err)
				return "⚠️ Commit refused: invalid symlink; changes left uncommitted in the worktree."
			}
			cleanTarget := filepath.Clean(target)
			if !within(cleanTarget, cleanWorktree) && cleanTarget != cleanWorktree {
				a.Log.Warn("guard: commit refused: symlink points outside worktree", "agent", a.logName(), "file", relPath, "target", target)
				return "⚠️ Commit refused: symlink points outside worktree; changes left uncommitted in the worktree."
			}
		}

		// Check if any parent component in the path is an external symlink
		if realPath, err := filepath.EvalSymlinks(fullPath); err == nil {
			cleanReal := filepath.Clean(realPath)
			if !within(cleanReal, cleanWorktree) && cleanReal != cleanWorktree {
				a.Log.Warn("guard: commit refused: path resolves outside worktree", "agent", a.logName(), "file", relPath, "real", cleanReal)
				return "⚠️ Commit refused: symlink points outside worktree; changes left uncommitted in the worktree."
			}
		}

		// Max size 10 MB (10 * 1024 * 1024 bytes) check
		if fi.Mode().IsRegular() && fi.Size() > 10*1024*1024 {
			a.Log.Warn("guard: commit refused: file exceeds 10 MB limit", "agent", a.logName(), "file", relPath, "size", fi.Size())
			return "⚠️ Commit refused: file exceeds 10 MB limit; changes left uncommitted in the worktree."
		}
	}

	// 3. git add -A
	if _, err := SandboxedGitExec(ctx, a.WorktreeRepo, worktreeDir, handle, append([]string{"add", "-A", "--"}, commitPathspec...)...); err != nil {
		a.Log.Warn("guard: git add failed", "agent", a.logName(), "err", err)
		return "⚠️ Commit failed: git add failed; changes left uncommitted in the worktree."
	}

	// 4. git commit
	taskSubject := clipSubject(task, 60)
	firstLine := fmt.Sprintf("colony(%s): %s", handle, taskSubject)
	where := "#" + it.Channel
	if it.DM {
		where = "DM"
	}
	bodyLine := fmt.Sprintf("Requested in %s by @%s", where, it.Author)
	commitMsg := firstLine + "\n\n" + bodyLine
	author := fmt.Sprintf("%s (Colonyhall sandbox) <%s@colonyhall.local>", handle, handle)

	// The identity is set here: the user's global config is not read, and a
	// repository often has no user.name of its own.
	if _, err := SandboxedGitExec(ctx, a.WorktreeRepo, worktreeDir, handle,
		"-c", "user.name="+handle+" (Colonyhall sandbox)", "-c", "user.email="+handle+"@colonyhall.local", "-c", "commit.gpgsign=false",
		"commit", "-m", commitMsg, "--author="+author); err != nil {
		a.Log.Warn("guard: git commit failed", "agent", a.logName(), "err", err)
		return "⚠️ Commit failed: git commit failed; changes left uncommitted in the worktree."
	}

	// 5. Short commit sha and files count
	sha, err := SandboxedGitExec(ctx, a.WorktreeRepo, worktreeDir, handle, "rev-parse", "--short", "HEAD")
	if err != nil {
		a.Log.Warn("guard: could not read commit sha", "agent", a.logName(), "err", err)
		sha = "HEAD"
	}
	branch := a.WorktreeBranch
	if branch == "" {
		branch = "colony/" + handle + "/work"
	}
	return fmt.Sprintf("🌿 commit %s on %s (%d files)", sha, branch, len(changedFiles))
}

// commitPathspec is what the guard commits after a sandboxed run: the whole
// worktree except CodeGraph's index folders (round 39). Their own .gitignore
// and the repository's exclude rule keep them out already; this holds even
// if the agent rewrote that .gitignore, so a 50 MB index is never committed.
var commitPathspec = []string{".", ":(exclude,glob)**/.codegraph*/**", ":(exclude,glob)**/.codegraph*"}

// isCodeGraphPath reports whether a worktree-relative path is in (or is) a
// CodeGraph index folder.
func isCodeGraphPath(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(part, codeGraphIndexDir) {
			return true
		}
	}
	return false
}

// clipSubject shortens s to at most maxRunes, flattening newlines and whitespace.
func clipSubject(s string, maxRunes int) string {
	fields := strings.Fields(s)
	flat := strings.Join(fields, " ")
	runes := []rune(flat)
	if len(runes) <= maxRunes {
		return flat
	}
	return string(runes[:maxRunes])
}
