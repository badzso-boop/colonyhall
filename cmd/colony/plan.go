// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"colonyhall/internal/planfile"
)

// planDir is where a project keeps its plan files (docs/27 5.1).
const planDir = "docs/plans"

// runPlan is `colony plan check`: the CI side of the plan's append-only rule
// (docs/27 5.1, F1a). With --base it checks every commit since the base that
// touched a plan file against the version before it; without it only the
// structure of the files given (or of the tracked docs/plans/*.md), as they are in the work tree.
func runPlan(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "check" {
		_, _ = fmt.Fprintln(stderr, "usage: colony plan check [--base REF] [--repo DIR] [FILE...]")
		return 2
	}
	fs := flag.NewFlagSet("plan check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	base := fs.String("base", "", "compare every commit since this ref (e.g. origin/main); without it only the structure is checked")
	repo := fs.String("repo", ".", "the repository")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	g := gitRepo{dir: *repo}
	n, err := checkPlans(g, *base, fs.Args(), stdout)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "colony plan check: %v\n", err)
		return 2
	}
	if n > 0 {
		_, _ = fmt.Fprintf(stdout, "%d problem(s) in the plan files\n", n)
		return 1
	}
	return 0
}

type gitRepo struct{ dir string }

func (g gitRepo) run(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", g.dir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// show returns a file at a commit; ok is false when it does not exist there.
func (g gitRepo) show(rev, file string) (string, bool, error) {
	if _, err := g.run("cat-file", "-e", rev+":"+file); err != nil {
		return "", false, nil
	}
	s, err := g.run("show", rev+":"+file)
	return s, err == nil, err
}

func isPlanFile(f string) bool {
	return path.Dir(f) == planDir && strings.HasSuffix(f, ".md") && path.Base(f) != "README.md"
}

func checkPlans(g gitRepo, base string, files []string, out io.Writer) (int, error) {
	problems := 0
	report := func(file, where string, ps []planfile.Problem) {
		for _, p := range ps {
			_, _ = fmt.Fprintf(out, "%s%s: %s\n", file, where, p)
			problems++
		}
	}
	if base == "" {
		if len(files) == 0 {
			ls, err := g.run("ls-files", "--", planDir)
			if err != nil {
				return 0, err
			}
			for _, f := range strings.Fields(ls) {
				if isPlanFile(f) {
					files = append(files, f)
				}
			}
		}
		for _, f := range files {
			b, err := os.ReadFile(filepath.Join(g.dir, f))
			if err != nil {
				return problems, err
			}
			s := string(b)
			_, ps := planfile.Parse(s)
			report(f, "", ps)
		}
		return problems, nil
	}
	if len(files) == 0 {
		changed, err := g.run("diff", "--name-status", "--no-renames", base+"...HEAD", "--", planDir)
		if err != nil {
			return 0, err
		}
		for _, line := range strings.Split(strings.TrimSpace(changed), "\n") {
			st, f, ok := strings.Cut(line, "\t")
			if !ok || !isPlanFile(f) {
				continue
			}
			if st == "D" {
				report(f, "", []planfile.Problem{{Code: planfile.CodeRemoved, Text: "a plan file cannot be deleted"}})
				continue
			}
			files = append(files, f)
		}
	}
	mb, err := g.run("merge-base", base, "HEAD")
	if err != nil {
		return 0, err
	}
	from := strings.TrimSpace(mb)
	for _, f := range files {
		revs, err := g.run("rev-list", "--reverse", "--first-parent", from+"..HEAD", "--", f)
		if err != nil {
			return problems, err
		}
		prevText, had, err := g.show(from, f)
		if err != nil {
			return problems, err
		}
		var prev planfile.Doc
		if had {
			prev, _ = planfile.Parse(prevText)
		}
		for _, rev := range strings.Fields(revs) {
			s, ok, err := g.show(rev, f)
			if err != nil {
				return problems, err
			}
			short := rev[:min(len(rev), 8)]
			if !ok {
				report(f, " @"+short, []planfile.Problem{{Code: planfile.CodeRemoved, Text: "a plan file cannot be deleted"}})
				had = false
				continue
			}
			next, ps := planfile.Parse(s)
			report(f, " @"+short, ps)
			if had {
				report(f, " @"+short, planfile.Check(prev, next, planfile.Rules{}))
			}
			prev, had = next, true
		}
	}
	return problems, nil
}
