// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testreport

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// The Playwright JSON reporter (`--reporter=json`): nested suites with
// specs, each spec one test per project, each test one result per attempt.
type pwReport struct {
	Suites []pwSuite `json:"suites"`
	Errors []pwError `json:"errors"`
}

type pwSuite struct {
	Title  string    `json:"title"`
	File   string    `json:"file"`
	Specs  []pwSpec  `json:"specs"`
	Suites []pwSuite `json:"suites"`
}

type pwSpec struct {
	Title string   `json:"title"`
	File  string   `json:"file"`
	Line  int      `json:"line"`
	Tests []pwTest `json:"tests"`
}

type pwTest struct {
	ProjectName string     `json:"projectName"`
	Status      string     `json:"status"` // expected, unexpected, flaky, skipped
	Results     []pwResult `json:"results"`
}

type pwResult struct {
	Status      string    `json:"status"`
	Duration    float64   `json:"duration"`
	Error       *pwError  `json:"error"`
	Errors      []pwError `json:"errors"`
	Attachments []struct {
		Name        string `json:"name"`
		ContentType string `json:"contentType"`
		Path        string `json:"path"`
	} `json:"attachments"`
}

type pwError struct {
	Message  string `json:"message"`
	Location *struct {
		File string `json:"file"`
		Line int    `json:"line"`
	} `json:"location"`
}

// ParsePlaywright reads a Playwright JSON report. A test that only passed
// on a retry is passed and Flaky; failed attempts keep their attachments
// (screenshot, video, trace).
func ParsePlaywright(r io.Reader) ([]Case, error) {
	var rep pwReport
	if err := json.NewDecoder(r).Decode(&rep); err != nil {
		return nil, err
	}
	if rep.Suites == nil && rep.Errors == nil {
		return nil, errors.New("testreport: not a Playwright JSON report: no suites")
	}
	var cases []Case
	var walk func(s pwSuite, file string, titles []string)
	walk = func(s pwSuite, file string, titles []string) {
		if s.File != "" {
			file = s.File
		}
		// The top suite of a file is titled with the file name; it is not
		// part of the test's name.
		if s.Title != "" && s.Title != s.File {
			titles = append(titles, s.Title)
		}
		for _, sp := range s.Specs {
			for _, t := range sp.Tests {
				cases = append(cases, pwToCase(sp, t, file, titles))
			}
		}
		for _, child := range s.Suites {
			walk(child, file, append([]string(nil), titles...))
		}
	}
	for _, s := range rep.Suites {
		walk(s, "", nil)
	}
	for _, e := range rep.Errors {
		// Global errors (config, webServer failed to start) fail the run.
		c := Case{Name: "(run)", Status: StatusFailed, Message: e.Message}
		if e.Location != nil {
			c.File = e.Location.File
			c.Location = location(e.Location.File, e.Location.Line)
		}
		cases = append(cases, c)
	}
	return cases, nil
}

func pwToCase(sp pwSpec, t pwTest, file string, titles []string) Case {
	if sp.File != "" {
		file = sp.File
	}
	name := joinName(append(append([]string(nil), titles...), sp.Title)...)
	if t.ProjectName != "" {
		name = "[" + t.ProjectName + "] " + name
	}
	c := Case{File: file, Name: name, Location: location(file, sp.Line)}
	switch t.Status {
	case "expected":
		c.Status = StatusPassed
	case "flaky":
		c.Status, c.Flaky = StatusPassed, true
	case "skipped":
		c.Status = StatusSkipped
	default: // unexpected
		c.Status = StatusFailed
	}
	var msg strings.Builder
	for _, res := range t.Results {
		c.Duration += millis(res.Duration)
		if res.Status == "passed" || res.Status == "skipped" {
			continue
		}
		errs := res.Errors
		if len(errs) == 0 && res.Error != nil {
			errs = []pwError{*res.Error}
		}
		for _, e := range errs {
			msg.WriteString(e.Message)
			msg.WriteString("\n")
			if e.Location != nil && c.Status == StatusFailed {
				c.Location = location(e.Location.File, e.Location.Line)
			}
		}
		for _, a := range res.Attachments {
			if a.Path == "" {
				continue // inline body (stdout), not a file
			}
			c.Attachments = append(c.Attachments, Attachment{Name: a.Name, ContentType: a.ContentType, Path: a.Path})
		}
	}
	if c.Status != StatusPassed || c.Flaky {
		c.Message = msg.String()
	}
	return c
}
