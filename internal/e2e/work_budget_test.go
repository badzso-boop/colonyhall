// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/guard"
	"colonyhall/internal/server"
)

func TestWorkBudgetOffSwitch(t *testing.T) {
	e := newEnv(t)
	if st, _ := e.raw("GET", "/api/v1/focus/budget", server.DevAdminToken, nil); st != http.StatusNotFound {
		t.Fatalf("GET /focus/budget with FeatureFocus=false: %d, want 404", st)
	}
	if st, _ := e.raw("POST", "/api/v1/focus/budget/overrides", server.DevAdminToken, map[string]any{"kind": "today_extra", "extra_pct": 10}); st != http.StatusNotFound && st != http.StatusMethodNotAllowed {
		t.Fatalf("POST /focus/budget/overrides with FeatureFocus=false: %d, want 404/405", st)
	}
}

func TestWorkBudgetPacingE2E(t *testing.T) {
	e := focusEnv(t)
	ctx := context.Background()
	owner := server.DevAdminToken

	// 1. Pair a host so host:<id>:claude-code account usage flows in.
	baseDir := t.TempDir()
	var pc struct{ Code string }
	if st := e.do("POST", "/api/v1/hosts/pairing-codes", owner, nil, &pc); st != http.StatusCreated {
		t.Fatalf("pairing code: %d", st)
	}
	tokFile := filepath.Join(baseDir, "host.token")
	if err := guard.Enroll(ctx, e.srv.URL, pc.Code, "budget-host", tokFile); err != nil {
		t.Fatalf("enroll host: %v", err)
	}
	rawTok, err := os.ReadFile(tokFile)
	if err != nil {
		t.Fatal(err)
	}
	hostClient := &guard.Client{BaseURL: e.srv.URL, Token: strings.TrimSpace(string(rawTok))}

	var hl struct {
		Hosts []apispec.Host `json:"hosts"`
	}
	if st := e.do("GET", "/api/v1/hosts", owner, nil, &hl); st != http.StatusOK || len(hl.Hosts) != 1 {
		t.Fatalf("hosts: %d len=%d", st, len(hl.Hosts))
	}
	hostID := hl.Hosts[0].Id.String()
	accountKey := "host:" + hostID + ":claude-code"

	// 2. Role agents and explicit worker->account binding.
	orch := e.newRoleAgent(t, "orch-b", "orchestrator")
	sup := e.newRoleAgent(t, "sup-b", "supervisor")
	w1 := e.newRoleAgent(t, "worker-b", "worker")

	if st := e.do("PUT", "/api/v1/focus/budget/agents/"+w1.id, owner, map[string]any{"account_key": accountKey}, nil); st != http.StatusNoContent {
		t.Fatalf("bind agent account: %d", st)
	}

	// Report initial Thursday (2026-10-15T09:00Z) limits: 5h=20%, 7d=10% reset Mon Oct 19 -> 20% daily allowance.
	fiveReset := e.clock.Now().Add(3 * time.Hour)
	sevenReset := time.Date(2026, 10, 19, 9, 0, 0, 0, time.UTC)
	reserve := 90
	warn := 80
	if err := hostClient.Report(ctx, guard.HostReport{
		GuardVersion: "test-guard",
		Roots:        []string{baseDir},
		ClaudeLimits: &apispec.ClaudeLimits{
			RateLimitReserve: &reserve,
			RateLimitWarn:    &warn,
			FiveHour:         &apispec.ClaudeRateLimitWindow{Utilization: 0.20, ResetsAt: &fiveReset, Status: "allowed"},
			SevenDay:         &apispec.ClaudeRateLimitWindow{Utilization: 0.10, ResetsAt: &sevenReset, Status: "allowed"},
		},
	}); err != nil {
		t.Fatalf("host report 1: %v", err)
	}

	// Record one historical measured run (4% delta) so §7.8 cost estimate uses measured history.
	reportDelta := func(delta float64, sess string) {
		t.Helper()
		if st := e.do("POST", "/api/v1/agent/runs", w1.token, map[string]any{
			"phase": "direct", "client": "claude-code", "model": "sonnet", "session_id": sess,
			"channel_id": e.generalID(), "items": 1, "input_tokens": 100, "output_tokens": 50,
			"cache_read_tokens": 0, "cache_write_tokens": 0, "duration_ms": 200, "status": "ok",
			"weekly_delta_pct": delta,
		}, nil); st != http.StatusCreated {
			t.Fatalf("report delta %.1f: %d", delta, st)
		}
		if err := e.app.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	reportDelta(4.0, "hist-1")

	// 3. Start P-1 with 3 independent S items.
	planID, _ := readyPlan(t, e)
	base := "/api/v1/plans/" + planID
	if st := e.do("POST", base+"/go", owner, map[string]any{
		"orchestrator_id": orch.id, "worker_ids": []string{w1.id}, "budget_runs": 50,
	}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		title, area, ref string
	}{
		{"Table schema", "migrations/", "K1"},
		{"Save API", "backend/save/", "E1"},
		{"List API", "backend/list/", "E2"},
	} {
		if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{
			"plan": "P-1", "title": item.title, "size": "S", "refs": []string{"E1", item.ref}, "areas": []string{item.area},
		}); isErr {
			t.Fatalf("work_create %s: %s", item.title, text)
		}
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("work_breakdown_submit: %s", text)
	}

	// Exhaust today's 20% daily cap via twenty 1.0% runs (21.0% total -> avg 1%/run -> S item ~4%).
	for i := 0; i < 17; i++ {
		reportDelta(1.0, fmt.Sprintf("chat-exhaust-%d", i))
	}

	var ov apispec.FocusBudgetOverview
	if st := e.do("GET", "/api/v1/focus/budget?plan_id="+planID, owner, nil, &ov); st != http.StatusOK || len(ov.Accounts) != 1 || ov.Accounts[0].Status != "daily_exhausted" || ov.PlanEstimate == nil || ov.PlanEstimate.EstimatedWeeklyPct <= 0 {
		t.Fatalf("budget overview exhausted: st=%d %+v", st, ov)
	}

	// 4. Approve breakdown -> item 1 cannot start (daily budget exhausted) -> waiting + attention card.
	if st := e.do("POST", base+"/breakdown/decision", owner, map[string]any{"decision": "approve"}, nil); st != http.StatusOK {
		t.Fatalf("approve breakdown: %d", st)
	}
	items := e.items(t, planID)
	if items[1].State != "new" || items[1].BudgetWaitReason == nil || *items[1].BudgetWaitReason != "daily" || items[1].BudgetWaitUntil == nil {
		t.Fatalf("item 1 should wait on daily budget: %+v", items[1])
	}

	var att apispec.FocusAttentionList
	if st := e.do("GET", "/api/v1/focus/attention", owner, nil, &att); st != http.StatusOK {
		t.Fatalf("attention: %d", st)
	}
	foundBudgetCard := false
	for _, it := range att.Items {
		if it.Kind == "work_budget_exhausted" && it.AccountKey != nil && *it.AccountKey == accountKey {
			foundBudgetCard = true
		}
	}
	if !foundBudgetCard {
		t.Fatalf("expected work_budget_exhausted card in %+v", att.Items)
	}

	// Supervisor can inspect budget status over MCP.
	if txt, isErr := e.mcpCall(sup.token, "budget_status", map[string]any{"plan": "P-1"}); isErr || !strings.Contains(txt, accountKey) {
		t.Fatalf("budget_status mcp: err=%v %s", isErr, txt)
	}

	// 5. [+10% ma] override unlocks item 1 immediately!
	if st := e.do("POST", "/api/v1/focus/budget/overrides", owner, map[string]any{
		"plan_id": planID, "account_key": accountKey, "kind": "today_extra", "extra_pct": 10, "reason": "finish item 1",
	}, nil); st != http.StatusCreated {
		t.Fatalf("today_extra override: %d", st)
	}
	items = e.items(t, planID)
	if items[1].State != "assigned" || items[1].BudgetWaitReason != nil {
		t.Fatalf("item 1 after +10%% override: %+v", items[1])
	}

	// Finish item 1 and spend the remaining extra daily budget (+10% -> 30.5% used).
	reportDelta(10.0, "item1-cost")
	finishItem := func(num int, it apispec.FocusWorkItem, sha string) {
		t.Helper()
		ref := "P-1/" + string(rune('0'+num))
		if text, isErr := e.mcpCall(w1.token, "work_start", map[string]any{"task": ref}); isErr {
			t.Fatalf("work_start %s: %s", ref, text)
		}
		trID := e.passedRun(t, w1.token, it.Id.String())
		if text, isErr := e.mcpCall(w1.token, "work_submit", map[string]any{
			"task": ref, "summary": "done", "checklist": []map[string]any{{"item": "tests", "status": "ok"}}, "commit": sha, "test_run": trID,
		}); isErr {
			t.Fatalf("work_submit %s: %s", ref, text)
		}
		if st := e.do("POST", "/api/v1/work/"+it.Id.String()+"/review", owner, map[string]any{"pass": true}, nil); st != http.StatusOK {
			t.Fatalf("review approve %s: %d", ref, st)
		}
		if st := e.do("POST", "/api/v1/work/"+it.Id.String()+"/integrated", owner, map[string]any{"pr_url": "https://git.example.com/pulls/" + sha}, nil); st != http.StatusOK {
			t.Fatalf("integrated %s: %d", ref, st)
		}
	}
	finishItem(1, items[1], "abc1001")

	// Item 2 should wait on daily budget because 30.5 >= 30.0.
	items = e.items(t, planID)
	if items[2].State != "new" || items[2].BudgetWaitReason == nil || *items[2].BudgetWaitReason != "daily" {
		t.Fatalf("item 2 should wait on daily cap: %+v", items[2])
	}

	// 6. Advance clock past Europe/Budapest midnight to Friday -> TickBudget rolls snapshot & assigns item 2!
	e.clock.Advance(time.Date(2026, 10, 16, 6, 0, 0, 0, time.UTC).Sub(e.clock.Now()))
	if assigned, err := e.app.Work.TickBudget(ctx); err != nil || assigned < 1 {
		t.Fatalf("TickBudget Friday rollover: assigned=%d err=%v", assigned, err)
	}
	items = e.items(t, planID)
	if items[2].State != "assigned" {
		t.Fatalf("item 2 after Friday rollover: %+v", items[2])
	}

	// 7. Complete item 2 while 5h limit is high (85%), so item 3 waits silently with five_hour_wait (no attention card).
	fiveReset2 := e.clock.Now().Add(2 * time.Hour)
	if err := hostClient.Report(ctx, guard.HostReport{
		GuardVersion: "test-guard",
		Roots:        []string{baseDir},
		ClaudeLimits: &apispec.ClaudeLimits{
			RateLimitReserve: &reserve,
			RateLimitWarn:    &warn,
			FiveHour:         &apispec.ClaudeRateLimitWindow{Utilization: 0.85, ResetsAt: &fiveReset2, Status: "allowed"},
			SevenDay:         &apispec.ClaudeRateLimitWindow{Utilization: 0.35, ResetsAt: &sevenReset, Status: "allowed"},
		},
	}); err != nil {
		t.Fatalf("host report 5h high: %v", err)
	}
	finishItem(2, items[2], "abc1002")

	items = e.items(t, planID)
	if items[3].State != "new" || items[3].BudgetWaitReason == nil || *items[3].BudgetWaitReason != "five_hour_wait" {
		t.Fatalf("item 3 should wait on five_hour_wait: %+v", items[3])
	}
	e.do("GET", "/api/v1/focus/attention", owner, nil, &att)
	for _, it := range att.Items {
		if it.Kind == "work_budget_exhausted" {
			t.Fatalf("five_hour_wait must NOT emit work_budget_exhausted attention card: %+v", it)
		}
	}

	// Advance past 5h reset, but also hit hard weekly reserve (90%) -> reserve blocks even unlimited_today!
	if err := hostClient.Report(ctx, guard.HostReport{
		GuardVersion: "test-guard",
		Roots:        []string{baseDir},
		ClaudeLimits: &apispec.ClaudeLimits{
			RateLimitReserve: &reserve,
			RateLimitWarn:    &warn,
			FiveHour:         &apispec.ClaudeRateLimitWindow{Utilization: 0.10, ResetsAt: &fiveReset2, Status: "allowed"},
			SevenDay:         &apispec.ClaudeRateLimitWindow{Utilization: 0.90, ResetsAt: &sevenReset, Status: "allowed"},
		},
	}); err != nil {
		t.Fatalf("host report 90%% reserve: %v", err)
	}
	if st := e.do("POST", "/api/v1/focus/budget/overrides", owner, map[string]any{
		"plan_id": planID, "account_key": accountKey, "kind": "unlimited_today", "reason": "try crossing reserve",
	}, nil); st != http.StatusCreated {
		t.Fatalf("unlimited_today override: %d", st)
	}
	items = e.items(t, planID)
	if items[3].State != "new" || items[3].BudgetWaitReason == nil || *items[3].BudgetWaitReason != "reserve" {
		t.Fatalf("hard reserve 90%% must never be crossed: %+v", items[3])
	}

	// Lower weekly usage back below reserve (40%), advance past 5h reset -> TickBudget assigns item 3!
	if err := hostClient.Report(ctx, guard.HostReport{
		GuardVersion: "test-guard",
		Roots:        []string{baseDir},
		ClaudeLimits: &apispec.ClaudeLimits{
			RateLimitReserve: &reserve,
			RateLimitWarn:    &warn,
			FiveHour:         &apispec.ClaudeRateLimitWindow{Utilization: 0.85, ResetsAt: &fiveReset2, Status: "allowed"},
			SevenDay:         &apispec.ClaudeRateLimitWindow{Utilization: 0.40, ResetsAt: &sevenReset, Status: "allowed"},
		},
	}); err != nil {
		t.Fatalf("host report below reserve: %v", err)
	}
	e.clock.Advance(fiveReset2.Add(time.Minute).Sub(e.clock.Now()))
	if assigned, err := e.app.Work.TickBudget(ctx); err != nil || assigned != 1 {
		t.Fatalf("TickBudget after 5h reset: assigned=%d err=%v", assigned, err)
	}
	items = e.items(t, planID)
	if items[3].State != "assigned" || items[3].BudgetWaitReason != nil {
		t.Fatalf("item 3 after 5h reset: %+v", items[3])
	}
}

