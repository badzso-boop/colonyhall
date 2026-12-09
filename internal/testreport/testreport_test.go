// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testreport

import (
	"os"
	"strings"
	"testing"
	"time"
)

func parseFile(t *testing.T, f Format, name string) []Case {
	t.Helper()
	fh, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fh.Close() }()
	cases, err := Parse(f, fh)
	if err != nil {
		t.Fatalf("Parse(%s, %s): %v", f, name, err)
	}
	return cases
}

func byName(t *testing.T, cases []Case, name string) Case {
	t.Helper()
	for _, c := range cases {
		if c.Name == name {
			return c
		}
	}
	names := make([]string, 0, len(cases))
	for _, c := range cases {
		names = append(names, c.Name)
	}
	t.Fatalf("no case %q among %q", name, names)
	return Case{}
}

func wantSummary(t *testing.T, cases []Case, want Summary) {
	t.Helper()
	got := Summarize(cases)
	got.Duration = 0
	if got != want {
		t.Fatalf("summary = %+v, want %+v", got, want)
	}
}

func TestGoJSONReport(t *testing.T) {
	cases := parseFile(t, FormatGoJSON, "gotest.json")
	wantSummary(t, cases, Summary{Total: 6, Passed: 2, Failed: 3, Skipped: 1})
	fail := byName(t, cases, "TestFail")
	if fail.File != "example.com/demo" || fail.Status != StatusFailed {
		t.Fatalf("TestFail = %+v", fail)
	}
	if !strings.Contains(fail.Message, "expected 400, got 201") || strings.Contains(fail.Message, "=== RUN") {
		t.Fatalf("TestFail message = %q", fail.Message)
	}
	if fail.Location != "demo_test.go:8" {
		t.Fatalf("TestFail location = %q", fail.Location)
	}
	if c := byName(t, cases, "TestSub/bad"); c.Status != StatusFailed || !strings.Contains(c.Message, "boom") {
		t.Fatalf("TestSub/bad = %+v", c)
	}
	if c := byName(t, cases, "TestSkip"); c.Status != StatusSkipped {
		t.Fatalf("TestSkip = %+v", c)
	}
	for _, c := range cases {
		if c.Name == "(package)" {
			t.Fatalf("a package with failed tests must not add a package case: %+v", c)
		}
	}
}

func TestGoStreamEmitsStartAndFinish(t *testing.T) {
	s := NewGoStream()
	lines := []string{
		`not json: build noise`,
		`{"Action":"run","Package":"p","Test":"TestA"}`,
		`{"Action":"output","Package":"p","Test":"TestA","Output":"=== RUN   TestA\n"}`,
		`{"Action":"output","Package":"p","Test":"TestA","Output":"    a_test.go:5: bad\n"}`,
		`{"Action":"fail","Package":"p","Test":"TestA","Elapsed":0.25}`,
		`{"Action":"run","Package":"p","Test":"TestB"}`,
	}
	var events []Event
	for _, l := range lines {
		events = append(events, s.Line([]byte(l))...)
	}
	if len(events) != 3 {
		t.Fatalf("events = %+v", events)
	}
	if !events[0].Started || events[0].Case.Status != StatusRunning {
		t.Fatalf("first event = %+v", events[0])
	}
	if a := events[1].Case; events[1].Started || a.Status != StatusFailed || a.Duration != 250*time.Millisecond || a.Message != "a_test.go:5: bad" {
		t.Fatalf("finish event = %+v", events[1])
	}
	// TestB never finished (the run was killed): it counts as failed.
	cases := s.Cases()
	if len(cases) != 2 || cases[1].Name != "TestB" || cases[1].Status != StatusFailed {
		t.Fatalf("cases = %+v", cases)
	}
}

