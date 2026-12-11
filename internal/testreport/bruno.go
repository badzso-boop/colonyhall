// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testreport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// brunoRun is one iteration of the Bruno CLI JSON report
// (`bru run --reporter-json out.json`). Newer CLIs write an array of
// iterations, older ones a single object.
type brunoRun struct {
	Results []brunoResult `json:"results"`
}

type brunoResult struct {
	Name string `json:"name"`
	Test struct {
		Filename string `json:"filename"`
	} `json:"test"`
	Request struct {
		Method string `json:"method"`
		URL    string `json:"url"`
	} `json:"request"`
	Response struct {
		Status       any      `json:"status"`
		ResponseTime *float64 `json:"responseTime"`
	} `json:"response"`
	Error            any           `json:"error"`
	Status           string        `json:"status"`
	AssertionResults []brunoAssert `json:"assertionResults"`
	TestResults      []brunoTest   `json:"testResults"`
	Runtime          *float64      `json:"runtime"`
}

type brunoAssert struct {
	LHSExpr string `json:"lhsExpr"`
	RHSExpr string `json:"rhsExpr"`
	Status  string `json:"status"`
	Error   string `json:"error"`
}

type brunoTest struct {
	Description string `json:"description"`
	Status      string `json:"status"`
	Error       string `json:"error"`
}

// ParseBruno reads a Bruno CLI JSON report: one case per request, failed
// when the request errored or any assertion or test script failed.
func ParseBruno(r io.Reader) ([]Case, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimSpace(data)
	var runs []brunoRun
	switch {
	case len(data) > 0 && data[0] == '[':
		err = json.Unmarshal(data, &runs)
	case len(data) > 0 && data[0] == '{':
		var one brunoRun
		err = json.Unmarshal(data, &one)
		runs = []brunoRun{one}
	default:
		err = errors.New("testreport: not a Bruno JSON report")
	}
	if err != nil {
		return nil, err
	}
	var cases []Case
	for i, run := range runs {
		for _, res := range run.Results {
			c := brunoToCase(res)
			if len(runs) > 1 {
				c.Name = fmt.Sprintf("%s (#%d)", c.Name, i+1)
			}
			cases = append(cases, c)
		}
	}
	return cases, nil
}

func brunoToCase(res brunoResult) Case {
	name := res.Name
	if name == "" {
		name = strings.TrimSuffix(res.Test.Filename, ".bru")
	}
	if res.Request.Method != "" {
		name = res.Request.Method + " " + name
	}
	c := Case{File: res.Test.Filename, Name: name, Status: StatusPassed}
	switch {
	case res.Response.ResponseTime != nil:
		c.Duration = millis(*res.Response.ResponseTime)
	case res.Runtime != nil:
		c.Duration = seconds(*res.Runtime)
	}
	var msg strings.Builder
	if e := brunoErrorText(res.Error); e != "" {
		msg.WriteString(e + "\n")
	}
	for _, a := range res.AssertionResults {
		if a.Status == "fail" {
			fmt.Fprintf(&msg, "assert %s %s: %s\n", a.LHSExpr, a.RHSExpr, a.Error)
		}
	}
	for _, t := range res.TestResults {
		if t.Status == "fail" {
			fmt.Fprintf(&msg, "%s: %s\n", t.Description, t.Error)
		}
	}
	switch {
	case msg.Len() > 0:
		c.Status = StatusFailed
		c.Message = msg.String()
	case res.Status == "skipped":
		c.Status = StatusSkipped
	}
	return c
}

// brunoErrorText renders the "error" field, which is a string, an object
// or null depending on the CLI version.
func brunoErrorText(v any) string {
	switch e := v.(type) {
	case nil:
		return ""
	case string:
		return e
	case map[string]any:
		if m, ok := e["message"].(string); ok {
			return m
		}
	}
	b, _ := json.Marshal(v)
	if string(b) == "null" || string(b) == "{}" || string(b) == "false" {
		return ""
	}
	return string(b)
}