// Part 18 (docs/27 7.7): an account's weekly quota over 60% midweek is a
// human's signal on each running plan whose agents use the account (in
// the combined notice) and wakes the plan's supervisor agent, once a day.
func TestWorkBudgetAlertReachesThePlan(t *testing.T) {
	e := focusEnv(t)
	ctx := context.Background()
	owner := server.DevAdminToken
	drain := func() {
		t.Helper()
		if err := e.app.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var pc struct{ Code string }
	if st := e.do("POST", "/api/v1/hosts/pairing-codes", owner, nil, &pc); st != http.StatusCreated {
		t.Fatalf("pairing code: %d", st)
	}
	baseDir := t.TempDir()
	tokFile := filepath.Join(baseDir, "host.token")
	if err := guard.Enroll(ctx, e.srv.URL, pc.Code, "budget-host", tokFile); err != nil {
		t.Fatalf("enroll host: %v", err)
	}
	rawTok, err := os.ReadFile(tokFile)
	if err != nil {
		t.Fatal(err)
	}
	hostClient := &guard.Client{BaseURL: e.srv.URL, Token: strings.TrimSpace(string(rawTok))}
	var hl struct {
		Hosts []apispec.Host `json:"hosts"`
	}
	e.do("GET", "/api/v1/hosts", owner, nil, &hl)
	accountKey := "host:" + hl.Hosts[0].Id.String() + ":claude-code"

	orch := e.newRoleAgent(t, "orch-b", "orchestrator")
	sup := e.newRoleAgent(t, "sup-b", "supervisor")
	w1 := e.newRoleAgent(t, "worker-b", "worker")
	if st := e.do("PUT", "/api/v1/focus/budget/agents/"+w1.id, owner, map[string]any{"account_key": accountKey}, nil); st != http.StatusNoContent {
		t.Fatalf("bind agent account: %d", st)
	}
	planID, planThread := readyPlan(t, e)
	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id,
		"worker_ids": []string{w1.id}, "supervisor_id": sup.id, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save the result", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	drain()
	inbox := func(tok string) int {
		t.Helper()
		var in apispec.Inbox
		e.do("GET", "/api/v1/agent/inbox", tok, nil, &in)
		return in.Total
	}
	threadHas := func(text string) int {
		t.Helper()
		var th apispec.Thread
		e.do("GET", "/api/v1/messages/"+planThread+"/thread", owner, nil, &th)
		n := 0
		for _, m := range th.Replies {
			if strings.Contains(m.Body, text) {
				n++
			}
		}
		return n
	}
	report := func(weekly float32) {
		t.Helper()
		reset := time.Date(2026, 10, 19, 9, 0, 0, 0, time.UTC)
		if err := hostClient.Report(ctx, guard.HostReport{GuardVersion: "test-guard", Roots: []string{baseDir},
			ClaudeLimits: &apispec.ClaudeLimits{
				FiveHour: &apispec.ClaudeRateLimitWindow{Utilization: 0.10, Status: "allowed"},
				SevenDay: &apispec.ClaudeRateLimitWindow{Utilization: weekly, ResetsAt: &reset, Status: "allowed"},
			}}); err != nil {
			t.Fatalf("host report: %v", err)
		}
		drain()
	}

	// Thursday (the test clock's 2026-10-15), 40%: nothing.
	supBefore := inbox(sup.token)
	report(0.40)
	if inbox(sup.token) != supBefore || threadHas("Budget (") != 0 {
		t.Fatal("a signal under 60%")
	}
	// 65%: the supervisor is woken in the plan's thread, once a day.
	report(0.65)
	if got := inbox(sup.token); got != supBefore+1 || threadHas("@sup-b Budget (midweek_weekly_over_60) on P-1: Account") != 1 {
		t.Fatalf("the supervisor's wake: inbox %d, want %d", got, supBefore+1)
	}
	report(0.66)
	if got := inbox(sup.token); got != supBefore+1 {
		t.Fatalf("the same day again: inbox %d", got)
	}
	// The human gets it in the plan's combined notice.
	e.clock.Advance(time.Hour + time.Minute)
	if _, err := e.app.Work.SuperviseDue(ctx, t.Logf); err != nil {
		t.Fatal(err)
	}
	drain()
	if threadHas("- [budget] Account") != 1 {
		t.Fatal("the budget signal is not in the human's combined notice")
	}
}
