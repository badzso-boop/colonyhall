// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"colonyhall/internal/testreport"
)

func TestRunTestsOffline(t *testing.T) {
	var out bytes.Buffer
	res, err := RunTests(context.Background(), nil, TestRunOptions{Level: "unit", Format: testreport.FormatRaw,
		Command: "echo hello; exit 3", Dir: t.TempDir(), Offline: true, Stdout: &out})
	if err != nil || res.Status != "failed" || res.ExitCode != 3 || res.RunID != "" || out.String() != "hello\n" {
		t.Fatalf("offline = %+v, %v, %q", res, err, out.String())
	}
	res, err = RunTests(context.Background(), nil, TestRunOptions{Level: "unit", Command: "true", Dir: t.TempDir(), Offline: true})
	if err != nil || res.Status != "passed" {
		t.Fatalf("passing offline = %+v, %v", res, err)
	}
	if _, err := RunTests(context.Background(), nil, TestRunOptions{Level: "unit", Format: "tap", Command: "true", Offline: true}); err == nil {
		t.Fatal("unknown format accepted")
	}
}

// One run of a project's level at a time on a machine.
func TestRunTestsLock(t *testing.T) {
	locks, dir := t.TempDir(), t.TempDir()
	unlock, err := lockTestRun(locks, dir, "unit")
	if err != nil {
		t.Fatal(err)
	}
	_, err = RunTests(context.Background(), nil, TestRunOptions{Level: "unit", Command: "true", Dir: dir, Offline: true, LockDir: locks})
	if !errors.Is(err, ErrTestRunLocked) {
		t.Fatalf("second run: %v, want ErrTestRunLocked", err)
	}
	if _, err := RunTests(context.Background(), nil, TestRunOptions{Level: "e2e", Command: "true", Dir: dir, Offline: true, LockDir: locks}); err != nil {
		t.Fatalf("other level: %v", err)
	}
	unlock()
	if _, err := RunTests(context.Background(), nil, TestRunOptions{Level: "unit", Command: "true", Dir: dir, Offline: true, LockDir: locks}); err != nil {
		t.Fatalf("after unlock: %v", err)
	}
}