func TestGoPackageFailureWithoutTests(t *testing.T) {
	in := `{"Action":"start","Package":"p"}
{"Action":"output","Package":"p","Output":"panic: init failed\n"}
{"Action":"fail","Package":"p","Elapsed":0.1}
`
	cases, err := Parse(FormatGoJSON, strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Name != "(package)" || !strings.Contains(cases[0].Message, "init failed") {
		t.Fatalf("cases = %+v", cases)
	}
}

func TestJestJSONFromVitest(t *testing.T) {
	cases := parseFile(t, FormatJestJSON, "vitest.json")
	wantSummary(t, cases, Summary{Total: 3, Passed: 1, Failed: 1, Skipped: 1})
	TrimRoot(cases, "/work/quiz/")
	fail := byName(t, cases, "quiz result › rejects score above 100")
	if fail.File != "demo.test.ts" || !strings.Contains(fail.Message, "expected 201 to be 400") {
		t.Fatalf("failed case = %+v", fail)
	}
	if fail.Duration < 20*time.Millisecond {
		t.Fatalf("duration = %v", fail.Duration)
	}
}

func TestJestFileFailedBeforeTests(t *testing.T) {
	in := `{"testResults":[{"name":"/w/a.test.ts","status":"failed","message":"SyntaxError: x","assertionResults":[]}]}`
	cases, err := Parse(FormatJestJSON, strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Name != "(file)" || cases[0].Status != StatusFailed {
		t.Fatalf("cases = %+v", cases)
	}
}

func TestJUnitFromVitest(t *testing.T) {
	cases := parseFile(t, FormatJUnit, "vitest-junit.xml")
	wantSummary(t, cases, Summary{Total: 3, Passed: 1, Failed: 1, Skipped: 1})
	fail := byName(t, cases, "quiz result > rejects score above 100")
	if fail.File != "demo.test.ts" || !strings.Contains(fail.Message, "expected 201 to be 400") {
		t.Fatalf("failed case = %+v", fail)
	}
}

func TestJUnitFromPytest(t *testing.T) {
	cases := parseFile(t, FormatJUnit, "junit-pytest.xml")
	wantSummary(t, cases, Summary{Total: 4, Passed: 1, Failed: 2, Skipped: 1})
	f := byName(t, cases, "test_score_limit")
	if f.File != "tests/test_quiz.py" || f.Location != "tests/test_quiz.py:14" || !strings.Contains(f.Message, "assert 201 == 400") {
		t.Fatalf("failure = %+v", f)
	}
	if e := byName(t, cases, "test_connect"); e.Status != StatusFailed || e.File != "tests.test_db" {
		t.Fatalf("error case = %+v", e)
	}
	if s := byName(t, cases, "test_later"); s.Message != "not ready" {
		t.Fatalf("skipped = %+v", s)
	}
}

func TestJUnitRejectsOtherXML(t *testing.T) {
	if _, err := Parse(FormatJUnit, strings.NewReader(`<html></html>`)); err == nil {
		t.Fatal("want an error for a non-JUnit document")
	}
}

func TestPlaywrightReport(t *testing.T) {
	cases := parseFile(t, FormatPlaywright, "playwright.json")
	wantSummary(t, cases, Summary{Total: 4, Passed: 2, Failed: 1, Skipped: 1, Flaky: 1})
	fail := byName(t, cases, "[chromium] quiz result › rejects score above 100")
	if fail.File != "quiz.spec.ts" || fail.Location != "/work/quiz/e2e/quiz.spec.ts:12" || !strings.Contains(fail.Message, "Received: 201") {
		t.Fatalf("failed case = %+v", fail)
	}
	if len(fail.Attachments) != 3 || fail.Attachments[0].Name != "screenshot" || fail.Attachments[0].ContentType != "image/png" {
		t.Fatalf("attachments = %+v", fail.Attachments)
	}
	flaky := byName(t, cases, "[chromium] quiz result › loads on a slow network")
	if !flaky.Flaky || flaky.Status != StatusPassed || !strings.Contains(flaky.Message, "timeout") || flaky.Duration != 5900*time.Millisecond {
		t.Fatalf("flaky case = %+v", flaky)
	}
	if ok := byName(t, cases, "[chromium] quiz result › shows the score"); ok.Message != "" {
		t.Fatalf("passed case has a message: %+v", ok)
	}
}

func TestPlaywrightGlobalError(t *testing.T) {
	in := `{"suites":[],"errors":[{"message":"webServer exited early"}]}`
	cases, err := Parse(FormatPlaywright, strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Status != StatusFailed || cases[0].Name != "(run)" {
		t.Fatalf("cases = %+v", cases)
	}
}

func TestBrunoReport(t *testing.T) {
	cases := parseFile(t, FormatBruno, "bruno.json")
	wantSummary(t, cases, Summary{Total: 3, Passed: 1, Failed: 2})
	post := byName(t, cases, "POST Post result")
	if post.File != "quiz/Post result.bru" || post.Duration != 37*time.Millisecond {
		t.Fatalf("post = %+v", post)
	}
	if !strings.Contains(post.Message, "assert res.status eq 400") || !strings.Contains(post.Message, "score is rejected") {
		t.Fatalf("post message = %q", post.Message)
	}
	if h := byName(t, cases, "GET health"); !strings.Contains(h.Message, "ECONNREFUSED") {
		t.Fatalf("health = %+v", h)
	}
}

func TestBrunoSingleObjectAndIterations(t *testing.T) {
	one := `{"results":[{"test":{"filename":"a.bru"},"request":{"method":"GET"},"assertionResults":[],"testResults":[],"error":{}}]}`
	cases, err := Parse(FormatBruno, strings.NewReader(one))
	if err != nil || len(cases) != 1 || cases[0].Name != "GET a" || cases[0].Status != StatusPassed {
		t.Fatalf("single object: %+v, %v", cases, err)
	}
	two := `[{"results":[{"test":{"filename":"a.bru"}}]},{"results":[{"test":{"filename":"a.bru"}}]}]`
	cases, err = Parse(FormatBruno, strings.NewReader(two))
	if err != nil || len(cases) != 2 || cases[0].Key() == cases[1].Key() {
		t.Fatalf("iterations must stay distinct: %+v, %v", cases, err)
	}
}

func TestParseLimitsAndFormats(t *testing.T) {
	long := strings.Repeat("x", MaxMessageRunes+100)
	in := `{"testResults":[{"name":"f","assertionResults":[{"title":"t","status":"failed","failureMessages":["` + long + `"]}]}]}`
	cases, err := Parse(FormatJestJSON, strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(cases[0].Message)); n != MaxMessageRunes+1 { // + the ellipsis
		t.Fatalf("message runes = %d", n)
	}
	if cases, err := Parse(FormatRaw, strings.NewReader("anything")); err != nil || cases != nil {
		t.Fatalf("raw = %+v, %v", cases, err)
	}
	if _, err := Parse("tap", strings.NewReader("")); err == nil {
		t.Fatal("want an error for an unknown format")
	}
	if !FormatPlaywright.Valid() || Format("tap").Valid() || !FormatGoJSON.Streamed() || FormatJUnit.Streamed() {
		t.Fatal("Valid/Streamed")
	}
}

func FuzzParsersDoNotPanic(f *testing.F) {
	f.Add(`{"Action":"fail","Package":"p","Test":"T"}`)
	f.Add(`<testsuite><testcase name="a"><failure/></testcase></testsuite>`)
	f.Add(`{"testResults":[{"assertionResults":[{"status":"failed"}]}]}`)
	f.Add(`{"suites":[{"specs":[{"tests":[{"results":[{"status":"failed"}]}]}]}]}`)
	f.Add(`[{"results":[{"error":"x"}]}]`)
	f.Fuzz(func(t *testing.T, in string) {
		for _, format := range Formats {
			cases, _ := Parse(format, strings.NewReader(in))
			_ = Summarize(cases)
		}
	})
}
