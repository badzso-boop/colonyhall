// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/testreport"
)

// A person's "run again" (Focus plan, docs/27 §10.5): the server queues a
// run of a project's test command on a machine and pokes its guard on
// /ws/host. The guard claims it with its host token and runs it in the
// project's checkout here, the same way as `colony test`. The command
// comes from the project's settings on the server, never from the web
// request, and only when guard.yaml has projects.run_tests.

const (
	// testQueuePoll is the fallback when a wake frame was missed.
	testQueuePoll = time.Minute
	// testQueueOff is the poll while the server's Focus switch is off.
	testQueueOff = 10 * time.Minute
	// maxQueuedRunLog caps one run's output file.
	maxQueuedRunLog = 16 << 20
	// queuedRunTimeout ends a run that hangs.
	queuedRunTimeout = 2 * time.Hour
)

// wakeTestRuns asks the test queue loop to look now; it never blocks.
func (s *Supervisor) wakeTestRuns() {
	if s.testRunWake == nil {
		return
	}
	select {
	case s.testRunWake <- struct{}{}:
	default:
	}
}

// runQueuedTests runs the queued test runs of this machine one at a time.
func (s *Supervisor) runQueuedTests(ctx context.Context) {
	wait := 30 * time.Second // the first project scan comes first
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.testRunWake:
			timer.Stop()
		}
		wait = s.drainTestQueue(ctx)
	}
}

// drainTestQueue runs what is queued now and returns when to look again.
func (s *Supervisor) drainTestQueue(ctx context.Context) time.Duration {
	s.mu.Lock()
	scanned := s.projectsScanned
	s.mu.Unlock()
	if !scanned {
		return 30 * time.Second
	}
	runs, err := s.host.QueuedTestRuns(ctx)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return testQueueOff
	}
	if err != nil {
		if ctx.Err() == nil {
			s.Log.Warn("guard: test run queue", "err", err)
		}
		return testQueuePoll
	}
	for _, r := range runs {
		if ctx.Err() != nil {
			break
		}
		s.runQueuedTest(ctx, r)
	}
	return testQueuePoll
}

// runQueuedTest claims and runs one queued run; every claimed run is
// finished, also when it could not start.
func (s *Supervisor) runQueuedTest(ctx context.Context, r apispec.TestRun) {
	runID := r.Id.String()
	dir := s.checkoutOf(r)
	run, err := s.host.ClaimTestRun(ctx, runID)
	var ae *APIError
	if errors.As(err, &ae) && (ae.Status == http.StatusConflict || ae.Status == http.StatusNotFound) {
		return // taken or withdrawn meanwhile
	}
	if err != nil {
		if ctx.Err() == nil {
			s.Log.Warn("guard: claim test run", "run", runID, "err", err)
		}
		return
	}
	log := s.Log.With("run", runID, "level", run.Level)
	fail := func(why string, err error) {
		log.Warn("guard: test run could not start: "+why, "err", err)
		s.finishTestRunError(ctx, runID)
	}
	if dir == "" {
		fail("no checkout of the project on this machine", nil)
		return
	}
	if strings.TrimSpace(run.Command) == "" {
		fail("the project has no command for this level", nil)
		return
	}
	format := testreport.Format(run.Format)
	if format == "" {
		format = testreport.FormatRaw
	}
	if !format.Valid() {
		fail("unknown output format", fmt.Errorf("%q", run.Format))
		return
	}

	runCtx, cancel := context.WithTimeout(ctx, queuedRunTimeout)
	defer cancel()
	workDir, cleanup, err := checkoutAt(runCtx, dir, run.Ref, run.Commit, filepath.Join(s.stateDir(), "test-worktrees", runID))
	if err != nil {
		fail("checkout of the requested ref", err)
		return
	}
	defer cleanup()

	out, closeOut := s.testRunLog(runID, log)
	defer closeOut()
	var env []string
	if needsTestStack(workDir, string(run.Level)) {
		stack, err := s.startTestStack(runCtx, workDir, runID)
		if err != nil {
			_, _ = fmt.Fprintf(out, "colony: %s could not start: %v\n", TestComposeFile, err)
			fail("test stack ("+TestComposeFile+")", err)
			return
		}
		defer stack.Stop()
		env = stack.Env
		log.Info("guard: test stack started", "project", testStackProject(runID))
	}
	opt := TestRunOptions{Level: string(run.Level), Format: format, Command: run.Command, Dir: workDir,
		Ref: run.Ref, Commit: run.Commit, RunID: runID, Env: env, Stdout: out, Stderr: out,
		LockDir: filepath.Join(s.stateDir(), "test-locks")}
	log.Info("guard: test run started", "dir", workDir, "ref", run.Ref, "commit", run.Commit)
	res, err := RunTests(runCtx, s.host, opt)
	if err != nil && res.Status == "" {
		fail("run", err)
		return
	}
	if err != nil {
		log.Warn("guard: test run reporting", "err", err)
	}
	log.Info("guard: test run finished", "status", res.Status, "exit", res.ExitCode,
		"total", res.Summary.Total, "failed", res.Summary.Failed)
}

