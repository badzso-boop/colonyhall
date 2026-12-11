// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"colonyhall/internal/guard"
	"colonyhall/internal/testreport"
)

const testUsage = `usage: colony test [flags] -- COMMAND...

Runs a project's test command here, prints its output and streams the
per-test results to the Colonyhall server, so the run can be followed live
(also from a phone). Run it in the project folder.

The server and token come from -server / COLONY_SERVER and -token-file /
COLONY_TOKEN (a personal API token). -offline runs without the server.

example: colony test -level unit -format go-json -- go test -json ./...
`

// runTest is `colony test`; it returns the process exit code: the test
// command's own, or 1 (2 for usage errors) when the run could not happen.
func runTest(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, testUsage)
		fs.PrintDefaults()
	}
	level := fs.String("level", "unit", "test level: unit, integration or e2e")
	format := fs.String("format", "raw", "machine output: "+formatList())
	report := fs.String("report", "", "report file of a non-streamed format (default: stdout)")
	ref := fs.String("ref", "", "branch or tag (default: the current git branch)")
	commit := fs.String("commit", "", "commit (default: the current git HEAD)")
	project := fs.String("project", "", "Focus project id")
	server := fs.String("server", os.Getenv("COLONY_SERVER"), "server URL")
	tokenFile := fs.String("token-file", "", "file holding a personal API token (default: $COLONY_TOKEN)")
	offline := fs.Bool("offline", false, "run locally only, upload nothing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	command := strings.Join(fs.Args(), " ")
	if command == "" {
		fs.Usage()
		return 2
	}
	if *level != "unit" && *level != "integration" && *level != "e2e" {
		_, _ = fmt.Fprintln(stderr, "colony test: -level must be unit, integration or e2e")
		return 2
	}
	dir, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "colony test: %v\n", err)
		return 1
	}
	opt := guard.TestRunOptions{Level: *level, Format: testreport.Format(*format), Command: command, Dir: dir,
		Report: *report, Ref: *ref, Commit: *commit, ProjectID: *project, Offline: *offline, Stdout: stdout, Stderr: stderr}
	if opt.Ref == "" {
		opt.Ref = gitOut(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	}
	if opt.Commit == "" {
		opt.Commit = gitOut(ctx, dir, "rev-parse", "HEAD")
	}
	if cache, err := os.UserCacheDir(); err == nil {
		opt.LockDir = filepath.Join(cache, "colonyhall", "test-locks")
	}
	var client *guard.Client
	if !*offline {
		token, err := testToken(*tokenFile)
		if err != nil || *server == "" {
			_, _ = fmt.Fprintln(stderr, "colony test: set -server (or COLONY_SERVER) and -token-file (or COLONY_TOKEN), or use -offline")
			return 2
		}
		client = &guard.Client{BaseURL: *server, Token: token}
	}
	res, err := guard.RunTests(ctx, client, opt)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "colony test: %v\n", err)
		if res.Status == "" { // the run did not complete
			return 1
		}
	}
	s := res.Summary
	_, _ = fmt.Fprintf(stdout, "\n%s: %d tests, %d passed, %d failed, %d skipped (exit %d)", res.Status, s.Total, s.Passed, s.Failed, s.Skipped, res.ExitCode)
	if res.RunID != "" {
		_, _ = fmt.Fprintf(stdout, ", run %s", res.RunID)
	}
	_, _ = fmt.Fprintln(stdout)
	if res.ExitCode != 0 {
		return res.ExitCode
	}
	if res.Status != "passed" {
		return 1
	}
	return 0
}

func formatList() string {
	names := make([]string, len(testreport.Formats))
	for i, f := range testreport.Formats {
		names[i] = string(f)
	}
	return strings.Join(names, ", ")
}

func testToken(file string) (string, error) {
	if file == "" {
		if t := strings.TrimSpace(os.Getenv("COLONY_TOKEN")); t != "" {
			return t, nil
		}
		return "", errors.New("no token")
	}
	raw, err := os.ReadFile(file) // #nosec G304 -- the user's own token file
	if err != nil {
		return "", err
	}
	t := strings.TrimSpace(string(raw))
	if t == "" {
		return "", errors.New("empty token file")
	}
	return t, nil
}

func gitOut(ctx context.Context, dir string, args ...string) string {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
