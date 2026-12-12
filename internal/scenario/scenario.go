// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package scenario is the Focus CLI scenario (docs/27 10.2): a project's
// `tests/cli/*.yaml` lists terminal steps (a command, the pattern its
// output must match, its exit code). `colony scenario run` runs them and
// writes a JUnit report, so `colony test -format junit` streams the
// results like any other test; the Focus panel shows the steps with the
// latest result, each with its command to copy.
//
//	name: quiz CLI
//	steps:
//	  - name: help
//	    run: quiz --help
//	    expect: "Usage:"      # a regular expression on stdout+stderr
//	    exit: 0               # default 0
//
// The package depends on the standard library and yaml only, so both the
// server and the colony CLI use it.
package scenario

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Limits of one scenario file.
const (
	MaxSteps     = 100
	MaxRun       = 2000
	MaxName      = 200
	MaxOutput    = 64 << 10
	DefaultLimit = 60 * time.Second
)

// ErrInvalid: the file is not a scenario.
var ErrInvalid = errors.New("scenario: not a valid scenario")

// Step is one command of a scenario.
type Step struct {
	Name   string `yaml:"name" json:"name"`
	Run    string `yaml:"run" json:"run"`
	Expect string `yaml:"expect,omitempty" json:"expect,omitempty"`
	Exit   int    `yaml:"exit,omitempty" json:"exit"`
}

// Scenario is a file's steps.
type Scenario struct {
	Name  string `yaml:"name"`
	Steps []Step `yaml:"steps"`
}

// Parse reads and checks a scenario; a step without a name is "step N".
func Parse(data []byte) (Scenario, error) {
	var sc Scenario
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&sc); err != nil {
		return Scenario{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if len(sc.Steps) == 0 || len(sc.Steps) > MaxSteps || utf8.RuneCountInString(sc.Name) > MaxName {
		return Scenario{}, fmt.Errorf("%w: 1-%d steps", ErrInvalid, MaxSteps)
	}
	for i := range sc.Steps {
		st := &sc.Steps[i]
		st.Name, st.Run = strings.TrimSpace(st.Name), strings.TrimSpace(st.Run)
		if st.Name == "" {
			st.Name = fmt.Sprintf("step %d", i+1)
		}
		if st.Run == "" || len(st.Run) > MaxRun || utf8.RuneCountInString(st.Name) > MaxName || st.Exit < 0 || st.Exit > 255 {
			return Scenario{}, fmt.Errorf("%w: step %d needs a run command (at most %d bytes) and an exit code 0-255", ErrInvalid, i+1, MaxRun)
		}
		if _, err := regexp.Compile(st.Expect); err != nil {
			return Scenario{}, fmt.Errorf("%w: step %d: expect: %w", ErrInvalid, i+1, err)
		}
	}
	return sc, nil
}

// Result is one step's outcome.
type Result struct {
	Step     Step
	Passed   bool
	ExitCode int
	Output   string
	Message  string
	Duration time.Duration
}

// Run runs the steps one by one in dir with sh -c, each within limit, and
// stops after the first failure (the later steps build on the earlier
// ones): they are reported as skipped (no Result).
func Run(ctx context.Context, sc Scenario, dir string, limit time.Duration) []Result {
	if limit <= 0 {
		limit = DefaultLimit
	}
	var out []Result
	for _, st := range sc.Steps {
		res := runStep(ctx, st, dir, limit)
		out = append(out, res)
		if !res.Passed || ctx.Err() != nil {
			break
		}
	}
	return out
}

type capped struct {
	buf bytes.Buffer
}

func (c *capped) Write(p []byte) (int, error) {
	if room := MaxOutput - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func runStep(ctx context.Context, st Step, dir string, limit time.Duration) Result {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", st.Run)
	cmd.Dir = dir
	var outBuf capped
	cmd.Stdout, cmd.Stderr = &outBuf, &outBuf
	cmd.WaitDelay = time.Second // a child that keeps the output open does not hold the step
	start := time.Now()
	err := cmd.Run()
	res := Result{Step: st, Duration: time.Since(start), Output: strings.ToValidUTF8(outBuf.buf.String(), "?")}
	var exitErr *exec.ExitError
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		res.ExitCode, res.Message = -1, fmt.Sprintf("timed out after %s", limit)
		return res
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
	case err != nil:
		res.ExitCode, res.Message = -1, err.Error()
		return res
	}
	if res.ExitCode != st.Exit {
		res.Message = fmt.Sprintf("exit code %d, expected %d", res.ExitCode, st.Exit)
		return res
	}
	if st.Expect != "" && !regexp.MustCompile(st.Expect).MatchString(res.Output) {
		res.Message = fmt.Sprintf("the output does not match %q", st.Expect)
		return res
	}
	res.Passed = true
	return res
}

type junitSuites struct {
	XMLName xml.Name     `xml:"testsuites"`
	Suites  []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	File      string        `xml:"file,attr"`
	ClassName string        `xml:"classname,attr"`
	Name      string        `xml:"name,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
	Skipped   *struct{}     `xml:"skipped,omitempty"`
	SystemOut string        `xml:"system-out,omitempty"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

// FileResults are one scenario file's results.
type FileResults struct {
	Path     string
	Scenario Scenario
	Results  []Result
}

// WriteJUnit writes the results as JUnit XML: a suite per file, a case per
// step (file = the scenario's path, name = the step's), the steps after a
// failure skipped.
func WriteJUnit(w io.Writer, files []FileResults) error {
	var doc junitSuites
	for _, f := range files {
		s := junitSuite{Name: f.Path, Tests: len(f.Scenario.Steps)}
		for i, st := range f.Scenario.Steps {
			c := junitCase{File: f.Path, ClassName: f.Path, Name: st.Name, Time: "0"}
			if i >= len(f.Results) {
				c.Skipped = &struct{}{}
				s.Skipped++
				s.Cases = append(s.Cases, c)
				continue
			}
			r := f.Results[i]
			c.Time = fmt.Sprintf("%.3f", r.Duration.Seconds())
			if !r.Passed {
				c.Failure = &junitFailure{Message: r.Message, Text: "$ " + st.Run + "\n" + r.Output}
				s.Failures++
			} else {
				c.SystemOut = r.Output
			}
			s.Cases = append(s.Cases, c)
		}
		doc.Suites = append(doc.Suites, s)
	}
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}
