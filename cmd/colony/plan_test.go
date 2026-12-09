// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"colonyhall/internal/planfile"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commitPlan(t *testing.T, dir, text, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "docs/plans/p1-quiz.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", msg)
}

// The CI side of the append-only rule: every commit since the base is
// compared with the version before it, so a change hidden by a later
// commit is still caught.
func TestPlanCheckWalksEveryCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(dir, "docs/plans"), 0o755); err != nil {
		t.Fatal(err)
	}
	n := 0
	doc := planfile.New("P-1", "Quiz", func() string { n++; return fmt.Sprintf("00000000-0000-7000-8000-%012d", n) })
	base := planfile.Render(doc)
	commitPlan(t, dir, base, "template")
	git(t, dir, "checkout", "-q", "-b", "docs/plan-p1-quiz")

	para := "<!-- §id=00000000-0000-7000-8000-000000000100 kind=paragraph -->\nUse a results table.\n"
	withPara := strings.Replace(base, "\n<!-- §id=00000000-0000-7000-8000-000000000005", "\n"+para+"\n<!-- §id=00000000-0000-7000-8000-000000000005", 1)
	commitPlan(t, dir, withPara, "add a paragraph")
	commitPlan(t, dir, strings.Replace(withPara, "Use a results table.", "Use a results table. Add an index.", 1), "extend it")

	var out bytes.Buffer
	if got, err := checkPlans(gitRepo{dir}, "main", nil, &out); err != nil || got != 0 {
		t.Fatalf("append-only history: %d %v\n%s", got, err, out.String())
	}

	// Rewrite the paragraph, then restore the text in the next commit: the
	// end state equals an allowed one, but the rewrite is still reported.
	commitPlan(t, dir, strings.Replace(withPara, "Use a results table.", "Use a view.", 1), "rewrite")
	commitPlan(t, dir, strings.Replace(withPara, "Use a results table.", "Use a results table. Add an index.", 1), "restore")
	out.Reset()
	got, err := checkPlans(gitRepo{dir}, "main", nil, &out)
	if err != nil || got == 0 || !strings.Contains(out.String(), "can only be extended at its end") {
		t.Fatalf("a rewrite must be reported: %d %v\n%s", got, err, out.String())
	}
	if code := runPlan([]string{"check", "--repo", dir, "--base", "main"}, &out, &out); code != 1 {
		t.Fatalf("exit code %d, want 1", code)
	}

	// Without --base only the structure of the work tree is checked.
	out.Reset()
	if code := runPlan([]string{"check", "--repo", dir}, &out, &out); code != 0 {
		t.Fatalf("structure only: %d\n%s", code, out.String())
	}
	if err := os.WriteFile(filepath.Join(dir, "docs/plans/p1-quiz.md"), []byte("# P-1: Quiz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runPlan([]string{"check", "--repo", dir}, &out, &out); code != 1 || !strings.Contains(out.String(), "chapter 1 (Cél és háttér) is missing") {
		t.Fatalf("a broken work tree file: %d\n%s", code, out.String())
	}

	// Deleting a plan file is reported.
	git(t, dir, "checkout", "-q", "--", ".")
	git(t, dir, "rm", "-q", "docs/plans/p1-quiz.md")
	git(t, dir, "-c", "user.name=t", "commit", "-q", "-m", "drop")
	out.Reset()
	if got, _ := checkPlans(gitRepo{dir}, "main", nil, &out); got == 0 || !strings.Contains(out.String(), "cannot be deleted") {
		t.Fatalf("a deleted plan file: %d\n%s", got, out.String())
	}
}
