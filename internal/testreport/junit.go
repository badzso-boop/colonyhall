// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testreport

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
)

// junitSuite is a <testsuite>; suites may nest, and the root may be either
// <testsuites> or a single <testsuite>.
type junitSuite struct {
	XMLName xml.Name
	Name    string       `xml:"name,attr"`
	File    string       `xml:"file,attr"`
	Suites  []junitSuite `xml:"testsuite"`
	Cases   []junitCase  `xml:"testcase"`
}

type junitCase struct {
	Name      string        `xml:"name,attr"`
	Classname string        `xml:"classname,attr"`
	File      string        `xml:"file,attr"`
	Line      string        `xml:"line,attr"`
	Time      string        `xml:"time,attr"`
	Failures  []junitResult `xml:"failure"`
	Errors    []junitResult `xml:"error"`
	Skipped   *junitResult  `xml:"skipped"`
	SystemOut string        `xml:"system-out"`
	SystemErr string        `xml:"system-err"`
}

type junitResult struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr"`
	Text    string `xml:",chardata"`
}

// ParseJUnit reads a JUnit XML report (the de facto format; pytest,
// PHPUnit, .NET, Vitest/Jest junit reporters and most CI tools write it).
func ParseJUnit(r io.Reader) ([]Case, error) {
	var root junitSuite
	dec := xml.NewDecoder(r)
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	switch root.XMLName.Local {
	case "testsuites", "testsuite":
	default:
		return nil, errors.New("testreport: not a JUnit report: root element " + root.XMLName.Local)
	}
	var cases []Case
	var walk func(s junitSuite, file string)
	walk = func(s junitSuite, file string) {
		if s.File != "" {
			file = s.File
		}
		for _, c := range s.Cases {
			cases = append(cases, junitToCase(c, s.Name, file))
		}
		for _, child := range s.Suites {
			walk(child, file)
		}
	}
	walk(root, "")
	return cases, nil
}

func junitToCase(c junitCase, suite, suiteFile string) Case {
	file := c.File
	if file == "" {
		file = suiteFile
	}
	if file == "" {
		// No file anywhere: the classname (Java class, pytest module) or
		// the suite groups the cases instead.
		file = c.Classname
		if file == "" {
			file = suite
		}
	}
	out := Case{File: file, Name: c.Name, Status: StatusPassed}
	if t, err := strconv.ParseFloat(strings.TrimSpace(c.Time), 64); err == nil {
		out.Duration = seconds(t)
	}
	line, _ := strconv.Atoi(c.Line)
	problems := append(append([]junitResult(nil), c.Failures...), c.Errors...)
	switch {
	case len(problems) > 0:
		out.Status = StatusFailed
		var b strings.Builder
		for _, p := range problems {
			if p.Message != "" {
				b.WriteString(p.Message)
				b.WriteString("\n")
			}
			if t := strings.TrimSpace(p.Text); t != "" && t != p.Message {
				b.WriteString(t)
				b.WriteString("\n")
			}
		}
		if e := strings.TrimSpace(c.SystemErr); e != "" {
			b.WriteString(e)
		}
		out.Message = b.String()
		out.Location = location(c.File, line)
	case c.Skipped != nil:
		out.Status = StatusSkipped
		out.Message = c.Skipped.Message
	}
	return out
}
