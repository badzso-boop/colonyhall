// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

func TestWorkMetricsOffSwitch(t *testing.T) {
	e := newEnv(t)
	if st, _ := e.raw("GET", "/api/v1/focus/metrics", server.DevAdminToken, nil); st != http.StatusNotFound {
		t.Fatalf("GET /focus/metrics with FeatureFocus=false: %d, want 404", st)
	}
	if st, _ := e.raw("POST", "/api/v1/focus/ab-baselines", server.DevAdminToken, map[string]any{"title": "test"}); st != http.StatusNotFound && st != http.StatusMethodNotAllowed {
		t.Fatalf("POST /focus/ab-baselines with FeatureFocus=false: %d, want 404/405", st)
	}
}

func TestWorkMetricsAndABE2E(t *testing.T) {
	e := focusEnv(t)
	ctx := context.Background()
	owner := server.DevAdminToken
	agentTok := server.DevAgentToken

	// 1. Agent cannot call Focus metrics REST endpoints.
	if st := e.do("GET", "/api/v1/focus/metrics", agentTok, nil, nil); st != http.StatusForbidden {
		t.Fatalf("agent GET /focus/metrics: %d, want 403", st)
	}
	if st := e.do("POST", "/api/v1/focus/ab-baselines", agentTok, map[string]any{"title": "agent"}, nil); st != http.StatusForbidden {
		t.Fatalf("agent POST /focus/ab-baselines: %d, want 403", st)
	}

	// 2. Ready plan P-1 + go + 1 S work item submitted -> reviewed -> integrated.
	planID, planThreadID := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch-m", "orchestrator")
	w1 := e.newRoleAgent(t, "worker-m", "worker")

	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{
		"orchestrator_id":   orch.id,
		"worker_ids":        []string{w1.id},
		"budget_runs":       12,
		"approve_breakdown": false,
	}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{
		"plan":  "P-1",
		"title": "Build metrics endpoint",
		"size":  "S",
		"refs":  []string{"K1", "E1", "K2", "E2"},
		"areas": []string{"internal/modules/work/"},
	}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("work_breakdown_submit: %s", text)
	}

	items := e.items(t, planID)
	item1 := items[1].Id.String()
	itemThread := ""
	if items[1].ThreadRootId != nil {
		itemThread = items[1].ThreadRootId.String()
	}

	if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}

	// Report one run with session telemetry on the plan's thread, and one non-Focus run on a regular channel thread.
	if st := e.do("POST", "/api/v1/agent/runs", w1.token, map[string]any{
		"phase": "work", "client": "claude-code", "model": "claude-3-7-sonnet", "session_id": "sess-focus-1",
		"channel_id": e.generalID(), "thread_root_id": planThreadID, "items": 1,
		"input_tokens": 1000, "output_tokens": 250, "context_tokens": 5000,
		"has_session_block": true, "start_context_tokens": 4500, "weekly_delta_pct": 2.5,
		"duration_ms": 1500, "status": "ok",
	}, nil); st != http.StatusCreated {
		t.Fatalf("report focus run: %d", st)
	}

	// Non-Focus channel feature thread + run without session block.
	chThread, st := e.send(owner, e.generalID(), map[string]any{"body": "Implement legacy metrics report"})
	if st != http.StatusCreated {
		t.Fatalf("post channel thread: %d", st)
	}
	if _, st := e.send(owner, e.generalID(), map[string]any{"body": "Follow-up in thread", "thread_root_id": chThread.ID}); st != http.StatusCreated {
		t.Fatalf("reply channel thread: %d", st)
	}
	if st := e.do("POST", "/api/v1/agent/runs", w1.token, map[string]any{
		"phase": "direct", "client": "claude-code", "model": "claude-3-7-sonnet", "session_id": "sess-chan-1",
		"channel_id": e.generalID(), "thread_root_id": chThread.ID, "items": 1,
		"input_tokens": 2000, "output_tokens": 400, "context_tokens": 11500,
		"has_session_block": false, "start_context_tokens": 11000,
		"duration_ms": 1200, "status": "ok",
	}, nil); st != http.StatusCreated {
		t.Fatalf("report non-focus run: %d", st)
	}
	_ = itemThread

	// Complete P-1/1 cleanly on first try.
	testRunID := e.passedRun(t, w1.token, item1)
	if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{
		"task":      "P-1/1",
		"summary":   "Metrics shipped",
		"checklist": []map[string]any{{"item": "tests", "status": "ok"}},
		"commit":    "abc1234",
		"test_run":  testRunID,
	}); isErr {
		t.Fatalf("work_submit: %s", text)
	}
	if st := e.do("POST", "/api/v1/work/"+item1+"/review", owner, map[string]any{"pass": true}, nil); st != http.StatusOK {
		t.Fatalf("review pass: %d", st)
	}
	if st := e.do("POST", "/api/v1/work/"+item1+"/integrated", owner, map[string]any{"pr_url": "https://git.example.com/pulls/58"}, nil); st != http.StatusOK {
		t.Fatalf("integrated: %d", st)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}

	// 3. Record an A/B manual baseline snapshot.
	var createdBaseline apispec.FocusABBaseline
	if st := e.do("POST", "/api/v1/focus/ab-baselines", owner, map[string]any{
		"title":          "Pre-focus auth PR",
		"size":           "M",
		"human_messages": 6,
		"human_cards":    4,
		"interruptions":  2,
		"runs_count":     10,
		"lead_seconds":   7200,
		"repair_prs_14d": 1,
		"cost_usd":       1.5,
		"note":           "channel baseline",
	}, &createdBaseline); st != http.StatusCreated || createdBaseline.Title != "Pre-focus auth PR" || createdBaseline.Size != "M" {
		t.Fatalf("POST /focus/ab-baselines: st=%d %+v", st, createdBaseline)
	}

	// 4. Query /api/v1/focus/metrics and verify §15.1, §15.2/§15.3, §16.0, §19.13 metrics.
	var ov apispec.FocusMetricsOverview
	if st := e.do("GET", "/api/v1/focus/metrics", owner, nil, &ov); st != http.StatusOK {
		t.Fatalf("GET /focus/metrics: %d", st)
	}
	if len(ov.Plans) != 1 {
		t.Fatalf("plans len = %d, want 1", len(ov.Plans))
	}
	pm := ov.Plans[0]
	if !pm.Completed || pm.TotalItems != 1 || pm.IntegratedItems != 1 || pm.RunsUsed < 1 || pm.RunsByRole["worker"] < 1 {
		t.Fatalf("plan metric unexpected: %+v", pm)
	}
	if pm.FirstTryAcceptPct == nil || *pm.FirstTryAcceptPct != 100 {
		t.Fatalf("first_try_accept_pct = %v, want 100", pm.FirstTryAcceptPct)
	}
	if ov.Sessions.AvgStartContextWithSession != 4500 || ov.Sessions.SamplesWithSession != 1 ||
		ov.Sessions.AvgStartContextWithoutSession != 11000 || ov.Sessions.SamplesWithoutSession != 1 {
		t.Fatalf("session start context telemetry unexpected: %+v", ov.Sessions)
	}
	if len(ov.Ab.Baselines) != 1 || ov.Ab.Baselines[0].Id != createdBaseline.Id {
		t.Fatalf("AB baselines unexpected: %+v", ov.Ab.Baselines)
	}
	if len(ov.Ab.ChannelThreads) == 0 {
		t.Fatalf("expected live non-Focus channel thread in AB comparison, got none: %+v", ov.Ab)
	}
	if ov.Gate.CompletedPlans != 1 || ov.Gate.MinPlansRequired != 2 || ov.Gate.GateReady {
		t.Fatalf("gate summary unexpected (want 1 completed, not ready): %+v", ov.Gate)
	}

	// Filtered by plan_id preserves gate and baselines while filtering plans.
	var filtered apispec.FocusMetricsOverview
	if st := e.do("GET", "/api/v1/focus/metrics?plan_id="+planID, owner, nil, &filtered); st != http.StatusOK ||
		len(filtered.Plans) != 1 || filtered.Gate.CompletedPlans != 1 || len(filtered.Ab.Baselines) != 1 {
		t.Fatalf("filtered /focus/metrics: st=%d %+v", st, filtered)
	}

	// 5. Per-user default_view preference persists and resets to channels when Focus UI is disabled.
	var prefs apispec.SidebarPreferences
	if st := e.do("PUT", "/api/v1/sidebar/preferences", owner, map[string]any{
		"hidden_pages":  []string{},
		"focus_enabled": true,
		"default_view":  "focus",
	}, &prefs); st != http.StatusOK || prefs.FocusEnabled == nil || !*prefs.FocusEnabled || prefs.DefaultView == nil || *prefs.DefaultView != apispec.Focus {
		t.Fatalf("set default_view=focus: st=%d %+v", st, prefs)
	}
	prefs = apispec.SidebarPreferences{}
	if st := e.do("PUT", "/api/v1/sidebar/preferences", owner, map[string]any{
		"hidden_pages":  []string{},
		"focus_enabled": false,
		"default_view":  "focus",
	}, &prefs); st != http.StatusOK || (prefs.FocusEnabled != nil && *prefs.FocusEnabled) || prefs.DefaultView == nil || *prefs.DefaultView != apispec.Channels {
		t.Fatalf("focus_enabled=false must force default_view=channels: st=%d %+v", st, prefs)
	}
}

