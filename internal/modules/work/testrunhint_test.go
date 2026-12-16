// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"strings"
	"testing"

	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/ids"
)

// TestTestRunHint: the brief only said "`colony test` with the project's
// ci_quick", and a worker could not tell the command, the project or what
// to pass as test_run (live, P-2/1, 2026-12-16).
func TestTestRunHint(t *testing.T) {
	id, _ := ids.Parse("01a27db4-9f7a-7749-8942-98cd27e6e776")
	cases := []struct {
		name string
		pr   *projects.Project
		want string
	}{
		{"no project", nil, "`colony test -level unit -- <the project's ci_quick>`"},
		{"ci_quick", &projects.Project{ID: id, Commands: map[string]string{"ci_quick": "make test"}},
			"`colony test -level unit -project " + id.String() + " -- make test`"},
		{"unit test command wins", &projects.Project{ID: id, Commands: map[string]string{"ci_quick": "make test"},
			TestCommands: []projects.TestCommand{{Level: "e2e", Command: "make e2e", Format: "playwright-json"},
				{Level: "unit", Command: "go test -json ./...", Format: "go-json"}}},
			"`colony test -level unit -project " + id.String() + " -format go-json -- go test -json ./...`"},
		{"raw format adds no flag", &projects.Project{ID: id, TestCommands: []projects.TestCommand{{Level: "unit", Command: "make test", Format: "raw"}}},
			"`colony test -level unit -project " + id.String() + " -- make test`"},
		{"no command", &projects.Project{ID: id},
			"`colony test -level unit -project " + id.String() + " -- <the project's ci_quick>`"},
	}
	for _, c := range cases {
		got := testRunHint(c.pr)
		if !strings.HasPrefix(got, c.want) || !strings.Contains(got, "pass that id as test_run") || !strings.Contains(got, "worktree") {
			t.Errorf("%s: %s", c.name, got)
		}
	}
}
