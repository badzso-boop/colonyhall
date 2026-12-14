// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/server"
)

// The Focus plan, part 15 (docs/27 6.2): the rules steward imports and
// edits the rules only as proposals, one section each; nothing changes
// until an admin accepts one (a new version, merged with what changed
// meanwhile in other sections), and a section changed since is refused.
func TestRulesStewardProposals(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	var p apispec.Project
	if st := e.do("POST", "/api/v1/projects", owner, map[string]any{"name": "quiz-app"}, &p); st != http.StatusCreated {
		t.Fatalf("create: %d", st)
	}
	base := "/api/v1/projects/" + p.Id.String()
	if st := e.do("POST", base+"/rules", owner, map[string]any{"base_version": 0, "sections": []map[string]any{
		{"key": "testing", "title": "Writing tests", "body": "Fixes come with a test."},
		{"key": "migrations", "title": "Database migrations", "body": "goose."},
		{"key": "git", "title": "Git", "body": "Branch per feature."},
	}}, nil); st != http.StatusCreated {
		t.Fatalf("save v1: %d", st)
	}

	hostID, _ := e.enroll("machine-1")
	host := map[string]any{"host_id": hostID, "client": "claude-code", "model": "haiku", "mode": "direct", "root_dir": "/app", "sandbox": false}
	_, steward := e.newAgent("steward", "Steward", host, map[string]any{"agent_role": "steward"})

	// The steward's tools: the proposal tools and the common ones, no work tools.
	sess, err := fakeagent.Connect(context.Background(), e.srv.URL+"/mcp", steward, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := sess.ListTools(context.Background(), nil)
	_ = sess.Close()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(tools.Tools))
	for i, tool := range tools.Tools {
		names[i] = tool.Name
	}
	for _, want := range []string{"project_rules", "project_rules_propose", "project_rules_proposals"} {
		if !slices.Contains(names, want) {
			t.Fatalf("the steward lacks %s: %v", want, names)
		}
	}
	if slices.Contains(names, "work_submit") {
		t.Fatalf("the steward has work_submit: %v", names)
	}

	propose := func(args map[string]any) (string, bool) {
		args["project"] = "quiz-app"
		return e.mcpCall(steward, "project_rules_propose", args)
	}
	// An import: one proposal per section, with the files it summarizes.
	if out, isErr := propose(map[string]any{"section": "migrations", "body": "goose, numbered SQL; never edit a migration that ran.",
		"summary": "from migrations/RULES.md", "sources": []string{"migrations/RULES.md"}, "import": true}); isErr ||
		!strings.Contains(out, "changes the section migrations") || !strings.Contains(out, "rules version 1") {
		t.Fatalf("propose migrations: %v %s", isErr, out)
	}
	if out, isErr := propose(map[string]any{"section": "architecture", "body": "Modules call each other only through api.go.",
		"sources": []string{"CLAUDE.md"}, "import": true}); isErr || !strings.Contains(out, "adds the section architecture") {
		t.Fatalf("propose architecture: %v %s", isErr, out)
	}
	// A later proposal of the same section replaces the open one.
	if _, isErr := propose(map[string]any{"section": "testing", "body": "Every fix has a test."}); isErr {
		t.Fatal("propose testing")
	}
	if _, isErr := propose(map[string]any{"section": "testing", "body": "Every fix has a test that failed before it.", "summary": "stricter"}); isErr {
		t.Fatal("propose testing again")
	}
	if _, isErr := propose(map[string]any{"section": "git", "remove": true, "summary": "covered by CONTRIBUTING.md"}); isErr {
		t.Fatal("propose removing git")
	}
	// Refused: no change, removing a missing section, a bad key.
	if out, isErr := propose(map[string]any{"section": "git", "title": "Git", "body": "Branch per feature."}); !isErr {
		t.Fatalf("a proposal that changes nothing: %s", out)
	}
	if out, isErr := propose(map[string]any{"section": "naming", "remove": true}); !isErr {
		t.Fatalf("removing a missing section: %s", out)
	}
	if out, isErr := propose(map[string]any{"section": "Bad Key", "body": "x"}); !isErr {
		t.Fatalf("a bad key: %s", out)
	}

	var list apispec.ProjectRulesProposalList
	if st := e.do("GET", base+"/rules/proposals?status=open", owner, nil, &list); st != http.StatusOK || len(list.Proposals) != 4 {
		t.Fatalf("open proposals: %d %+v", st, list)
	}
	byKey := map[string]apispec.ProjectRulesProposal{}
	for _, pr := range list.Proposals {
		byKey[pr.Key] = pr
	}
	// The admins see one "Needs your attention" card for the project (13.17).
	if cards := e.attentionItems(t, "rules_proposals"); len(cards) != 1 || cards[0].WaitingCount == nil || *cards[0].WaitingCount != 4 ||
		cards[0].PlanRef != "quiz-app" || cards[0].ProjectId == nil || cards[0].ProjectId.String() != p.Id.String() {
		t.Fatalf("the rules proposals card: %+v", cards)
	}
	var stewardAtt apispec.FocusAttentionList
	e.do("GET", "/api/v1/focus/attention", steward, nil, &stewardAtt)
	for _, it := range stewardAtt.Items {
		if it.Kind == apispec.RulesProposals {
			t.Fatalf("an agent sees the rules proposals card: %+v", it)
		}
	}
	if m := byKey["migrations"]; m.BaseBody != "goose." || m.Title != "Database migrations" || m.Kind != "import" ||
		len(m.Sources) != 1 || m.Sources[0] != "migrations/RULES.md" || m.BaseVersion != 1 {
		t.Fatalf("migrations proposal: %+v", m)
	}
	if a := byKey["architecture"]; a.BaseTitle != "" || a.Title != "Architecture and layers" {
		t.Fatalf("architecture proposal (a new recommended section gets its title): %+v", a)
	}
	if st := e.do("GET", base+"/rules/proposals?status=superseded", owner, nil, &list); st != http.StatusOK || len(list.Proposals) != 1 {
		t.Fatalf("superseded proposals: %d %+v", st, list)
	}
	if st := e.do("GET", base+"/rules/proposals?status=bogus", owner, nil, nil); st != http.StatusBadRequest {
		t.Fatalf("a bad status filter: %d, want 400", st)
	}

	// Nothing changed yet, and the steward cannot accept its own proposal.
	var rules apispec.ProjectRulesVersion
	if st := e.do("GET", base+"/rules", owner, nil, &rules); st != http.StatusOK || rules.Version != 1 {
		t.Fatalf("rules before any acceptance: %d %+v", st, rules)
	}
	accept := func(token, id string, body any) (int, apispec.AcceptProjectRulesProposalResult) {
		var out apispec.AcceptProjectRulesProposalResult
		st := e.do("POST", base+"/rules/proposals/"+id+"/accept", token, body, &out)
		return st, out
	}
	if st, _ := accept(steward, byKey["migrations"].Id.String(), nil); st != http.StatusForbidden {
		t.Fatalf("the steward accepting: %d, want 403", st)
	}

	// Someone edits the testing section by hand in between.
	if st := e.do("POST", base+"/rules", owner, map[string]any{"base_version": 1, "note": "by hand", "sections": []map[string]any{
		{"key": "testing", "title": "Writing tests", "body": "Fixes come with a regression test."},
		{"key": "migrations", "title": "Database migrations", "body": "goose."},
		{"key": "git", "title": "Git", "body": "Branch per feature."},
	}}, nil); st != http.StatusCreated {
		t.Fatalf("save v2: %d", st)
	}
	// The testing proposal was written against the old section: refused.
	if st, _ := accept(owner, byKey["testing"].Id.String(), nil); st != http.StatusConflict {
		t.Fatalf("accepting a stale section: %d, want 409", st)
	}
	// Migrations did not change: accepted on top of version 2.
	st, res := accept(owner, byKey["migrations"].Id.String(), nil)
	if st != http.StatusOK || res.Version.Version != 3 || res.Proposal.Status != "accepted" || res.Proposal.AcceptedVersion != 3 ||
		res.Version.Note != "Proposal: from migrations/RULES.md" {
		t.Fatalf("accept migrations: %d %+v", st, res)
	}
	if got := sectionsOf(res.Version); got["migrations"] != "goose, numbered SQL; never edit a migration that ran." ||
		got["testing"] != "Fixes come with a regression test." {
		t.Fatalf("version 3 merges the hand edit and the proposal: %+v", got)
	}
	if st, _ := accept(owner, byKey["migrations"].Id.String(), nil); st != http.StatusConflict {
		t.Fatalf("accepting twice: %d, want 409", st)
	}
	// A new recommended section goes in its recommended place (first).
	st, res = accept(owner, byKey["architecture"].Id.String(), map[string]any{"note": "imported architecture"})
	if st != http.StatusOK || res.Version.Version != 4 || res.Version.Sections[0].Key != "architecture" || res.Version.Note != "imported architecture" {
		t.Fatalf("accept architecture: %d %+v", st, res)
	}
	st, res = accept(owner, byKey["git"].Id.String(), nil)
	if _, has := sectionsOf(res.Version)["git"]; st != http.StatusOK || res.Version.Version != 5 || has {
		t.Fatalf("accept the removal: %d %+v", st, res)
	}

	// Rejecting tells the steward why.
	var rejected apispec.ProjectRulesProposal
	if st := e.do("POST", base+"/rules/proposals/"+byKey["testing"].Id.String()+"/reject", owner,
		map[string]any{"note": "the hand edit is enough"}, &rejected); st != http.StatusOK || rejected.Status != "rejected" {
		t.Fatalf("reject: %d %+v", st, rejected)
	}
	if st := e.do("POST", base+"/rules/proposals/"+byKey["testing"].Id.String()+"/reject", owner, nil, nil); st != http.StatusConflict {
		t.Fatalf("rejecting twice: %d, want 409", st)
	}
	// The steward learns of it in its DM with the human, woken (13.17).
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var in apispec.Inbox
	e.do("GET", "/api/v1/agent/inbox", steward, nil, &in)
	notified := 0
	for _, it := range in.Items {
		if it.Dm && strings.Contains(it.Body, `rejected your rules proposal for quiz-app, section "testing". Note: the hand edit is enough`) {
			notified++
		}
	}
	if notified != 1 {
		t.Fatalf("the steward's notice: %+v", in.Items)
	}
	if cards := e.attentionItems(t, "rules_proposals"); len(cards) != 0 {
		t.Fatalf("no open proposal, no card: %+v", cards)
	}
	out, isErr := e.mcpCall(steward, "project_rules_proposals", map[string]any{"project": "quiz-app", "status": "rejected"})
	if isErr || !strings.Contains(out, "section testing") || !strings.Contains(out, "note: the hand edit is enough") {
		t.Fatalf("project_rules_proposals: %v %s", isErr, out)
	}
	if st := e.do("GET", base+"/rules", owner, nil, &rules); st != http.StatusOK || rules.Version != 5 {
		t.Fatalf("rules after the decisions: %d %+v", st, rules)
	}
}

func sectionsOf(v apispec.ProjectRulesVersion) map[string]string {
	out := map[string]string{}
	for _, s := range v.Sections {
		out[s.Key] = s.Body
	}
	return out
}
