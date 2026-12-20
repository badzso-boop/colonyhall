// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"colonyhall/internal/apispec"
	"colonyhall/internal/platform/textutil"
	"colonyhall/internal/testreport"
)

// Test runs (Focus plan, docs/27 §10.5): `colony test` and, later, the
// runs the guard starts for agents and for a person's "run again" run a
// project's test command here, print its output, parse its machine output
// with internal/testreport and stream the per-test results to the server.

const (
	// testBatchCases and testBatchEvery bound how long finished cases wait
	// before they are sent (the live view follows them).
	testBatchCases = 200
	testBatchEvery = 2 * time.Second
	// maxTestOutput caps the stdout kept to parse a report printed on
	// stdout (Jest --json, Bruno); the terminal still gets all of it.
	maxTestOutput = 64 << 20
)

// TestRunOptions describes one local test run.
type TestRunOptions struct {
	Level   string // unit, integration or e2e
	Format  testreport.Format
	Command string // run with sh -c in Dir
	Dir     string
	// Report is the file a non-streamed format writes (JUnit XML, the
	// Playwright JSON report); empty: the report is on stdout.
	Report    string
	Ref       string
	Commit    string
	ProjectID string
	HostID    string
	// RunID is a run the guard already claimed with its host token (a
	// person's "run again"): no new run is started, and the cases and the
	// end go to the host routes.
	RunID string
	// Offline runs without the server (nothing is uploaded).
	Offline bool
	// LockDir holds the per-project, per-level locks; empty: no lock.
	LockDir string
	// Env is added to the command's environment (a compose.test.yaml
	// stack's ports).
	Env    []string
	Stdout io.Writer
	Stderr io.Writer
}

// TestRunResult is what a run ended with.
type TestRunResult struct {
	RunID    string // empty when offline
	Status   string // the server's final status (offline: derived locally)
	ExitCode int
	Summary  testreport.Summary
}

// ErrTestRunLocked means the same project and level already runs here.
var ErrTestRunLocked = errors.New("this project's tests at this level already run on this machine")

// StartTestRun records a run that starts now (POST /test-runs).
func (c *Client) StartTestRun(ctx context.Context, in apispec.TestRunInput) (apispec.TestRun, error) {
	var out apispec.TestRun
	err := c.do(ctx, "POST", "/api/v1/test-runs", in, &out)
	return out, err
}

// ReportTestCases appends finished cases to a running run; host: the
// guard's host route for a run it claimed.
func (c *Client) ReportTestCases(ctx context.Context, runID string, host bool, cases []apispec.TestCaseInput) error {
	return c.do(ctx, "POST", testRunPath(host, runID, "cases"), apispec.ReportTestCasesRequest{Cases: cases}, nil)
}

// FinishTestRun ends a run.
func (c *Client) FinishTestRun(ctx context.Context, runID string, host bool, in apispec.FinishTestRunRequest) (apispec.TestRun, error) {
	var out apispec.TestRun
	err := c.do(ctx, "POST", testRunPath(host, runID, "finish"), in, &out)
	return out, err
}

// QueuedTestRuns lists the runs people queued on this machine (host token).
func (c *Client) QueuedTestRuns(ctx context.Context) ([]apispec.TestRun, error) {
	var out apispec.TestRunList
	err := c.do(ctx, "GET", "/api/v1/host/test-runs", nil, &out)
	return out.TestRuns, err
}

// ClaimTestRun takes a queued run (host token); 409 when another claim won.
func (c *Client) ClaimTestRun(ctx context.Context, runID string) (apispec.TestRun, error) {
	var out apispec.TestRun
	err := c.do(ctx, "POST", testRunPath(true, runID, "claim"), nil, &out)
	return out, err
}

func testRunPath(host bool, runID, action string) string {
	if host {
		return "/api/v1/host/test-runs/" + runID + "/" + action
	}
	return "/api/v1/test-runs/" + runID + "/" + action
}

