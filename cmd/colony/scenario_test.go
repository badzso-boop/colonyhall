// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunScenario(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.yaml")
	bad := filepath.Join(dir, "bad.yaml")
	junit := filepath.Join(dir, "cli.xml")
	if err := os.WriteFile(ok, []byte("steps:\n  - name: hello\n    run: echo hello\n    expect: hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("steps:\n  - name: wrong\n    run: echo no\n    expect: yes\n  - name: later\n    run: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := runScenario(context.Background(), []string{"run", "-junit", junit, "-dir", dir, ok}, &out, &errOut); code != 0 {
		t.Fatalf("a passing scenario: %d %s %s", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := runScenario(context.Background(), []string{"run", "-junit", junit, "-dir", dir, ok, bad}, &out, &errOut); code != 1 {
		t.Fatalf("a failing scenario: %d", code)
	}
	if s := out.String(); !strings.Contains(s, "FAIL "+bad+": wrong") || !strings.Contains(s, "skip "+bad+": later") {
		t.Fatalf("output: %s", s)
	}
	data, err := os.ReadFile(junit)
	if err != nil || !strings.Contains(string(data), `name="wrong"`) || !strings.Contains(string(data), "<skipped>") {
		t.Fatalf("junit: %s %v", data, err)
	}
	if code := runScenario(context.Background(), []string{"list"}, &out, &errOut); code != 2 {
		t.Fatalf("usage: %d", code)
	}
}
