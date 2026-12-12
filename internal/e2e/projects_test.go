// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/guard"
	"colonyhall/internal/server"
)

func focusEnv(t *testing.T) *env {
	return newEnvWith(t, func(o *server.Options) { o.FeatureFocus = true })
}

// The Focus plan, part 1 (docs/27 6, 16.1): an admin creates a project and
// its rules; an agent reads only the section it needs through MCP; saving
// makes a new version and the old one stays readable.
func TestProjectRulesReachTheAgent(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	var p apispec.Project
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app", "description": "Quiz platform",
		"types": []string{"web", "api"}, "commands": map[string]string{"ci": "make ci", "ci_quick": "make ci-quick"},
		"test_commands": []map[string]any{{"level": "unit", "command": "go test -json ./...", "format": "go-json"}},
		"repos":         []map[string]any{{"url": "https://git.example.com/acme/quiz-app", "provider": "gitea"}}}, &p); st != http.StatusCreated {
		t.Fatalf("create: %d", st)
	}
	if p.Name != "quiz-app" || len(p.Repos) != 1 || *p.Repos[0].DefaultBranch != "main" || p.Commands["ci"] != "make ci" {
		t.Fatalf("created: %+v", p)
	}
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app"}, nil); st != http.StatusConflict {
		t.Fatalf("the same name twice: %d, want 409", st)
	}
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "Quiz App"}, nil); st != http.StatusBadRequest {
		t.Fatalf("an invalid name: %d, want 400", st)
	}
	base := "/api/v1/projects/" + p.Id.String()
	if st := e.do("GET", base+"/rules", owner, nil, nil); st != http.StatusNotFound {
		t.Fatalf("rules before the first save: %d, want 404", st)
	}

	v1 := map[string]any{"base_version": 0, "note": "first draft", "sections": []map[string]any{
		{"key": "migrations", "title": "Database migrations", "body": "goose, numbered SQL. Never edit a migration that ran."},
		{"key": "testing", "title": "Writing tests", "body": "Every fix comes with a test that failed before it."},
		{"key": "definition_of_done", "title": "Definition of done", "body": "make ci-quick is green."},
	}}
	var saved apispec.ProjectRulesVersion
	if st := e.do("POST", base+"/rules", owner, v1, &saved); st != http.StatusCreated || saved.Version != 1 {
		t.Fatalf("save v1: %d %+v", st, saved)
	}
	// An editor that started from nothing cannot overwrite version 1.
	if st := e.do("POST", base+"/rules", owner, v1, nil); st != http.StatusConflict {
		t.Fatalf("a stale save: %d, want 409", st)
	}
	v2 := map[string]any{"base_version": 1, "sections": []map[string]any{
		{"key": "migrations", "title": "Database migrations", "body": "goose, numbered SQL, expand then contract."},
		{"key": "testing", "title": "Writing tests", "body": "Every fix comes with a test that failed before it."},
	}}
	if st := e.do("POST", base+"/rules", owner, v2, &saved); st != http.StatusCreated || saved.Version != 2 {
		t.Fatalf("save v2: %d %+v", st, saved)
	}

	// The agent finds the project and reads the migration section only.
	list, isErr := e.mcpCall(server.DevAgentToken, "project_list", nil)
	if isErr || !strings.Contains(list, "quiz-app — Quiz platform") || !strings.Contains(list, "ci: make ci") ||
		!strings.Contains(list, "test unit: go test -json ./... (go-json)") {
		t.Fatalf("project_list: %v %s", isErr, list)
	}
	text, isErr := e.mcpCall(server.DevAgentToken, "project_rules", map[string]any{"project": "quiz-app", "sections": []string{"migrations"}})
	if isErr || !strings.Contains(text, "version 2") || !strings.Contains(text, "expand then contract") || strings.Contains(text, "Writing tests") {
		t.Fatalf("project_rules latest, migrations only: %v %s", isErr, text)
	}
	// A task pinned to version 1 still reads version 1.
	text, isErr = e.mcpCall(server.DevAgentToken, "project_rules", map[string]any{"project": p.Id.String(), "version": 1,
		"sections": []string{"Definition of done"}})
	if isErr || !strings.Contains(text, "version 1") || !strings.Contains(text, "make ci-quick is green.") {
		t.Fatalf("project_rules version 1 by title: %v %s", isErr, text)
	}
	if text, isErr = e.mcpCall(server.DevAgentToken, "project_rules", map[string]any{"project": "nope"}); !isErr {
		t.Fatalf("an unknown project: %s", text)
	}

	var versions apispec.ProjectRulesVersionList
	if st := e.do("GET", base+"/rules/versions", owner, nil, &versions); st != http.StatusOK || len(versions.Versions) != 2 ||
		versions.Versions[0].Version != 2 || versions.Versions[1].Note != "first draft" || len(versions.Versions[1].Sections) != 3 {
		t.Fatalf("versions: %d %+v", st, versions)
	}
	var one apispec.ProjectRulesVersion
	if st := e.do("GET", base+"/rules?version=1&sections=testing,definition_of_done", owner, nil, &one); st != http.StatusOK ||
		one.Version != 1 || len(one.Sections) != 2 {
		t.Fatalf("version 1, two sections: %d %+v", st, one)
	}

	// Agents read, but only an admin changes projects and rules.
	if st := e.do("POST", base+"/rules", server.DevAgentToken, v2, nil); st != http.StatusForbidden {
		t.Fatalf("an agent saving rules: %d, want 403", st)
	}
	_, memberTok := e.createUser("anna", "Anna")
	if st := e.do("PATCH", base, memberTok, map[string]any{"description": "x"}, nil); st != http.StatusForbidden {
		t.Fatalf("a member editing a project: %d, want 403", st)
	}
	if st := e.do("GET", base, memberTok, nil, nil); st != http.StatusOK {
		t.Fatalf("a member reading a project: %d", st)
	}
}

