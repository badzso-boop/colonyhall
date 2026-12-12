// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testreport

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// jestReport is the Jest JSON result (`jest --json`), which Vitest's
// `--reporter=json` also writes.
type jestReport struct {
	TestResults []struct {
		Name             string `json:"name"`
		Status           string `json:"status"`
		Message          string `json:"message"`
		AssertionResults []struct {
			AncestorTitles  []string `json:"ancestorTitles"`
			Title           string   `json:"title"`
			Status          string   `json:"status"`
			Duration        *float64 `json:"duration"`
			FailureMessages []string `json:"failureMessages"`
			Location        *struct {
				Line int `json:"line"`
			} `json:"location"`
		} `json:"assertionResults"`
	} `json:"testResults"`
}

// ParseJest reads a Jest-compatible JSON report.
func ParseJest(r io.Reader) ([]Case, error) {
	var rep jestReport
	if err := json.NewDecoder(r).Decode(&rep); err != nil {
		return nil, err
	}
	if rep.TestResults == nil {
		return nil, errors.New("testreport: not a Jest/Vitest JSON report: no testResults")
	}
	var cases []Case
	for _, f := range rep.TestResults {
		if len(f.AssertionResults) == 0 && f.Status == "failed" {
			// The file failed before any test ran (syntax or import error).
			cases = append(cases, Case{File: f.Name, Name: "(file)", Status: StatusFailed, Message: f.Message})
			continue
		}
		for _, a := range f.AssertionResults {
			c := Case{
				File:   f.Name,
				Name:   joinName(append(append([]string(nil), a.AncestorTitles...), a.Title)...),
				Status: jestStatus(a.Status),
			}
			if a.Duration != nil {
				c.Duration = millis(*a.Duration)
			}
			if c.Status == StatusFailed {
				c.Message = strings.Join(a.FailureMessages, "\n")
				if a.Location != nil {
					c.Location = location(f.Name, a.Location.Line)
				}
			}
			cases = append(cases, c)
		}
	}
	return cases, nil
}

func jestStatus(s string) Status {
	switch s {
	case "passed":
		return StatusPassed
	case "failed":
		return StatusFailed
	default: // pending, skipped, todo, disabled
		return StatusSkipped
	}
}
