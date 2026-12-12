// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/db"
)

// testProjects covers the projects store (the Focus plan, part 1):
// unique names, the repositories replaced with the project, archiving,
// append-only rules versions, locations, environments and test suites,
// all scoped to the workspace.
func testProjects(t *testing.T, b Backend) {
	ctx := context.Background()
	f := setup(t, b)
	ctx = db.WithWorkspace(ctx, f.ws.ID)
	st := b.Projects

	p := projects.Project{ID: gen.New(), WorkspaceID: f.ws.ID, Name: "quiz-app", Description: "Quiz platform",
		Types: []string{"web", "api"}, Commands: map[string]string{"ci": "make ci"},
		TestCommands: []projects.TestCommand{{Level: "unit", Command: "go test -json ./...", Format: "go-json"}},
		ChannelID:    &f.channel.ID, CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0,
		Repos: []projects.Repo{{ID: gen.New(), URL: "https://git.example.com/acme/quiz-app", DefaultBranch: "main", Provider: "gitea"}}}
	must(t, st.Insert(ctx, p))
	dup := p
	dup.ID = gen.New()
	dup.Repos = nil
	if err := st.Insert(ctx, dup); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("a second project with the same name: %v, want ErrConflict", err)
	}

	got, err := st.Get(ctx, f.ws.ID, p.ID)
	must(t, err)
	if got.Name != "quiz-app" || len(got.Types) != 2 || got.Commands["ci"] != "make ci" || len(got.TestCommands) != 1 ||
		got.TestCommands[0].Format != "go-json" || got.ChannelID == nil || *got.ChannelID != f.channel.ID ||
		len(got.Repos) != 1 || got.Repos[0].Provider != "gitea" || got.ArchivedAt != nil || got.MergeStyle != "merge" {
		t.Fatalf("Get: %+v", got)
	}
	if byName, err := st.GetByName(ctx, f.ws.ID, "quiz-app"); err != nil || byName.ID != p.ID {
		t.Fatalf("GetByName: %+v %v", byName, err)
	}
	if _, err := st.GetByName(ctx, f.ws.ID, "nope"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("GetByName of a missing project: %v", err)
	}
	if _, err := st.Get(ctx, gen.New(), p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Get in another workspace: %v", err)
	}

	// Update replaces the repositories and clears the channel.
	got.Description, got.ChannelID, got.UpdatedAt, got.MergeStyle = "Quiz platform v2", nil, t0.Add(time.Hour), "squash"
	got.Repos = []projects.Repo{
		{ID: gen.New(), URL: "https://github.com/acme/quiz-web", DefaultBranch: "main", Provider: "github"},
		{ID: gen.New(), URL: "https://github.com/acme/quiz-api", DefaultBranch: "develop", Provider: "github"},
	}
	must(t, st.Update(ctx, got))
	got, err = st.Get(ctx, f.ws.ID, p.ID)
	must(t, err)
	if got.Description != "Quiz platform v2" || got.MergeStyle != "squash" || got.ChannelID != nil || len(got.Repos) != 2 ||
		got.Repos[0].URL != "https://github.com/acme/quiz-web" || got.Repos[1].DefaultBranch != "develop" {
		t.Fatalf("after Update: %+v", got)
	}
	missing := got
	missing.ID = gen.New()
	if err := st.Update(ctx, missing); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Update of a missing project: %v", err)
	}

	other := projects.Project{ID: gen.New(), WorkspaceID: f.ws.ID, Name: "admin-tool", CreatedBy: f.human.ID, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.Insert(ctx, other))
	list, err := st.List(ctx, f.ws.ID, false)
	must(t, err)
	if len(list) != 2 || list[0].Name != "admin-tool" || list[1].Name != "quiz-app" || len(list[1].Repos) != 2 {
		t.Fatalf("List by name: %+v", list)
	}
	must(t, st.Archive(ctx, f.ws.ID, other.ID, t0.Add(2*time.Hour)))
	if list, _ = st.List(ctx, f.ws.ID, false); len(list) != 1 {
		t.Fatalf("archived projects are left out: %+v", list)
	}
	if list, _ = st.List(ctx, f.ws.ID, true); len(list) != 2 || list[0].ArchivedAt == nil {
		t.Fatalf("withArchived: %+v", list)
	}
	if err := st.Archive(ctx, f.ws.ID, gen.New(), t0); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Archive of a missing project: %v", err)
	}

	// Rules versions: append-only, numbered per project.
	if _, err := st.LatestRulesVersion(ctx, f.ws.ID, p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("no rules yet: %v", err)
	}
	v1 := projects.RulesVersion{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, Version: 1, AuthorID: f.human.ID, CreatedAt: t0,
		Sections: []projects.Section{{Key: "migrations", Title: "Database migrations", Body: "goose, numbered SQL"}}, Note: "first"}
	must(t, st.InsertRulesVersion(ctx, v1))
	again := v1
	again.ID = gen.New()
	if err := st.InsertRulesVersion(ctx, again); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("the same version twice: %v", err)
	}
	v2 := projects.RulesVersion{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, Version: 2, AuthorID: f.human.ID, CreatedAt: t0.Add(time.Minute),
		Sections: []projects.Section{{Key: "migrations", Title: "Database migrations", Body: "goose"}, {Key: "git", Title: "Git", Body: "English commits"}}}
	must(t, st.InsertRulesVersion(ctx, v2))
	latest, err := st.LatestRulesVersion(ctx, f.ws.ID, p.ID)
	must(t, err)
	if latest.Version != 2 || len(latest.Sections) != 2 || latest.Sections[1].Key != "git" {
		t.Fatalf("LatestRulesVersion: %+v", latest)
	}
	old, err := st.GetRulesVersion(ctx, f.ws.ID, p.ID, 1)
	must(t, err)
	if old.Note != "first" || old.Sections[0].Body != "goose, numbered SQL" {
		t.Fatalf("version 1 is kept as it was: %+v", old)
	}
	if _, err := st.GetRulesVersion(ctx, f.ws.ID, p.ID, 3); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("a missing version: %v", err)
	}
	versions, err := st.ListRulesVersions(ctx, f.ws.ID, p.ID, 10)
	must(t, err)
	if len(versions) != 2 || versions[0].Version != 2 || versions[1].Version != 1 {
		t.Fatalf("ListRulesVersions newest first: %+v", versions)
	}
	if versions, _ = st.ListRulesVersions(ctx, f.ws.ID, p.ID, 1); len(versions) != 1 {
		t.Fatalf("ListRulesVersions limit: %+v", versions)
	}

	// Rules proposals (part 15): newest first, a status filter, the open
	// ones of a section, and a decision only while open.
	pr1 := projects.Proposal{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, BaseVersion: 2, Key: "testing", Title: "Writing tests",
		Body: "Every fix has a test.", BaseTitle: "Writing tests", BaseBody: "Old.", Summary: "tighter", Sources: []string{"CLAUDE.md"},
		Kind: projects.ProposalImport, Status: projects.ProposalOpen, AuthorID: f.human.ID, CreatedAt: t0}
	must(t, st.InsertProposal(ctx, pr1))
	if err := st.InsertProposal(ctx, pr1); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("the same proposal twice: %v, want ErrConflict", err)
	}
	pr2 := projects.Proposal{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, BaseVersion: 2, Key: "git", Remove: true,
		BaseTitle: "Git", BaseBody: "x", Kind: projects.ProposalEdit, Status: projects.ProposalOpen, AuthorID: f.human.ID,
		CreatedAt: t0.Add(time.Minute)}
	must(t, st.InsertProposal(ctx, pr2))
	gotPr, err := st.GetProposal(ctx, f.ws.ID, p.ID, pr1.ID)
	must(t, err)
	if gotPr.Key != "testing" || gotPr.Body != pr1.Body || gotPr.BaseBody != "Old." || len(gotPr.Sources) != 1 || gotPr.Sources[0] != "CLAUDE.md" ||
		gotPr.Kind != projects.ProposalImport || gotPr.DecidedBy != nil || !gotPr.CreatedAt.Equal(t0) {
		t.Fatalf("GetProposal: %+v", gotPr)
	}
	if _, err := st.GetProposal(ctx, f.ws.ID, p.ID, gen.New()); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("GetProposal of a missing one: %v", err)
	}
	open, err := st.OpenProposalIDs(ctx, f.ws.ID, p.ID, "testing")
	must(t, err)
	if len(open) != 1 || open[0] != pr1.ID {
		t.Fatalf("OpenProposalIDs: %v", open)
	}
	must(t, st.DecideProposal(ctx, projects.ProposalDecision{WorkspaceID: f.ws.ID, ProjectID: p.ID, ID: pr1.ID,
		Status: projects.ProposalAccepted, DecidedBy: f.human.ID, DecidedAt: t0.Add(time.Hour), Note: "ok", AcceptedVersion: 3}))
	if err := st.DecideProposal(ctx, projects.ProposalDecision{WorkspaceID: f.ws.ID, ProjectID: p.ID, ID: pr1.ID,
		Status: projects.ProposalRejected, DecidedBy: f.human.ID, DecidedAt: t0}); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("deciding a closed proposal: %v, want ErrConflict", err)
	}
	gotPr, err = st.GetProposal(ctx, f.ws.ID, p.ID, pr1.ID)
	must(t, err)
	if gotPr.Status != projects.ProposalAccepted || gotPr.DecidedBy == nil || *gotPr.DecidedBy != f.human.ID || gotPr.DecidedAt == nil ||
		!gotPr.DecidedAt.Equal(t0.Add(time.Hour)) || gotPr.DecisionNote != "ok" || gotPr.AcceptedVersion != 3 {
		t.Fatalf("decided proposal: %+v", gotPr)
	}
	if open, _ = st.OpenProposalIDs(ctx, f.ws.ID, p.ID, "testing"); len(open) != 0 {
		t.Fatalf("OpenProposalIDs after the decision: %v", open)
	}
	all, err := st.ListProposals(ctx, f.ws.ID, p.ID, "", 10)
	must(t, err)
	if len(all) != 2 || all[0].ID != pr2.ID || all[1].ID != pr1.ID || !all[0].Remove {
		t.Fatalf("ListProposals newest first: %+v", all)
	}
	if only, _ := st.ListProposals(ctx, f.ws.ID, p.ID, projects.ProposalOpen, 10); len(only) != 1 || only[0].ID != pr2.ID {
		t.Fatalf("ListProposals open: %+v", only)
	}
	if only, _ := st.ListProposals(ctx, f.ws.ID, p.ID, "", 1); len(only) != 1 || only[0].ID != pr2.ID {
		t.Fatalf("ListProposals limit: %+v", only)
	}

	// Locations: one per machine and path, the report time refreshed.
	host := hosts.Host{ID: gen.New(), WorkspaceID: f.ws.ID, Name: "server", Color: "blue", TokenHash: hosts.Hash("colh_projects"),
		State: hosts.StateApproved, CreatedBy: f.human.ID, CreatedAt: t0}
	must(t, b.Hosts.CreateHost(ctx, host))
	must(t, st.UpsertLocation(ctx, projects.Location{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, HostID: host.ID, Path: "/srv/quiz-app", ReportedAt: t0}))
	must(t, st.UpsertLocation(ctx, projects.Location{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, HostID: host.ID, Path: "/srv/quiz-app", ReportedAt: t0.Add(time.Hour)}))
	locs, err := st.ListLocations(ctx, f.ws.ID, p.ID)
	must(t, err)
	if len(locs) != 1 || !locs[0].ReportedAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("ListLocations: %+v", locs)
	}
	second := projects.Location{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, HostID: host.ID, Path: "/srv/quiz-app-2", ReportedAt: t0}
	must(t, st.UpsertLocation(ctx, second))
	byHost, err := st.ListHostLocations(ctx, f.ws.ID, host.ID)
	must(t, err)
	if len(byHost) != 2 || byHost[0].Path != "/srv/quiz-app" || byHost[1].Path != "/srv/quiz-app-2" {
		t.Fatalf("ListHostLocations: %+v", byHost)
	}
	if none, _ := st.ListHostLocations(ctx, f.ws.ID, gen.New()); len(none) != 0 {
		t.Fatalf("ListHostLocations of another machine: %+v", none)
	}
	must(t, st.DeleteLocation(ctx, f.ws.ID, second.ID))
	if locs, _ = st.ListLocations(ctx, f.ws.ID, p.ID); len(locs) != 1 || locs[0].Path != "/srv/quiz-app" {
		t.Fatalf("after DeleteLocation: %+v", locs)
	}

	// Environments.
	env := projects.Environment{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, Name: "staging", Kind: "compose-remote", HostID: &host.ID,
		Ref: "deploy/compose.staging.yaml", URL: "http://192.0.2.10:9000", Approval: "first", Lease: "quiz-staging", TTLMinutes: 1440,
		SecretNames: []string{"STAGING_DB_URL"}, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.InsertEnvironment(ctx, env))
	dupEnv := env
	dupEnv.ID = gen.New()
	if err := st.InsertEnvironment(ctx, dupEnv); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("a second environment with the same name: %v", err)
	}
	prod := projects.Environment{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, Name: "prod", Kind: "script", Production: true,
		Approval: "human_only", SecretNames: []string{}, CreatedAt: t0, UpdatedAt: t0}
	must(t, st.InsertEnvironment(ctx, prod))
	env.URL, env.SecretNames, env.UpdatedAt = "http://192.0.2.10:9001", []string{"STAGING_DB_URL", "TEST_PASSWORD"}, t0.Add(time.Hour)
	must(t, st.UpdateEnvironment(ctx, env))
	gotEnv, err := st.GetEnvironment(ctx, f.ws.ID, p.ID, env.ID)
	must(t, err)
	if gotEnv.URL != "http://192.0.2.10:9001" || len(gotEnv.SecretNames) != 2 || gotEnv.HostID == nil || *gotEnv.HostID != host.ID ||
		gotEnv.TTLMinutes != 1440 || !gotEnv.CreatedAt.Equal(t0) {
		t.Fatalf("GetEnvironment after update: %+v", gotEnv)
	}
	clash := env
	clash.Name = "prod"
	if err := st.UpdateEnvironment(ctx, clash); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("renaming onto another environment: %v", err)
	}
	envs, err := st.ListEnvironments(ctx, f.ws.ID, p.ID)
	must(t, err)
	if len(envs) != 2 || envs[0].Name != "prod" || !envs[0].Production || envs[1].Name != "staging" {
		t.Fatalf("ListEnvironments: %+v", envs)
	}
	if _, err := st.GetEnvironment(ctx, f.ws.ID, other.ID, env.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("an environment through another project: %v", err)
	}
	must(t, st.DeleteEnvironment(ctx, f.ws.ID, p.ID, prod.ID))
	if err := st.DeleteEnvironment(ctx, f.ws.ID, p.ID, prod.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleting twice: %v", err)
	}

	// Test suites.
	suite := projects.TestSuite{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, Kind: "api", Path: "bruno/", Command: "bru run", CreatedAt: t0}
	must(t, st.InsertTestSuite(ctx, suite))
	dupSuite := suite
	dupSuite.ID = gen.New()
	if err := st.InsertTestSuite(ctx, dupSuite); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("the same suite twice: %v", err)
	}
	must(t, st.InsertTestSuite(ctx, projects.TestSuite{ID: gen.New(), WorkspaceID: f.ws.ID, ProjectID: p.ID, Kind: "cli", Path: "tests/cli/", CreatedAt: t0}))
	suites, err := st.ListTestSuites(ctx, f.ws.ID, p.ID)
	must(t, err)
	if len(suites) != 2 || suites[0].Kind != "api" || suites[0].Command != "bru run" {
		t.Fatalf("ListTestSuites: %+v", suites)
	}
	must(t, st.DeleteTestSuite(ctx, f.ws.ID, p.ID, suite.ID))
	if err := st.DeleteTestSuite(ctx, f.ws.ID, p.ID, suite.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleting a suite twice: %v", err)
	}

	// Another workspace sees nothing.
	ws2 := identity.Workspace{ID: gen.New(), Name: "other", Slug: "projects-other", CreatedAt: t0}
	ctx2 := db.WithWorkspace(context.Background(), ws2.ID)
	must(t, b.Identity.CreateWorkspace(ctx2, ws2))
	if list, err := st.List(ctx2, ws2.ID, true); err != nil || len(list) != 0 {
		t.Fatalf("another workspace's list: %+v %v", list, err)
	}
	if v, err := st.ListRulesVersions(ctx2, ws2.ID, p.ID, 10); err != nil || len(v) != 0 {
		t.Fatalf("another workspace's rules: %+v %v", v, err)
	}
	if l, err := st.ListProposals(ctx2, ws2.ID, p.ID, "", 10); err != nil || len(l) != 0 {
		t.Fatalf("another workspace's proposals: %+v %v", l, err)
	}
	if _, err := st.GetProposal(ctx2, ws2.ID, p.ID, pr2.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("another workspace's proposal: %v", err)
	}
}