// Editing a project: the channel can be set and removed (null), the
// repositories are replaced, and an archived project is read-only.
func TestProjectEditAndArchive(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	var ch struct {
		ID string `json:"id"`
	}
	if st := e.do("POST", "/api/v1/channels", owner, map[string]any{"name": "quiz"}, &ch); st != http.StatusCreated {
		t.Fatalf("channel: %d", st)
	}
	var p apispec.Project
	e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app", "channel_id": ch.ID}, &p)
	if p.MergeStyle != "merge" {
		t.Fatalf("merge commits by default: %q", p.MergeStyle)
	}
	if p.ChannelId == nil || p.ChannelId.String() != ch.ID {
		t.Fatalf("channel set: %+v", p)
	}
	base := "/api/v1/projects/" + p.Id.String()
	if st := e.do("PATCH", base, owner, map[string]any{"repos": []map[string]any{
		{"url": "https://github.com/acme/quiz-web", "provider": "github"},
		{"url": "https://github.com/acme/quiz-api", "provider": "github", "default_branch": "develop"},
	}}, &p); st != http.StatusOK || len(p.Repos) != 2 || p.ChannelId == nil {
		t.Fatalf("repos replaced, channel kept: %d %+v", st, p)
	}
	var cleared apispec.Project // a fresh value: a missing channel_id would keep the old one
	if st := e.do("PATCH", base, owner, map[string]any{"channel_id": nil}, &cleared); st != http.StatusOK || cleared.ChannelId != nil || len(cleared.Repos) != 2 {
		t.Fatalf("channel removed: %d %+v", st, cleared)
	}
	if st := e.do("PATCH", base, owner, map[string]any{"types": []string{"spaceship"}}, nil); st != http.StatusBadRequest {
		t.Fatalf("an unknown type: %d, want 400", st)
	}
	if st := e.do("PATCH", base, owner, map[string]any{"channel_id": "00000000-0000-0000-0000-00000000ffff"}, nil); st != http.StatusBadRequest {
		t.Fatalf("a channel that does not exist: %d, want 400", st)
	}

	// The merge style (13.10): merge by default, squash on request, nothing else.
	var styled apispec.Project
	if st := e.do("PATCH", base, owner, map[string]any{"merge_style": "squash"}, &styled); st != http.StatusOK || styled.MergeStyle != "squash" {
		t.Fatalf("squash: %d %+v", st, styled.MergeStyle)
	}
	if st := e.do("PATCH", base, owner, map[string]any{"merge_style": "rebase"}, nil); st != http.StatusBadRequest {
		t.Fatalf("an unknown merge style: %d, want 400", st)
	}
	var env apispec.ProjectEnvironment
	if st := e.do("POST", base+"/environments", owner, map[string]any{"name": "prod", "kind": "script", "production": true,
		"approval": "none", "secret_names": []string{"DEPLOY_KEY"}}, &env); st != http.StatusCreated || env.Approval != "human_only" {
		t.Fatalf("a production environment is approved by a person: %d %+v", st, env)
	}
	if st := e.do("POST", base+"/environments", owner, map[string]any{"name": "staging", "kind": "script"}, &env); st != http.StatusCreated ||
		env.Approval != "first" {
		t.Fatalf("an environment is approved the first time per plan by default (17/10): %d %+v", st, env)
	}
	if st := e.do("POST", base+"/environments", owner, map[string]any{"name": "staging-2", "kind": "script",
		"secret_names": []string{"lowercase"}}, nil); st != http.StatusBadRequest {
		t.Fatalf("a secret name that is not an env var name: %d, want 400", st)
	}
	var suite apispec.ProjectTestSuite
	if st := e.do("POST", base+"/test-suites", owner, map[string]any{"kind": "api", "path": "bruno/"}, &suite); st != http.StatusCreated {
		t.Fatalf("test suite: %d", st)
	}

	if st := e.do("POST", base+"/archive", owner, nil, &p); st != http.StatusOK || p.ArchivedAt == nil {
		t.Fatalf("archive: %d %+v", st, p)
	}
	var list apispec.ProjectList
	if e.do("GET", "/api/v1/projects", owner, nil, &list); len(list.Projects) != 0 {
		t.Fatalf("archived projects are hidden: %+v", list)
	}
	if e.do("GET", "/api/v1/projects?archived=true", owner, nil, &list); len(list.Projects) != 1 {
		t.Fatalf("archived=true: %+v", list)
	}
	if st := e.do("PATCH", base, owner, map[string]any{"description": "x"}, nil); st != http.StatusConflict {
		t.Fatalf("editing an archived project: %d, want 409", st)
	}
	if st := e.do("DELETE", base+"/test-suites/"+suite.Id.String(), owner, nil, nil); st != http.StatusConflict {
		t.Fatalf("removing a suite of an archived project: %d, want 409", st)
	}
}