// RunTests runs a test command, prints its output and, unless offline,
// reports the run and its cases to the server through c.
func RunTests(ctx context.Context, c *Client, opt TestRunOptions) (TestRunResult, error) {
	if opt.Stdout == nil {
		opt.Stdout = io.Discard
	}
	if opt.Stderr == nil {
		opt.Stderr = io.Discard
	}
	if opt.Format == "" {
		opt.Format = testreport.FormatRaw
	}
	if !opt.Format.Valid() {
		return TestRunResult{}, fmt.Errorf("unknown output format %q", opt.Format)
	}
	if strings.TrimSpace(opt.Command) == "" {
		return TestRunResult{}, errors.New("no test command")
	}
	if opt.LockDir != "" {
		unlock, err := lockTestRun(opt.LockDir, opt.Dir, opt.Level)
		if err != nil {
			return TestRunResult{}, err
		}
		defer unlock()
	}
	rep := &caseReporter{ctx: ctx, c: c, seen: map[string]bool{}, runID: opt.RunID, host: opt.RunID != "",
		dir: opt.Dir, stderr: opt.Stderr}
	if !opt.Offline && opt.RunID == "" {
		in := apispec.TestRunInput{Level: apispec.TestRunInputLevel(opt.Level), Command: &opt.Command,
			Ref: textutil.EmptyAsNull(opt.Ref), Commit: textutil.EmptyAsNull(opt.Commit)}
		f := apispec.TestRunInputFormat(opt.Format)
		in.Format = &f
		in.ProjectId = parseUUID(opt.ProjectID)
		in.HostId = parseUUID(opt.HostID)
		run, err := c.StartTestRun(ctx, in)
		if err != nil {
			return TestRunResult{}, fmt.Errorf("start the run on the server: %w", err)
		}
		rep.runID = run.Id.String()
	}

	started := time.Now()
	exitCode, stdout, runErr := runTestCommand(ctx, opt, rep)
	res := TestRunResult{RunID: rep.runID, ExitCode: exitCode}
	cases := rep.all()
	if !opt.Format.Streamed() && opt.Format != testreport.FormatRaw && runErr == nil {
		parsed, err := readReport(opt, stdout)
		if err != nil {
			_, _ = fmt.Fprintf(opt.Stderr, "colony test: %v\n", err)
		}
		testreport.TrimRoot(parsed, opt.Dir)
		rep.add(parsed...)
		cases = rep.all()
	}
	rep.flush(true)
	res.Summary = testreport.Summarize(cases)

	status := ""
	if runErr != nil {
		status = "error"
		_, _ = fmt.Fprintf(opt.Stderr, "colony test: %v\n", runErr)
	}
	if opt.Offline {
		res.Status = localStatus(status, exitCode, res.Summary)
		return res, rep.err
	}
	fin := apispec.FinishTestRunRequest{ExitCode: &exitCode}
	d := time.Since(started).Milliseconds()
	fin.DurationMs = &d
	if status != "" {
		s := apispec.FinishTestRunRequestStatus(status)
		fin.Status = &s
	}
	// Finish even when the run's context was cancelled, so the run does not
	// stay "running" on the server.
	finCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		s := apispec.FinishTestRunRequestStatus("cancelled")
		fin.Status = &s
	}
	run, err := c.FinishTestRun(finCtx, rep.runID, rep.host, fin)
	if err != nil {
		return res, errors.Join(rep.err, fmt.Errorf("finish the run on the server: %w", err))
	}
	res.Status = string(run.Status)
	return res, rep.err
}

func localStatus(status string, exitCode int, s testreport.Summary) string {
	switch {
	case status != "":
		return status
	case exitCode != 0 || s.Failed > 0:
		return "failed"
	}
	return "passed"
}

// runTestCommand runs the command; for a streamed format it parses stdout
// as it arrives and prints one line per finished case instead of the raw
// JSON. It returns the exit code, the kept stdout and an error when the
// command could not run at all.
// findPOSIXShell locates sh (or Git for Windows's sh.exe) on the host.
func findPOSIXShell() string {
	if runtime.GOOS != "windows" {
		return "sh"
	}
	if sh, err := exec.LookPath("sh"); err == nil {
		return sh
	}
	// Git for Windows ships sh.exe alongside git.exe (../bin/sh.exe or ../usr/bin/sh.exe).
	if gitPath, err := exec.LookPath("git"); err == nil {
		gitRoot := filepath.Dir(filepath.Dir(gitPath))
		for _, cand := range []string{
			filepath.Join(gitRoot, "bin", "sh.exe"),
			filepath.Join(gitRoot, "usr", "bin", "sh.exe"),
		} {
			if _, err := os.Stat(cand); err == nil {
				return cand
			}
		}
	}
	return ""
}

func shellCommand(ctx context.Context, command string) *exec.Cmd {
	if sh := findPOSIXShell(); sh != "" {
		return exec.CommandContext(ctx, sh, "-c", command)
	}
	return exec.CommandContext(ctx, "cmd.exe", "/C", command)
}

func runTestCommand(ctx context.Context, opt TestRunOptions, rep *caseReporter) (int, []byte, error) {
	cmd := shellCommand(ctx, opt.Command)
	cmd.Dir = opt.Dir
	if len(opt.Env) > 0 {
		cmd.Env = append(os.Environ(), opt.Env...)
	}
	cmd.Stderr = opt.Stderr
	setProcessGroup(cmd)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return -1, nil, err
	}
	if err := cmd.Start(); err != nil {
		return -1, nil, err
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // send finished cases at least every testBatchEvery
		defer wg.Done()
		t := time.NewTicker(testBatchEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				rep.flush(false)
			}
		}
	}()
	var kept bytes.Buffer
	if opt.Format.Streamed() {
		stream := testreport.NewGoStream()
		sc := bufio.NewScanner(pipe)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			line := sc.Bytes()
			if !bytes.HasPrefix(bytes.TrimSpace(line), []byte("{")) {
				_, _ = fmt.Fprintf(opt.Stdout, "%s\n", line) // a build error, a plain print
				continue
			}
			for _, ev := range stream.Line(line) {
				if ev.Started {
					continue
				}
				cs := []testreport.Case{ev.Case}
				testreport.TrimRoot(cs, opt.Dir)
				printCase(opt.Stdout, cs[0])
				rep.add(cs...)
			}
		}
		_, _ = io.Copy(io.Discard, pipe)
	} else {
		_, _ = io.Copy(io.MultiWriter(opt.Stdout, &limitWriter{w: &kept, n: maxTestOutput}), pipe)
	}
	err = cmd.Wait()
	close(stop)
	wg.Wait()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0, kept.Bytes(), nil
	case errors.As(err, &exitErr):
		return exitErr.ExitCode(), kept.Bytes(), nil
	}
	return -1, kept.Bytes(), err
}

