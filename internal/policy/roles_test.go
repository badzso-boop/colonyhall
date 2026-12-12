// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package policy

import "testing"

func TestAgentRoles(t *testing.T) {
	if !ValidAgentRole("") || !ValidAgentRole("general") || !ValidAgentRole("architect") {
		t.Fatal("expected general and architect to be valid")
	}
	if ValidAgentRole("planner") || ValidAgentRole("unknown") {
		t.Fatal("expected planner and unknown to be invalid role ids")
	}
	if IsFocusRole("") || IsFocusRole("general") {
		t.Fatal("general is not a configurable Focus role")
	}
	if !IsFocusRole("architect") || !IsFocusRole("worker") {
		t.Fatal("architect and worker must be Focus roles")
	}
	if !AllowedMCPTool(AgentRoleGeneral, "approve") || !AllowedMCPTool(AgentRoleGeneral, "workshop_list") {
		t.Fatal("general role must remain unrestricted")
	}
	for _, allowed := range []string{"inbox", "send", "plan_list", "plan_read", "plan_create", "plan_submit", "plan_request_delete", "plan_propose_ready", "project_list", "project_rules"} {
		if !AllowedMCPTool(AgentRoleArchitect, allowed) {
			t.Fatalf("architect must allow %s", allowed)
		}
	}
	for _, denied := range []string{"approve", "lease_acquire", "preview_start", "upload", "wiki_create", "work_submit", "review_pass", "workshop_list"} {
		if AllowedMCPTool(AgentRoleArchitect, denied) {
			t.Fatalf("architect must not allow %s", denied)
		}
	}
	if w := RoleAssignmentWarnings(AgentRoleArchitect, AssignmentInput{Mode: "compact", Sandbox: true, WriteScope: "all"}); len(w) == 0 {
		t.Fatal("expected warning for sandboxed architect")
	}
	if w := RoleAssignmentWarnings(AgentRoleArchitect, AssignmentInput{Mode: "direct", Sandbox: false, WriteScope: "all"}); len(w) != 0 {
		t.Fatalf("unexpected warnings for full-access architect: %v", w)
	}
}
