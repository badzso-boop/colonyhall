// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"colonyhall/internal/scenario"
)

const scenarioUsage = `usage: colony scenario run [-junit FILE] [-dir DIR] [-timeout D] FILE...

Runs the Focus CLI scenarios (tests/cli/*.yaml): each step's command in
DIR with sh -c, its exit code and output checked; a failure stops that
scenario. -junit writes a JUnit report, so the run streams to the server
like any other test:

  colony test -level e2e -format junit -report cli.xml -- colony scenario run -junit cli.xml tests/cli/*.yaml
`

// runScenario is `colony scenario`; it returns the exit code: 0 when every
// step passed, 1 on a failure, 2 on a usage error.
func runScenario(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "run" {
		_, _ = fmt.Fprint(stderr, scenarioUsage)
		return 2
	}
	fs := flag.NewFlagSet("scenario run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, scenarioUsage)
		fs.PrintDefaults()
	}
	junit := fs.String("junit", "", "write a JUnit XML report to this file")
	dir := fs.String("dir", ".", "the folder the commands run in")
	timeout := fs.Duration("timeout", scenario.DefaultLimit, "the time limit of one step")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return 2
	}
	var all []scenario.FileResults
	failed := false
	for _, path := range fs.Args() {
		data, err := os.ReadFile(path)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "colony scenario: %v\n", err)
			return 2
		}
		sc, err := scenario.Parse(data)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "colony scenario: %s: %v\n", path, err)
			return 2
		}
		res := scenario.Run(ctx, sc, *dir, *timeout)
		for _, r := range res {
			mark := "ok  "
			if !r.Passed {
				mark, failed = "FAIL", true
			}
			_, _ = fmt.Fprintf(stdout, "%s %s: %s (%s)\n", mark, path, r.Step.Name, r.Duration.Round(time.Millisecond))
			if !r.Passed {
				_, _ = fmt.Fprintf(stdout, "     $ %s\n     %s\n%s\n", r.Step.Run, r.Message, r.Output)
			}
		}
		for _, st := range sc.Steps[len(res):] {
			_, _ = fmt.Fprintf(stdout, "skip %s: %s\n", path, st.Name)
		}
		all = append(all, scenario.FileResults{Path: path, Scenario: sc, Results: res})
	}
	if *junit != "" {
		f, err := os.Create(*junit)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "colony scenario: %v\n", err)
			return 1
		}
		if err := scenario.WriteJUnit(f, all); err != nil {
			_ = f.Close()
			_, _ = fmt.Fprintf(stderr, "colony scenario: %v\n", err)
			return 1
		}
		if err := f.Close(); err != nil {
			_, _ = fmt.Fprintf(stderr, "colony scenario: %v\n", err)
			return 1
		}
	}
	if failed {
		return 1
	}
	return 0
}
