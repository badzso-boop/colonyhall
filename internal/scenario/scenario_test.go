// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package scenario

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/testreport"
)

func TestParse(t *testing.T) {
	sc, err := Parse([]byte("name: quiz\nsteps:\n  - run: echo hello\n    expect: ^hel\n  - name: fails\n    run: exit 3\n    exit: 3\n"))
	if err != nil || sc.Name != "quiz" || len(sc.Steps) != 2 || sc.Steps[0].Name != "step 1" || sc.Steps[1].Exit != 3 {
		t.Fatalf("parse: %+v %v", sc, err)
	}
	for name, bad := range map[string]string{
		"no steps":        "name: x\n",
		"an unknown key":  "steps:\n  - run: x\n    shell: bash\n",
		"no command":      "steps:\n  - name: x\n",
		"a bad pattern":   "steps:\n  - run: x\n    expect: \"(\"\n",
		"a bad exit code": "steps:\n  - run: x\n    exit: 300\n",
	} {
		if _, err := Parse([]byte(bad)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// The steps run in order in the folder; a failure stops the scenario, and
// the JUnit report (read back with the test pipeline's own parser) has the
// failed step with its output and the later one skipped.
func TestRunAndJUnit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/data.txt", []byte("42\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sc, err := Parse([]byte(`steps:
  - name: reads the file
    run: cat data.txt
    expect: "^42"
  - name: wrong exit
    run: echo oops; exit 2
  - name: never runs
    run: echo later
`))
	if err != nil {
		t.Fatal(err)
	}
	res := Run(context.Background(), sc, dir, 10*time.Second)
	if len(res) != 2 || !res[0].Passed || res[1].Passed || res[1].ExitCode != 2 || !strings.Contains(res[1].Message, "exit code 2, expected 0") {
		t.Fatalf("results: %+v", res)
	}
	var buf bytes.Buffer
	if err := WriteJUnit(&buf, []FileResults{{Path: "tests/cli/quiz.yaml", Scenario: sc, Results: res}}); err != nil {
		t.Fatal(err)
	}
	cases, err := testreport.Parse(testreport.FormatJUnit, &buf)
	if err != nil || len(cases) != 3 {
		t.Fatalf("junit: %+v %v\n%s", cases, err, buf.String())
	}
	if cases[0].Status != testreport.StatusPassed || cases[1].Status != testreport.StatusFailed || cases[2].Status != testreport.StatusSkipped ||
		cases[1].File != "tests/cli/quiz.yaml" || cases[1].Name != "wrong exit" || !strings.Contains(cases[1].Message, "oops") {
		t.Fatalf("cases: %+v", cases)
	}
	// A step past its time limit fails.
	slow, _ := Parse([]byte("steps:\n  - run: sleep 5\n"))
	if r := Run(context.Background(), slow, dir, 100*time.Millisecond); len(r) != 1 || r[0].Passed || !strings.Contains(r[0].Message, "timed out") {
		t.Fatalf("timeout: %+v", r)
	}
}