// startTestStack starts the run's compose.test.yaml with this machine's
// preview settings (host, port range).
func (s *Supervisor) startTestStack(ctx context.Context, dir, runID string) (*TestStack, error) {
	if s.previews == nil {
		return nil, errors.New("previews are off on this machine")
	}
	runner, _ := s.previews.Runner.(TestStackRunner)
	return startTestStack(ctx, runner, s.previews.Ports, s.previews.PreviewHost, dir, s.stateDir(), runID)
}

// finishTestRunError ends a claimed run that could not run.
func (s *Supervisor) finishTestRunError(ctx context.Context, runID string) {
	finCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	st := apispec.FinishTestRunRequestStatus("error")
	if _, err := s.host.FinishTestRun(finCtx, runID, true, apispec.FinishTestRunRequest{Status: &st}); err != nil {
		s.Log.Warn("guard: finish test run", "run", runID, "err", err)
	}
}

// checkoutOf returns this machine's checkout of the run's project, or "".
func (s *Supervisor) checkoutOf(r apispec.TestRun) string {
	if r.ProjectId == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.projectLocs {
		if l.ProjectID == r.ProjectId.String() {
			return l.Path
		}
	}
	return ""
}

// testRunLog opens the run's output file in the guard's state folder; on
// failure the output is dropped.
func (s *Supervisor) testRunLog(runID string, log interface{ Warn(string, ...any) }) (io.Writer, func()) {
	dir := filepath.Join(s.stateDir(), "test-runs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Warn("guard: test run log", "err", err)
		return io.Discard, func() {}
	}
	f, err := os.OpenFile(filepath.Join(dir, runID+".log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 -- runID is a UUID from the server
	if err != nil {
		log.Warn("guard: test run log", "err", err)
		return io.Discard, func() {}
	}
	return &limitWriter{w: f, n: maxQueuedRunLog}, func() { _ = f.Close() }
}

// checkoutAt returns the folder to run in: the checkout itself when no ref
// or commit is asked for (or it is already there), otherwise a detached
// git worktree at it under tmp, removed by cleanup. The checkout's own
// working tree is never switched.
func checkoutAt(ctx context.Context, dir, ref, commit, tmp string) (string, func(), error) {
	want := strings.TrimSpace(commit)
	if want == "" {
		want = strings.TrimSpace(ref)
	}
	if want == "" {
		return dir, func() {}, nil
	}
	if strings.HasPrefix(want, "-") {
		return "", nil, fmt.Errorf("bad ref %q", want)
	}
	head, _ := gitIn(ctx, dir, "rev-parse", "HEAD")
	target, err := gitIn(ctx, dir, "rev-parse", "--verify", "--quiet", want+"^{commit}")
	if err != nil {
		// Not here yet: fetch it from the checkout's default remote.
		if _, ferr := gitIn(ctx, dir, "fetch", "--quiet", "origin", "--", want); ferr != nil {
			return "", nil, fmt.Errorf("%s is not in the checkout and could not be fetched: %w", want, ferr)
		}
		if target, err = gitIn(ctx, dir, "rev-parse", "--verify", "--quiet", "FETCH_HEAD^{commit}"); err != nil {
			return "", nil, err
		}
	}
	if target == head {
		if dirty, _ := gitIn(ctx, dir, "status", "--porcelain", "--untracked-files=no"); dirty == "" {
			return dir, func() {}, nil
		}
	}
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(filepath.Dir(tmp), 0o700); err != nil {
		return "", nil, err
	}
	if _, err := gitIn(ctx, dir, "worktree", "add", "--detach", "--quiet", tmp, target); err != nil {
		return "", nil, err
	}
	cleanup := func() {
		c, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := gitIn(c, dir, "worktree", "remove", "--force", tmp); err != nil {
			_ = os.RemoveAll(tmp)
			_, _ = gitIn(c, dir, "worktree", "prune")
		}
	}
	return tmp, cleanup, nil
}

func gitIn(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) // #nosec G204 -- fixed git subcommands
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
