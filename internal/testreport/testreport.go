// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package testreport turns the machine-readable output of test tools into
// per-test results (Focus plan, docs/27 §10.5). The guard uses it to stream
// live results of `colony test` and of the runs it starts for agents; the
// server may use it for CI artefacts later.
//
// Supported formats: `go test -json` (streamed line by line), JUnit XML
// (pytest, PHPUnit, .NET, Vitest/Jest junit reporter, …), the Jest-compatible
// JSON report (Jest, Vitest `--reporter=json`), the Playwright JSON reporter
// and the Bruno CLI JSON reporter (`bru run --reporter-json`). A tool without
// machine output is FormatRaw: only its exit code is known.
//
// The package depends on the standard library and platform/textutil only,
// so both the guard and the server can use it.
package testreport

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/platform/textutil"
)

// Format names the machine output of a test command, as set in the
// project's test commands.
type Format string

// The formats the parsers understand.
const (
	FormatGoJSON     Format = "go-json"
	FormatJUnit      Format = "junit"
	FormatJestJSON   Format = "jest-json" // Jest and Vitest --reporter=json
	FormatPlaywright Format = "playwright-json"
	FormatBruno      Format = "bruno-json"
	FormatRaw        Format = "raw" // no machine output: exit code only
)

// Formats lists every known format, for validation and documentation.
var Formats = []Format{FormatGoJSON, FormatJUnit, FormatJestJSON, FormatPlaywright, FormatBruno, FormatRaw}

// Valid reports whether f is a known format.
func (f Format) Valid() bool { return slices.Contains(Formats, f) }

// Streamed reports whether the format arrives line by line on stdout while
// the tests run; the others are a report file read after the run.
func (f Format) Streamed() bool { return f == FormatGoJSON }

// Status is the outcome of one test case.
type Status string

// Test case outcomes.
const (
	StatusRunning Status = "running"
	StatusPassed  Status = "passed"
	StatusFailed  Status = "failed"
	StatusSkipped Status = "skipped"
)

// Limits that keep one report bounded no matter what a tool prints.
const (
	// MaxMessageRunes caps the failure message (with the relevant output)
	// kept for one case.
	MaxMessageRunes = 8000
	// MaxNameRunes caps a case's file and name.
	MaxNameRunes = 500
)

// Attachment is a file a tool produced for a case (a Playwright screenshot,
// video or trace). Path is as the tool wrote it, on the machine that ran
// the tests; the guard uploads it.
type Attachment struct {
	Name        string
	ContentType string
	Path        string
}

// Case is the result of one test case.
type Case struct {
	// File is the test file, or the package for Go.
	File string
	// Name is the test's full name within the file, suites joined by " › ".
	Name     string
	Status   Status
	Duration time.Duration
	// Message is the failure message and the relevant output; empty when
	// the case passed.
	Message string
	// Location is "file:line" of the failure (or the test), when known.
	Location string
	// Flaky is set when the tool itself retried the case and it passed
	// on a later attempt (Playwright "flaky").
	Flaky       bool
	Attachments []Attachment
}

// Key identifies a case within one run.
func (c Case) Key() string { return c.File + "\x00" + c.Name }

// normalize clips the free-text fields to the package limits.
func (c Case) normalize() Case {
	c.File = textutil.Clip(c.File, MaxNameRunes)
	c.Name = textutil.Clip(c.Name, MaxNameRunes)
	c.Message = textutil.Clip(strings.TrimRight(c.Message, "\n"), MaxMessageRunes)
	c.Location = textutil.Clip(c.Location, MaxNameRunes)
	return c
}

// Summary counts the cases of a run.
type Summary struct {
	Total, Passed, Failed, Skipped, Flaky int
	Duration                              time.Duration
}

// Summarize counts cases by status; running cases count toward Total only.
func Summarize(cases []Case) Summary {
	var s Summary
	for _, c := range cases {
		s.Total++
		s.Duration += c.Duration
		switch c.Status {
		case StatusPassed:
			s.Passed++
		case StatusFailed:
			s.Failed++
		case StatusSkipped:
			s.Skipped++
		case StatusRunning:
		}
		if c.Flaky {
			s.Flaky++
		}
	}
	return s
}

// Parse reads a complete report in format f. A streamed format (go-json)
// is fed through a Stream and its final results returned. FormatRaw has no
// cases.
func Parse(f Format, r io.Reader) ([]Case, error) {
	var (
		cases []Case
		err   error
	)
	switch f {
	case FormatGoJSON:
		cases, err = parseGoAll(r)
	case FormatJUnit:
		cases, err = ParseJUnit(r)
	case FormatJestJSON:
		cases, err = ParseJest(r)
	case FormatPlaywright:
		cases, err = ParsePlaywright(r)
	case FormatBruno:
		cases, err = ParseBruno(r)
	case FormatRaw:
		return nil, nil
	default:
		return nil, fmt.Errorf("testreport: unknown format %q", f)
	}
	if err != nil {
		return nil, err
	}
	for i := range cases {
		cases[i] = cases[i].normalize()
	}
	return cases, nil
}

// TrimRoot makes absolute file paths relative to root (the project folder
// on the machine), so results from different machines compare equal and
// no local path leaks into the report.
func TrimRoot(cases []Case, root string) {
	root = strings.TrimRight(root, "/")
	if root == "" {
		return
	}
	trim := func(p string) string {
		if rest, ok := strings.CutPrefix(p, root+"/"); ok {
			return rest
		}
		return p
	}
	for i := range cases {
		cases[i].File = trim(cases[i].File)
		cases[i].Location = trim(cases[i].Location)
	}
}

// joinName joins non-empty name parts with the separator the live view
// shows (docs/27 §10.5: "file › test").
func joinName(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " › ")
}

// location formats file:line, or just file when the line is unknown.
func location(file string, line int) string {
	if file == "" {
		return ""
	}
	if line <= 0 {
		return file
	}
	return fmt.Sprintf("%s:%d", file, line)
}

// seconds converts a float number of seconds to a duration.
func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// millis converts a float number of milliseconds to a duration.
func millis(ms float64) time.Duration { return time.Duration(ms * float64(time.Millisecond)) }
