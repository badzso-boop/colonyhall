// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testreport

import (
	"bufio"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

// goEvent is one line of `go test -json` (cmd/test2json).
type goEvent struct {
	Time    time.Time
	Action  string
	Package string
	Test    string
	Elapsed float64
	Output  string
}

// Event is a change the live view shows: a case started or finished.
type Event struct {
	Case Case
	// Started is true for a case that has just started (Case.Status is
	// StatusRunning); otherwise the case has finished.
	Started bool
}

// GoStream parses `go test -json` line by line while the tests run. It is
// not safe for concurrent use.
type GoStream struct {
	output  map[string]*strings.Builder // per package+test, until it ends
	started map[string]bool
	order   []string // finished case keys, in order
	final   map[string]Case
	failed  map[string]bool // packages with a failed test
}

// NewGoStream returns an empty stream parser.
func NewGoStream() *GoStream {
	return &GoStream{
		output:  map[string]*strings.Builder{},
		started: map[string]bool{},
		final:   map[string]Case{},
		failed:  map[string]bool{},
	}
}

// goKey identifies a test (or a package, with test == "") in the stream.
func goKey(pkg, test string) string { return pkg + "\x00" + test }

// goFileLine finds the first "name_test.go:12:" in test output.
var goFileLine = regexp.MustCompile(`([A-Za-z0-9_./-]+\.go):(\d+)`)

// Line consumes one line of output. Lines that are not test2json events
// (for example a build error printed before any event) are ignored here;
// the runner keeps the raw output separately. It returns the events the
// line produced (none, a start, or a finish).
func (s *GoStream) Line(line []byte) []Event {
	var e goEvent
	if len(line) == 0 || line[0] != '{' || json.Unmarshal(line, &e) != nil {
		return nil
	}
	key := goKey(e.Package, e.Test)
	switch e.Action {
	case "run":
		if e.Test == "" || s.started[key] {
			return nil
		}
		s.started[key] = true
		return []Event{{Case: Case{File: e.Package, Name: e.Test, Status: StatusRunning}.normalize(), Started: true}}
	case "output", "build-output":
		b := s.output[key]
		if b == nil {
			b = &strings.Builder{}
			s.output[key] = b
		}
		if b.Len() < 4*MaxMessageRunes {
			b.WriteString(e.Output)
		}
		return nil
	case "pass", "fail", "skip":
		return s.finish(e, key)
	}
	return nil
}

// finish records the end of a test or a package.
func (s *GoStream) finish(e goEvent, key string) []Event {
	out := ""
	if b := s.output[key]; b != nil {
		out = b.String()
		delete(s.output, key)
	}
	status := map[string]Status{"pass": StatusPassed, "fail": StatusFailed, "skip": StatusSkipped}[e.Action]
	if e.Test == "" {
		// A package ended. It is a case of its own only when it failed
		// without a failed test (build error, panic in TestMain, init),
		// so the failure is not lost.
		if status != StatusFailed || s.failed[e.Package] {
			return nil
		}
		c := Case{File: e.Package, Name: "(package)", Status: StatusFailed, Duration: seconds(e.Elapsed), Message: out}
		return s.record(key, c)
	}
	if status == StatusFailed {
		s.failed[e.Package] = true
	}
	c := Case{File: e.Package, Name: e.Test, Status: status, Duration: seconds(e.Elapsed)}
	if status == StatusFailed {
		c.Message = goFailureText(out)
		if m := goFileLine.FindStringSubmatch(c.Message); m != nil {
			c.Location = m[1] + ":" + m[2]
		}
	}
	return s.record(key, c)
}

func (s *GoStream) record(key string, c Case) []Event {
	c = c.normalize()
	if _, seen := s.final[key]; !seen {
		s.order = append(s.order, key)
	}
	s.final[key] = c
	return []Event{{Case: c}}
}

// goFailureText drops the "=== RUN" / "--- FAIL" framing lines the live
// view shows anyway and keeps what the test printed.
func goFailureText(out string) string {
	lines := strings.Split(out, "\n")
	kept := lines[:0]
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "=== ") || strings.HasPrefix(t, "--- FAIL") || strings.HasPrefix(t, "--- PASS") {
			continue
		}
		kept = append(kept, l)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// Cases returns the finished cases in the order they finished, plus the
// tests that started but never finished (the run was killed or timed out)
// as failed.
func (s *GoStream) Cases() []Case {
	cases := make([]Case, 0, len(s.order))
	for _, k := range s.order {
		cases = append(cases, s.final[k])
	}
	var open []string
	for k := range s.started {
		if _, done := s.final[k]; !done {
			open = append(open, k)
		}
	}
	slices.Sort(open)
	for _, k := range open {
		pkg, test, _ := strings.Cut(k, "\x00")
		msg := "test did not finish"
		if b := s.output[k]; b != nil {
			msg = goFailureText(b.String()) + "\n" + msg
		}
		cases = append(cases, Case{File: pkg, Name: test, Status: StatusFailed, Message: msg}.normalize())
	}
	return cases
}

// parseGoAll reads a complete `go test -json` output.
func parseGoAll(r io.Reader) ([]Case, error) {
	s := NewGoStream()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		s.Line(sc.Bytes())
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return s.Cases(), nil
}