func readReport(opt TestRunOptions, stdout []byte) ([]testreport.Case, error) {
	if opt.Report == "" {
		return testreport.Parse(opt.Format, bytes.NewReader(stdout))
	}
	path := opt.Report
	if !filepath.IsAbs(path) {
		path = filepath.Join(opt.Dir, path)
	}
	f, err := os.Open(path) // #nosec G304 -- the project's own report file
	if err != nil {
		return nil, fmt.Errorf("read the test report: %w", err)
	}
	defer func() { _ = f.Close() }()
	return testreport.Parse(opt.Format, f)
}

func printCase(w io.Writer, c testreport.Case) {
	mark := map[testreport.Status]string{testreport.StatusPassed: "✓", testreport.StatusFailed: "✗", testreport.StatusSkipped: "-"}[c.Status]
	_, _ = fmt.Fprintf(w, "%s %s › %s (%.2fs)\n", mark, c.File, c.Name, c.Duration.Seconds())
	if c.Status == testreport.StatusFailed && c.Message != "" {
		for _, l := range strings.Split(c.Message, "\n") {
			_, _ = fmt.Fprintf(w, "    %s\n", l)
		}
	}
}

// caseReporter collects finished cases and sends them in batches; a case
// key is reported once (the server refuses a repeat).
type caseReporter struct {
	ctx   context.Context
	c     *Client
	runID string
	host  bool // the run was claimed with the host token
	// dir is the project folder: only attachments inside it are sent.
	dir     string
	stderr  io.Writer
	mu      sync.Mutex
	cases   []testreport.Case
	pending []testreport.Case
	seen    map[string]bool
	err     error
}

func (r *caseReporter) add(cs ...testreport.Case) {
	r.mu.Lock()
	for _, c := range cs {
		if c.Status == testreport.StatusRunning || r.seen[c.Key()] {
			continue
		}
		r.seen[c.Key()] = true
		r.cases = append(r.cases, c)
		r.pending = append(r.pending, c)
	}
	full := len(r.pending) >= testBatchCases
	r.mu.Unlock()
	if full {
		r.flush(false)
	}
}

func (r *caseReporter) all() []testreport.Case {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]testreport.Case(nil), r.cases...)
}

// flush sends the pending cases; final also sends what remains after a
// cancelled context.
func (r *caseReporter) flush(final bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runID == "" {
		r.pending = nil
		return
	}
	ctx := r.ctx
	if final {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(r.ctx), 30*time.Second)
		defer cancel()
	}
	for len(r.pending) > 0 {
		n := min(len(r.pending), testBatchCases)
		batch := make([]apispec.TestCaseInput, 0, n)
		for _, c := range r.pending[:n] {
			in := caseToAPI(c)
			if atts := r.uploadAttachments(ctx, c); len(atts) > 0 {
				in.Attachments = &atts
			}
			batch = append(batch, in)
		}
		if err := r.c.ReportTestCases(ctx, r.runID, r.host, batch); err != nil {
			r.err = errors.Join(r.err, fmt.Errorf("report test cases: %w", err))
			r.pending = nil
			return
		}
		r.pending = r.pending[n:]
	}
}

func caseToAPI(c testreport.Case) apispec.TestCaseInput {
	d := c.Duration.Milliseconds()
	out := apispec.TestCaseInput{Name: c.Name, Status: apispec.TestCaseStatus(c.Status), DurationMs: &d,
		File: textutil.EmptyAsNull(c.File), Message: textutil.EmptyAsNull(c.Message), Location: textutil.EmptyAsNull(c.Location)}
	if c.Flaky {
		t := true
		out.Retried = &t
	}
	// Attachments are uploaded first (caseReporter.uploadAttachments).
	return out
}

func parseUUID(s string) *uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

// limitWriter keeps at most n bytes and drops the rest.
type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

// lockTestRun takes the machine-wide lock of a project folder and level
// (docs/27 §10.5: one run of a project's level at a time on a machine).
func lockTestRun(lockDir, dir, level string) (func(), error) {
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(dir)
	sum := sha256.Sum256([]byte(abs + "\x00" + level))
	return lockFile(filepath.Join(lockDir, hex.EncodeToString(sum[:8])+".lock"))
}