// The session metrics count from when the workspace started with Focus on
// (00109): a session from before (e.g. one 00078 made from an old agent
// note) is left out.
func TestWorkMetricsSinceFocusStart(t *testing.T) {
	e := focusEnv(t)
	ctx := context.Background()
	owner, agent := server.DevAdminToken, server.DevAgentToken
	ensure := func() {
		t.Helper()
		root, _ := e.send(owner, e.generalID(), map[string]any{"body": "A thread for a session."})
		var out apispec.EnsureSessionResponse
		if st := e.do("POST", "/api/v1/sessions/ensure", agent, map[string]any{"thread_root_id": root.ID}, &out); st != http.StatusOK {
			t.Fatalf("ensure: %d", st)
		}
	}
	total := func() int {
		t.Helper()
		var ov apispec.FocusMetricsOverview
		if st := e.do("GET", "/api/v1/focus/metrics", owner, nil, &ov); st != http.StatusOK {
			t.Fatalf("metrics: %d", st)
		}
		return ov.Sessions.TotalSessions
	}
	ensure()
	if got := total(); got != 1 {
		t.Fatalf("before the Focus start is recorded (counted from the workspace's creation): %d, want 1", got)
	}
	e.clock.Advance(time.Hour)
	e.app.MarkFocusStarted(ctx)
	e.clock.Advance(time.Minute)
	ensure()
	if got := total(); got != 1 {
		t.Fatalf("after the Focus start: %d sessions, want only the new one", got)
	}
}