// docs/27 16.1: with COLONY_FEATURE_FOCUS off (the default) there is no
// project route and no project tool.
func TestProjectsNeedTheFocusSwitch(t *testing.T) {
	e := newEnv(t)
	if st, _ := e.raw("GET", "/api/v1/projects", server.DevAdminToken, nil); st != http.StatusNotFound {
		t.Fatalf("GET /projects with the switch off: %d, want 404", st)
	}
	sess, err := fakeagent.Connect(context.Background(), e.srv.URL+"/mcp", server.DevAgentToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if strings.HasPrefix(tool.Name, "project_") {
			t.Fatalf("%s is offered with the switch off", tool.Name)
		}
	}
}

// Focus part 1c: the guard asks for the projects to look for (host token)
// and reports where their checkouts are; the next report replaces the
// machine's list, unknown projects are skipped, and nothing of it exists
// while the switch is off.
func TestGuardReportsProjectLocations(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	var quiz, shop apispec.Project
	e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app",
		"repos": []map[string]any{{"url": "https://git.example.com/acme/quiz-app.git", "provider": "gitea"}}}, &quiz)
	e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "shop"}, &shop)
	hostID, hostToken := e.enroll("box")

	var list apispec.HostProjectList
	if st := e.do("GET", "/api/v1/host/projects", hostToken, nil, &list); st != http.StatusOK || len(list.Projects) != 2 {
		t.Fatalf("host projects: %d %+v", st, list)
	}
	if list.Projects[0].Name != "quiz-app" || len(list.Projects[0].Repos) != 1 || list.Projects[0].Repos[0] != "https://git.example.com/acme/quiz-app.git" {
		t.Fatalf("host projects: %+v", list.Projects)
	}
	if st := e.do("GET", "/api/v1/host/projects", owner, nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("host projects with a person's token: %d, want 401", st)
	}

	report := func(locs ...map[string]any) int {
		return e.do("PUT", "/api/v1/host/project-locations", hostToken, map[string]any{"locations": locs}, nil)
	}
	locations := func(p apispec.Project) []apispec.ProjectLocation {
		var out apispec.ProjectLocationList
		if st := e.do("GET", "/api/v1/projects/"+p.Id.String()+"/locations", owner, nil, &out); st != http.StatusOK {
			t.Fatalf("locations: %d", st)
		}
		return out.Locations
	}
	unknown := "0190a000-0000-7000-8000-000000000001"
	if st := report(map[string]any{"project_id": quiz.Id, "path": "/srv/quiz-app"}, map[string]any{"project_id": quiz.Id, "path": "/home/dev/quiz-app"},
		map[string]any{"project_id": shop.Id, "path": "/srv/shop"}, map[string]any{"project_id": unknown, "path": "/srv/gone"}); st != http.StatusNoContent {
		t.Fatalf("report: %d", st)
	}
	if l := locations(quiz); len(l) != 2 || l[0].HostId.String() != hostID || l[0].Path != "/home/dev/quiz-app" || l[1].Path != "/srv/quiz-app" {
		t.Fatalf("quiz locations: %+v", l)
	}
	if l := locations(shop); len(l) != 1 {
		t.Fatalf("shop locations: %+v", l)
	}
	// The next report is the machine's whole list.
	if st := report(map[string]any{"project_id": quiz.Id, "path": "/srv/quiz-app"}); st != http.StatusNoContent {
		t.Fatalf("second report: %d", st)
	}
	if l := locations(quiz); len(l) != 1 || l[0].Path != "/srv/quiz-app" {
		t.Fatalf("quiz locations after the second report: %+v", l)
	}
	if l := locations(shop); len(l) != 0 {
		t.Fatalf("shop locations after the second report: %+v", l)
	}
	if st := report(map[string]any{"project_id": quiz.Id, "path": "relative/quiz"}); st != http.StatusBadRequest {
		t.Fatalf("a relative path: %d, want 400", st)
	}
	if l := locations(quiz); len(l) != 1 {
		t.Fatalf("a refused report changed the list: %+v", l)
	}

	// The guard's client: the same routes, an empty report clears the list.
	gc := &guard.Client{BaseURL: e.srv.URL, Token: hostToken}
	ctx := context.Background()
	if ps, err := gc.HostProjects(ctx); err != nil || len(ps) != 2 || ps[0].ID != quiz.Id.String() {
		t.Fatalf("guard HostProjects: %v %+v", err, ps)
	}
	if err := gc.ReportProjectLocations(ctx, []guard.ProjectLocation{{ProjectID: shop.Id.String(), Path: "/srv/shop"}}); err != nil {
		t.Fatal(err)
	}
	if l := locations(shop); len(l) != 1 || l[0].Path != "/srv/shop" {
		t.Fatalf("shop locations from the guard client: %+v", l)
	}
	if err := gc.ReportProjectLocations(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if l := locations(quiz); len(l) != 0 {
		t.Fatalf("quiz locations after an empty report: %+v", l)
	}

	off := newEnv(t)
	_, offToken := off.enroll("box")
	if _, err := (&guard.Client{BaseURL: off.srv.URL, Token: offToken}).HostProjects(ctx); !isStatus(err, http.StatusNotFound) {
		t.Fatalf("guard HostProjects with the switch off: %v, want 404", err)
	}
	if st, _ := off.raw("GET", "/api/v1/host/projects", offToken, nil); st != http.StatusNotFound {
		t.Fatalf("host projects with the switch off: %d, want 404", st)
	}
	if st, _ := off.raw("PUT", "/api/v1/host/project-locations", offToken, map[string]any{"locations": []any{}}); st != http.StatusNotFound && st != http.StatusMethodNotAllowed {
		t.Fatalf("report with the switch off: %d, want 404", st)
	}
}

