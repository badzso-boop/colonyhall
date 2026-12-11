// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/planfile"
	"colonyhall/internal/server"
)

func TestFocusRolesAndAttentionE2E(t *testing.T) {
	e := focusEnv(t)
	owner, adminID := server.DevAdminToken, ""
	var me apispec.Actor
	if st := e.do("GET", "/api/v1/me", owner, nil, &me); st != http.StatusOK {
		t.Fatalf("me: %d", st)
	}
	adminID = me.Id.String()

	// 1. Admin lists and updates role rules for architect.
	var roleList apispec.FocusRoleRuleList
	if st := e.do("GET", "/api/v1/agent-rules/roles", owner, nil, &roleList); st != http.StatusOK || len(roleList.Roles) != 8 {
		t.Fatalf("list role rules: %d len=%d", st, len(roleList.Roles))
	}
	var updatedRole apispec.FocusRoleRule
	if st := e.do("PUT", "/api/v1/agent-rules/roles/architect", owner,
		map[string]any{"text": "Custom architect rule for @{handle} by {admins}."}, &updatedRole); st != http.StatusOK || updatedRole.Version != 1 {
		t.Fatalf("update role rule: %d %+v", st, updatedRole)
	}

	// 2. Create an architect API-key agent and verify its instructions & filtered MCP tools.
	var created struct {
		Actor apispec.Actor `json:"actor"`
		Token string        `json:"token"`
	}
	if st := e.do("POST", "/api/v1/agents", owner, map[string]any{
		"handle":       "focus-arch",
		"display_name": "Focus Architect",
		"api_key":      true,
		"agent_role":   "architect",
		"owner_id":     adminID,
		"instructions": "Extra note.",
	}, &created); st != http.StatusCreated {
		t.Fatalf("create architect: %d", st)
	}
	if created.Actor.AgentRole == nil || *created.Actor.AgentRole != apispec.Architect {
		t.Fatalf("expected agent_role=architect, got %+v", created.Actor.AgentRole)
	}
	var instr apispec.AgentInstructions
	if st := e.do("GET", "/api/v1/agent/instructions", created.Token, nil, &instr); st != http.StatusOK {
		t.Fatalf("instructions: %d", st)
	}
	if !strings.Contains(instr.Text, "## Role: architect") || !strings.Contains(instr.Text, "Custom architect rule for @focus-arch") || !strings.Contains(instr.Text, "Extra note.") {
		t.Fatalf("rendered instructions missing role/own parts: %s", instr.Text)
	}

	// Verify MCP tool filtering for architect.
	ctx := context.Background()
	sess, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", created.Token, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	tools, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tl := range tools.Tools {
		names[tl.Name] = true
	}
	if !names["plan_create"] || !names["plan_submit"] || !names["plan_read"] || !names["project_list"] {
		t.Fatalf("architect missing plan/project tools: %v", names)
	}
	if names["approve"] || names["lease_acquire"] || names["preview_start"] || names["workshop_list"] {
		t.Fatalf("architect should not see disallowed tools: %v", names)
	}
	if _, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "approve", Arguments: map[string]any{}}); err == nil {
		t.Fatal("expected CallTool(approve) to be rejected for architect")
	}

	// 3. Per-user Focus toggle on sidebar preferences defaults to false and toggles cleanly.
	var prefs apispec.SidebarPreferences
	if st := e.do("GET", "/api/v1/sidebar/preferences", owner, nil, &prefs); st != http.StatusOK || prefs.FocusEnabled == nil || *prefs.FocusEnabled {
		t.Fatalf("expected default focus_enabled=false, got %+v", prefs)
	}
	if st := e.do("PUT", "/api/v1/sidebar/preferences", owner, map[string]any{"hidden_pages": []string{"wiki"}, "focus_enabled": true}, &prefs); st != http.StatusOK || prefs.FocusEnabled == nil || !*prefs.FocusEnabled {
		t.Fatalf("expected focus_enabled=true, got %+v", prefs)
	}
	// Updating hidden_pages without focus_enabled preserves focus_enabled=true.
	if st := e.do("PUT", "/api/v1/sidebar/preferences", owner, map[string]any{"hidden_pages": []string{}}, &prefs); st != http.StatusOK || prefs.FocusEnabled == nil || !*prefs.FocusEnabled {
		t.Fatalf("expected focus_enabled preserved as true, got %+v", prefs)
	}

	// 4. Attention list returns pending delete requests and ready-proposed plans.
	general := e.generalID()
	ask, _ := e.send(owner, general, map[string]any{"body": "Please delete 1.1."})
	var createdPlan apispec.FocusPlanCreated
	if st := e.do("POST", "/api/v1/plans", owner, map[string]any{
		"title":          "Attention plan",
		"channel_id":     general,
		"thread_root_id": ask.ID,
	}, &createdPlan); st != http.StatusCreated {
		t.Fatalf("create plan: %d", st)
	}
	pid := createdPlan.Plan.Id.String()
	// Add a filled plan revision (chapters 1-6) so we can request delete and propose ready.
	var att apispec.FocusAttentionList
	if st := e.do("GET", "/api/v1/focus/attention", owner, nil, &att); st != http.StatusOK || len(att.Items) != 0 {
		t.Fatalf("empty attention: %d %+v", st, att)
	}
	if st := e.do("POST", "/api/v1/plans/"+pid+"/revisions", owner, map[string]any{"commit": "a1b2c3d", "content": createdPlan.File}, nil); st != http.StatusOK {
		t.Fatalf("submit template: %d", st)
	}
	filled := createdPlan.File
	delBlock := newID()
	for n, b := range map[int]planfile.Block{
		1: {ID: delBlock, Kind: planfile.KindParagraph, Text: "Goal"},
		2: {ID: newID(), Kind: planfile.KindParagraph, Text: "Scope"},
		3: {ID: newID(), Kind: planfile.KindRequirement, Ref: "K1", Text: "**K1.** Req"},
		4: {ID: newID(), Kind: planfile.KindParagraph, Text: "Design"},
		5: {ID: newID(), Kind: planfile.KindParagraph, Text: "Non-goals"},
		6: {ID: newID(), Kind: planfile.KindAcceptance, Ref: "E1", Text: "- requirement: K1\n- precondition: ok\n- steps: step\n- expected: ok\n- check: unit"},
	} {
		filled = newBlockAfter(t, filled, n, b)
	}
	if st := e.do("POST", "/api/v1/plans/"+pid+"/revisions", owner, map[string]any{"commit": "b2c3d4e", "content": filled}, nil); st != http.StatusOK {
		t.Fatalf("submit filled: %d", st)
	}
	if st := e.do("POST", "/api/v1/plans/"+pid+"/propose-ready", owner, nil, nil); st != http.StatusOK {
		t.Fatalf("propose-ready: %d", st)
	}
	if st := e.do("POST", "/api/v1/plans/"+pid+"/delete-requests", owner, map[string]any{
		"blocks":     []string{delBlock},
		"reason":     "Drop goal paragraph",
		"message_id": ask.ID,
	}, nil); st != http.StatusCreated {
		t.Fatalf("request delete: %d", st)
	}
	if st := e.do("GET", "/api/v1/focus/attention", owner, nil, &att); st != http.StatusOK || len(att.Items) != 2 {
		t.Fatalf("expected 2 attention items, got %d %+v", st, att)
	}
	if att.Items[0].Kind != apispec.DeleteRequest || att.Items[1].Kind != apispec.PlanReadyProposed {
		t.Fatalf("expected delete_request (p3) before plan_ready_proposed (p6), got %+v", att.Items)
	}
}

func TestFocusRolesSwitchOff(t *testing.T) {
	e := newEnv(t)
	owner := server.DevAdminToken
	if st, _ := e.raw("GET", "/api/v1/agent-rules/roles", owner, nil); st != http.StatusBadRequest {
		t.Fatalf("GET /agent-rules/roles with FeatureFocus=false: expected 400 (parsed as {version}), got %d", st)
	}
	if st, _ := e.raw("GET", "/api/v1/focus/attention", owner, nil); st != http.StatusNotFound {
		t.Fatalf("GET /focus/attention with FeatureFocus=false: expected 404, got %d", st)
	}
	if st := e.do("POST", "/api/v1/agents", owner, map[string]any{
		"handle":     "arch-off",
		"api_key":    true,
		"agent_role": "architect",
	}, nil); st != http.StatusBadRequest {
		t.Fatalf("POST /agents with agent_role and FeatureFocus=false: expected 400, got %d", st)
	}
}