func isStatus(err error, status int) bool {
	var ae *guard.APIError
	return errors.As(err, &ae) && ae.Status == status
}

// A project's test commands use the levels and output formats that the test
// runs of part 10 store and parse (docs/27 10.5, internal/testreport); a
// value the guard could not parse is rejected when the project is saved.
func TestProjectTestCommandsMatchTestRuns(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	cmds := []map[string]any{}
	for i, f := range []string{"go-json", "junit", "jest-json", "playwright-json", "bruno-json", "raw"} {
		level := []string{"unit", "integration", "e2e"}[i%3]
		cmds = append(cmds, map[string]any{"level": level, "command": "run " + f, "format": f})
	}
	var p apispec.Project
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "runs-app", "test_commands": cmds}, &p); st != http.StatusCreated || len(p.TestCommands) != len(cmds) {
		t.Fatalf("every part-10 level and format: %d %+v", st, p.TestCommands)
	}
	for _, bad := range []map[string]any{
		{"level": "api", "command": "bru run", "format": "bruno-json"},
		{"level": "unit", "command": "go test ./...", "format": "text"},
		{"level": "unit", "command": "npx vitest", "format": "vitest-json"},
	} {
		if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "bad-app", "test_commands": []map[string]any{bad}}, nil); st != http.StatusBadRequest {
			t.Fatalf("%v: %d, want 400", bad, st)
		}
	}
}
