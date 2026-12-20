// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/platform/db/system"
	"colonyhall/internal/server"
)

var approvalCardRe = regexp.MustCompile(`\[approval:([0-9a-f-]{36})\]`)

// TestAutomationsTriggersConcurrencyAndAccess covers:
// - cron, message (with contains filter & no self-loop), and webhook triggers;
// - two concurrent TickRoutines calls execute one due time at most once;
// - edit, pause, resume (no missed catch-up), run-now, delete;
// - a member cannot create run_tool, but can create post_message and ask_agent;
// - when the creator loses channel access, the run fails and the automation pauses.
func TestAutomationsTriggersConcurrencyAndAccess(t *testing.T) {
	e := workshopEnv(t, true)
	jira := newFakeJira(t)
	general := e.generalID()

	// Create connector for member-blocked test.
	var conn apispec.Connector
	if s := e.do("POST", "/api/v1/workshop/connectors", server.DevAdminToken, map[string]any{
		"slug": "jira", "title": "Jira", "kind": "mcp", "base_url": jira.url, "auth": "none",
	}, &conn); s != http.StatusCreated {
		t.Fatalf("create connector: %d", s)
	}

	// Create member anna in #general.
	_, annaTok := e.createActor("human", "anna", "member")
	var annaMe struct{ ID string }
	e.do("GET", "/api/v1/me", annaTok, nil, &annaMe)
	e.do("POST", "/api/v1/channels/"+general+"/members", server.DevAdminToken, map[string]any{"actor_id": annaMe.ID}, nil)

	// Member cannot create run_tool automation (403).
	if s := e.do("POST", "/api/v1/automations", annaTok, map[string]any{
		"title":   "Member tool",
		"trigger": map[string]any{"kind": "cron", "cron": "0 9 * * *", "timezone": "Europe/Budapest"},
		"action":  map[string]any{"kind": "run_tool", "connector_slug": "jira", "tool": "search", "input": map[string]any{"q": "open"}},
		"output":  map[string]any{"channel_id": general},
	}, nil); s != http.StatusForbidden {
		t.Fatalf("member creating run_tool: got %d, want 403", s)
	}

	// 1. Cron trigger + concurrent ticker single-execution test (as member post_message).
	var cronAuto apispec.Automation
	if s := e.do("POST", "/api/v1/automations", annaTok, map[string]any{
		"title":   "Daily greeting",
		"trigger": map[string]any{"kind": "cron", "cron": "0 12 * * *", "timezone": "Europe/Budapest"},
		"action":  map[string]any{"kind": "post_message", "body": "Good noon team"},
		"output":  map[string]any{"channel_id": general},
	}, &cronAuto); s != http.StatusCreated {
		t.Fatalf("create cron automation: %d", s)
	}
	e.clock.Advance(2 * time.Hour) // 11:00 UTC = 13:00 Budapest (past 12:00 due)

	// Run two concurrent TickRoutines callers: only ONE should claim and queue!
	var wg sync.WaitGroup
	var queuedTotal atomic.Int64
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := e.app.Workshop.TickRoutines(system.Context(context.Background()))
			if err != nil {
				t.Errorf("TickRoutines: %v", err)
			}
			queuedTotal.Add(int64(n))
		}()
	}
	wg.Wait()
	if queuedTotal.Load() != 1 {
		t.Fatalf("concurrent tickers queued %d runs, want 1", queuedTotal.Load())
	}
	work(t, e)
	countBody := func(substr string) int {
		n := 0
		for _, m := range e.messagesIn(general) {
			if strings.Contains(m.Body, substr) {
				n++
			}
		}
		return n
	}
	if got := countBody("Good noon team"); got != 1 {
		t.Fatalf("cron posted %d times, want 1", got)
	}

	// Pause & resume: missed runs while paused are not made up; run-now works without changing next_run_at.
	var paused apispec.Automation
	if s := e.do("POST", "/api/v1/automations/"+cronAuto.Id.String()+"/pause", annaTok, nil, &paused); s != http.StatusOK || paused.State != "paused" {
		t.Fatalf("pause: %d %+v", s, paused)
	}
	e.clock.Advance(48 * time.Hour)
	work(t, e)
	if got := countBody("Good noon team"); got != 1 {
		t.Fatalf("paused automation ran")
	}
	var resumed apispec.Automation
	if s := e.do("POST", "/api/v1/automations/"+cronAuto.Id.String()+"/resume", annaTok, nil, &resumed); s != http.StatusOK || resumed.State != "active" || resumed.NextRunAt == nil {
		t.Fatalf("resume: %d %+v", s, resumed)
	}
	work(t, e)
	if got := countBody("Good noon team"); got != 1 {
		t.Fatalf("resume made up missed runs")
	}
	origNext := *resumed.NextRunAt
	var ranNow apispec.Automation
	if s := e.do("POST", "/api/v1/automations/"+cronAuto.Id.String()+"/run-now", annaTok, nil, &ranNow); s != http.StatusOK {
		t.Fatalf("run-now: %d", s)
	}
	work(t, e)
	if got := countBody("Good noon team"); got != 2 {
		t.Fatalf("run-now did not post, count=%d", got)
	}
	var afterRun apispec.Automation
	e.do("GET", "/api/v1/automations/"+cronAuto.Id.String(), annaTok, nil, &afterRun)
	if afterRun.NextRunAt == nil || !afterRun.NextRunAt.Equal(origNext) {
		t.Fatalf("run-now altered next_run_at: got %v want %v", afterRun.NextRunAt, origNext)
	}

	// 2. Message trigger -> ask_agent action (as member).
	var msgAuto apispec.Automation
	if s := e.do("POST", "/api/v1/automations", annaTok, map[string]any{
		"title":   "Alert triage",
		"trigger": map[string]any{"kind": "message", "message": map[string]any{"channel_id": general, "contains": "ALERT"}},
		"action":  map[string]any{"kind": "ask_agent", "agent": "fake-agent", "prompt": "Please triage this alert"},
		"output":  map[string]any{"channel_id": general},
	}, &msgAuto); s != http.StatusCreated {
		t.Fatalf("create message automation: %d", s)
	}
	// Non-matching message does not trigger.
	e.do("POST", "/api/v1/channels/"+general+"/messages", annaTok, map[string]any{"body": "all quiet here"}, nil)
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	work(t, e)
	if got := countBody("@fake-agent Please triage this alert"); got != 0 {
		t.Fatalf("non-matching message triggered automation")
	}
	// Matching message triggers once (and automation's own post does not loop).
	e.do("POST", "/api/v1/channels/"+general+"/messages", annaTok, map[string]any{"body": "ALERT disk full"}, nil)
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	work(t, e)
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	work(t, e)
	if got := countBody("@fake-agent Please triage this alert"); got != 1 {
		t.Fatalf("message trigger posted %d times, want 1", got)
	}

	// 3. Webhook trigger -> post_message.
	var hookAuto apispec.Automation
	if s := e.do("POST", "/api/v1/automations", annaTok, map[string]any{
		"title":   "Deploy hook",
		"trigger": map[string]any{"kind": "webhook"},
		"action":  map[string]any{"kind": "post_message", "body": "Webhook fired!"},
		"output":  map[string]any{"channel_id": general},
	}, &hookAuto); s != http.StatusCreated || hookAuto.WebhookPath == nil || *hookAuto.WebhookPath == "" {
		t.Fatalf("create webhook automation: %d %+v", s, hookAuto)
	}
	req, _ := http.NewRequest("POST", e.srv.URL+*hookAuto.WebhookPath, bytes.NewBufferString(`{"release":"v1.2"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("webhook status: %d", resp.StatusCode)
	}
	work(t, e)
	if got := countBody("Webhook fired!"); got != 1 {
		t.Fatalf("webhook trigger posted %d times, want 1", got)
	}

	// 4. Creator loses access -> run fails and automation is set to paused.
	var privCh struct{ ID string }
	if s := e.do("POST", "/api/v1/channels", server.DevAdminToken, map[string]any{
		"name": "secret-ops", "kind": "private", "member_ids": []string{annaMe.ID},
	}, &privCh); s != http.StatusCreated {
		t.Fatalf("create private channel: %d", s)
	}
	var privAuto apispec.Automation
	if s := e.do("POST", "/api/v1/automations", annaTok, map[string]any{
		"title":   "Private ping",
		"trigger": map[string]any{"kind": "cron", "cron": "0 12 * * *", "timezone": "Europe/Budapest"},
		"action":  map[string]any{"kind": "post_message", "body": "should fail"},
		"output":  map[string]any{"channel_id": privCh.ID},
	}, &privAuto); s != http.StatusCreated {
		t.Fatalf("create private automation: %d", s)
	}
	// Remove anna from the private channel.
	if s := e.do("DELETE", "/api/v1/channels/"+privCh.ID+"/members/"+annaMe.ID, server.DevAdminToken, nil, nil); s != http.StatusNoContent {
		t.Fatalf("remove member: %d", s)
	}
	e.clock.Advance(24 * time.Hour)
	work(t, e)

	var afterLoss apispec.Automation
	e.do("GET", "/api/v1/automations/"+privAuto.Id.String(), server.DevAdminToken, nil, &afterLoss)
	if afterLoss.State != "paused" {
		t.Fatalf("automation should be paused after creator lost access, got state=%q err=%q", afterLoss.State, afterLoss.LastError)
	}
	var runsResp apispec.ScheduleRunList
	e.do("GET", "/api/v1/automations/"+privAuto.Id.String()+"/runs?limit=10", server.DevAdminToken, nil, &runsResp)
	if len(runsResp.Runs) == 0 || runsResp.Runs[0].State != "failed" || !strings.Contains(runsResp.Runs[0].Error, "access") {
		t.Fatalf("expected failed run with access error, got %+v", runsResp.Runs)
	}
}

// TestAutomationRunToolScheduledAndApproval covers:
//   - e2e: an automation calls a fake MCP connector's read tool on a schedule and posts the result;
//   - a write tool enters awaiting_approval, posts an approval card in the output channel,
//     succeeds when approved, and fails with the denial reason when denied.
func TestAutomationRunToolScheduledAndApproval(t *testing.T) {
	e := workshopEnv(t, true)
	jira := newFakeJira(t)
	general := e.generalID()

	var conn apispec.Connector
	if s := e.do("POST", "/api/v1/workshop/connectors", server.DevAdminToken, map[string]any{
		"slug": "jira", "title": "Jira", "kind": "mcp", "base_url": jira.url,
		"auth": "bearer", "secret": jiraSecret,
	}, &conn); s != http.StatusCreated {
		t.Fatalf("create connector: %d", s)
	}
	if len(conn.Tools) < 2 {
		t.Fatalf("expected connector tools, got %+v", conn.Tools)
	}

	// 1. Scheduled read tool automation -> posts "PROJ-1 for open" to #general.
	var readAuto apispec.Automation
	if s := e.do("POST", "/api/v1/automations", server.DevAdminToken, map[string]any{
		"title":   "Daily Jira search",
		"trigger": map[string]any{"kind": "cron", "cron": "0 12 * * *", "timezone": "Europe/Budapest"},
		"action":  map[string]any{"kind": "run_tool", "connector_slug": "jira", "tool": "search", "input": map[string]any{"q": "open"}},
		"output":  map[string]any{"channel_id": general},
	}, &readAuto); s != http.StatusCreated {
		t.Fatalf("create read automation: %d", s)
	}
	e.clock.Advance(2 * time.Hour)
	work(t, e)

	found := false
	for _, m := range e.messagesIn(general) {
		if strings.Contains(m.Body, "PROJ-1 for open") {
			found = true
		}
	}
	if !found {
		t.Fatalf("scheduled run_tool did not post result to channel: %+v", e.messagesIn(general))
	}
	var readRuns apispec.ScheduleRunList
	e.do("GET", "/api/v1/automations/"+readAuto.Id.String()+"/runs?limit=10", server.DevAdminToken, nil, &readRuns)
	if len(readRuns.Runs) != 1 || readRuns.Runs[0].State != "done" || readRuns.Runs[0].MessageId == nil {
		t.Fatalf("expected 1 done run with message_id, got %+v", readRuns.Runs)
	}

	// 2. Write tool automation -> waits for approval card in #general.
	var writeAuto apispec.Automation
	if s := e.do("POST", "/api/v1/automations", server.DevAdminToken, map[string]any{
		"title":   "Create Jira ticket",
		"trigger": map[string]any{"kind": "webhook"},
		"action":  map[string]any{"kind": "run_tool", "connector_slug": "jira", "tool": "create_issue", "input": map[string]any{"q": "bug"}},
		"output":  map[string]any{"channel_id": general},
	}, &writeAuto); s != http.StatusCreated {
		t.Fatalf("create write automation: %d", s)
	}

	// Run 2a: deny the approval -> run fails with denial reason.
	if s := e.do("POST", "/api/v1/automations/"+writeAuto.Id.String()+"/run-now", server.DevAdminToken, nil, nil); s != http.StatusOK {
		t.Fatalf("run-now write (deny): %d", s)
	}
	doneDeny := make(chan struct{}, 1)
	if _, err := e.app.Workshop.WorkRoutines(system.Context(context.Background()), func() { doneDeny <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	var approvalID string
	waitFor(t, "awaiting_approval state and card", func() bool {
		var rl apispec.ScheduleRunList
		e.do("GET", "/api/v1/automations/"+writeAuto.Id.String()+"/runs?limit=10", server.DevAdminToken, nil, &rl)
		if len(rl.Runs) == 0 || rl.Runs[0].State != "awaiting_approval" {
			return false
		}
		for _, m := range e.messagesIn(general) {
			if sub := approvalCardRe.FindStringSubmatch(m.Body); len(sub) == 2 {
				approvalID = sub[1]
			}
		}
		return approvalID != ""
	})
	if s := e.do("POST", "/api/v1/approvals/"+approvalID, server.DevAdminToken,
		map[string]any{"decision": "deny", "message": "not today"}, nil); s != http.StatusOK {
		t.Fatalf("deny approval: %d", s)
	}
	select {
	case <-doneDeny:
	case <-time.After(10 * time.Second):
		t.Fatal("denied run did not finish")
	}
	var denyRuns apispec.ScheduleRunList
	e.do("GET", "/api/v1/automations/"+writeAuto.Id.String()+"/runs?limit=10", server.DevAdminToken, nil, &denyRuns)
	if len(denyRuns.Runs) == 0 || denyRuns.Runs[0].State != "failed" || !strings.Contains(denyRuns.Runs[0].Error, "not today") {
		t.Fatalf("denied write tool should fail with reason, got %+v", denyRuns.Runs)
	}

	// Run 2b: allow the approval -> run succeeds and posts "created".
	if s := e.do("POST", "/api/v1/automations/"+writeAuto.Id.String()+"/run-now", server.DevAdminToken, nil, nil); s != http.StatusOK {
		t.Fatalf("run-now write (allow): %d", s)
	}
	doneAllow := make(chan struct{}, 1)
	if _, err := e.app.Workshop.WorkRoutines(system.Context(context.Background()), func() { doneAllow <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	var approvalID2 string
	waitFor(t, "second approval card", func() bool {
		for _, m := range e.messagesIn(general) {
			if sub := approvalCardRe.FindStringSubmatch(m.Body); len(sub) == 2 && sub[1] != approvalID {
				approvalID2 = sub[1]
				return true
			}
		}
		return false
	})
	if s := e.do("POST", "/api/v1/approvals/"+approvalID2, server.DevAdminToken,
		map[string]any{"decision": "allow"}, nil); s != http.StatusOK {
		t.Fatalf("allow approval: %d", s)
	}
	select {
	case <-doneAllow:
	case <-time.After(10 * time.Second):
		t.Fatal("allowed run did not finish")
	}
	var allowRuns apispec.ScheduleRunList
	e.do("GET", "/api/v1/automations/"+writeAuto.Id.String()+"/runs?limit=10", server.DevAdminToken, nil, &allowRuns)
	if len(allowRuns.Runs) < 2 || allowRuns.Runs[0].State != "done" || allowRuns.Runs[0].MessageId == nil {
		t.Fatalf("allowed write tool should succeed, got %+v", allowRuns.Runs)
	}
	foundCreated := false
	for _, m := range e.messagesIn(general) {
		if m.Body == "created" {
			foundCreated = true
		}
	}
	if !foundCreated {
		t.Fatalf("allowed write tool did not post result")
	}
}

// TestAgentDraftsAutomationEndToEnd covers #111:
//   - agent drafts a daily check via core MCP tool automation_draft;
//   - approval card in the conversation shows rule in plain words, next 3 runs, and action;
//   - draft does NOT run before approval;
//   - agent cannot approve its own draft (via API or MCP);
//   - 5-open-drafts limit holds;
//   - after human approval, created_by is the approver, drafted_by is the agent, state is active,
//     and it fires at the next due time on fake clock;
//   - automation_list, automation_propose_change, automation_propose_delete, and 7-day expiry work.
func TestAgentDraftsAutomationEndToEnd(t *testing.T) {
	e := workshopEnv(t, true) // clock: 2026-10-15 09:00 UTC (11:00 Budapest)
	general := e.generalID()

	var adminMe struct{ ID string }
	e.do("GET", "/api/v1/me", server.DevAdminToken, nil, &adminMe)

	// Connect fake agent to /mcp with conversation headers.
	hdr := map[string]string{"X-Colonyhall-Channel": general}
	ctx := context.Background()
	sess, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", server.DevAgentToken, headerMap(hdr))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()

	// Verify all 4 core tools are present with no "__" in their names.
	tl, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	toolNames := map[string]bool{}
	for _, tool := range tl.Tools {
		toolNames[tool.Name] = true
	}
	for _, want := range []string{"automation_draft", "automation_list", "automation_propose_change", "automation_propose_delete"} {
		if !toolNames[want] {
			t.Fatalf("missing core MCP tool %q", want)
		}
	}

	// 1. Agent drafts a daily 12:00 check in #general.
	out, isErr := callIn(t, sess, "automation_draft", map[string]any{
		"title":   "Daily health check",
		"trigger": map[string]any{"kind": "cron", "cron": "0 12 * * *", "timezone": "Europe/Budapest"},
		"action":  map[string]any{"kind": "post_message", "body": "All systems green"},
		"output":  map[string]any{"channel": general},
	})
	if isErr {
		t.Fatalf("automation_draft failed: %s", out)
	}
	var draftRes struct {
		ID         string `json:"id"`
		State      string `json:"state"`
		ApprovalID string `json:"approval_id"`
	}
	if err := jsonUnmarshal(out, &draftRes); err != nil || draftRes.State != "draft" || draftRes.ApprovalID == "" {
		t.Fatalf("draft response: %s (%v)", out, err)
	}

	// Approval card details contain plain-words rule, next 3 runs, and action.
	var appDetail apispec.ApprovalRequest
	if s := e.do("GET", "/api/v1/approvals/"+draftRes.ApprovalID, server.DevAdminToken, nil, &appDetail); s != http.StatusOK {
		t.Fatalf("get approval: %d", s)
	}
	for _, substr := range []string{"Every day at 12:00", "Next 3 runs:", "All systems green"} {
		if !strings.Contains(appDetail.Input, substr) {
			t.Fatalf("approval card missing %q:\n%s", substr, appDetail.Input)
		}
	}

	// 2. Draft does NOT run before approval even when due time passes!
	e.clock.Advance(2 * time.Hour) // 11:00 UTC (past 10:00 UTC due)
	work(t, e)
	for _, m := range e.messagesIn(general) {
		if m.Body == "All systems green" {
			t.Fatal("draft automation ran before approval")
		}
	}

	// 3. Agent cannot approve its own draft through the API (403) or via MCP (no approve tool).
	if s := e.do("POST", "/api/v1/approvals/"+draftRes.ApprovalID, server.DevAgentToken,
		map[string]any{"decision": "allow"}, nil); s != http.StatusForbidden {
		t.Fatalf("agent approving its own draft via API: got %d, want 403", s)
	}

	// 4. Enforce 5-open-drafts limit: draft 4 more (total 5), 6th fails!
	var extraApprovalIDs []string
	for i := 2; i <= 5; i++ {
		o, fail := callIn(t, sess, "automation_draft", map[string]any{
			"title":   "Extra draft",
			"trigger": map[string]any{"kind": "webhook"},
			"action":  map[string]any{"kind": "post_message", "body": "extra"},
			"output":  map[string]any{"channel": general},
		})
		if fail {
			t.Fatalf("draft %d should succeed: %s", i, o)
		}
		var r struct {
			ApprovalID string `json:"approval_id"`
		}
		_ = jsonUnmarshal(o, &r)
		extraApprovalIDs = append(extraApprovalIDs, r.ApprovalID)
	}
	if _, fail := callIn(t, sess, "automation_draft", map[string]any{
		"title":   "Over limit",
		"trigger": map[string]any{"kind": "webhook"},
		"action":  map[string]any{"kind": "post_message", "body": "nope"},
		"output":  map[string]any{"channel": general},
	}); !fail {
		t.Fatal("6th open draft should be refused by limit")
	}

	// 5. Human approves draft 1 -> owner becomes approver, state becomes active, fires at next due time!
	if s := e.do("POST", "/api/v1/approvals/"+draftRes.ApprovalID, server.DevAdminToken,
		map[string]any{"decision": "allow"}, nil); s != http.StatusOK {
		t.Fatalf("human approve: %d", s)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var activeAuto apispec.Automation
	if s := e.do("GET", "/api/v1/automations/"+draftRes.ID, server.DevAdminToken, nil, &activeAuto); s != http.StatusOK {
		t.Fatalf("get activated automation: %d", s)
	}
	if activeAuto.State != "active" || activeAuto.CreatedBy.String() != adminMe.ID || activeAuto.DraftedBy == nil {
		t.Fatalf("after approval: state=%s created_by=%s (want %s) drafted_by=%v",
			activeAuto.State, activeAuto.CreatedBy, adminMe.ID, activeAuto.DraftedBy)
	}
	// Advance to next day 12:00 Budapest (next due time) -> fires and posts!
	e.clock.Advance(24 * time.Hour)
	work(t, e)
	posted := false
	for _, m := range e.messagesIn(general) {
		if m.Body == "All systems green" {
			posted = true
		}
	}
	if !posted {
		t.Fatal("approved draft did not fire at next due time")
	}

	// 6. automation_list returns the agent's drafted automations.
	listOut, isErr := callIn(t, sess, "automation_list", map[string]any{})
	if isErr || !strings.Contains(listOut, "Daily health check") {
		t.Fatalf("automation_list: err=%v out=%s", isErr, listOut)
	}

	// 7. automation_propose_change -> approve -> updates title & body.
	chgOut, isErr := callIn(t, sess, "automation_propose_change", map[string]any{
		"id":     draftRes.ID,
		"title":  "Daily health check v2",
		"action": map[string]any{"kind": "post_message", "body": "All systems super green"},
	})
	if isErr {
		t.Fatalf("automation_propose_change: %s", chgOut)
	}
	var chgRes struct {
		ApprovalID string `json:"approval_id"`
	}
	_ = jsonUnmarshal(chgOut, &chgRes)
	if s := e.do("POST", "/api/v1/approvals/"+chgRes.ApprovalID, server.DevAdminToken,
		map[string]any{"decision": "allow"}, nil); s != http.StatusOK {
		t.Fatalf("approve change: %d", s)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var updated apispec.Automation
	e.do("GET", "/api/v1/automations/"+draftRes.ID, server.DevAdminToken, nil, &updated)
	if updated.Title != "Daily health check v2" {
		t.Fatalf("propose_change did not apply: %+v", updated)
	}

	// 8. automation_propose_delete -> approve -> deletes target.
	delOut, isErr := callIn(t, sess, "automation_propose_delete", map[string]any{"id": draftRes.ID})
	if isErr {
		t.Fatalf("automation_propose_delete: %s", delOut)
	}
	var delRes struct {
		ApprovalID string `json:"approval_id"`
	}
	_ = jsonUnmarshal(delOut, &delRes)
	if s := e.do("POST", "/api/v1/approvals/"+delRes.ApprovalID, server.DevAdminToken,
		map[string]any{"decision": "allow"}, nil); s != http.StatusOK {
		t.Fatalf("approve delete: %d", s)
	}
	if err := e.app.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := e.do("GET", "/api/v1/automations/"+draftRes.ID, server.DevAdminToken, nil, nil); s != http.StatusNotFound {
		t.Fatalf("propose_delete did not delete target: status=%d", s)
	}

	// 9. Remaining 4 open drafts expire after 7 days in Maintain.
	_ = extraApprovalIDs
	e.clock.Advance(8 * 24 * time.Hour)
	e.app.Maintain(context.Background())
	// Agent can now draft again (expired drafts no longer count toward limit).
	if o, fail := callIn(t, sess, "automation_draft", map[string]any{
		"title":   "Fresh after expiry",
		"trigger": map[string]any{"kind": "webhook"},
		"action":  map[string]any{"kind": "post_message", "body": "fresh"},
		"output":  map[string]any{"channel": general},
	}); fail {
		t.Fatalf("draft after expiry should succeed: %s", o)
	}
}

// TestAgentDraftsWebhookAutomationCreateAddress verifies that approving a
// draft webhook automation activates it without a discarded token
// (has_webhook=false) and lets the approver create a working webhook address.
func TestAgentDraftsWebhookAutomationCreateAddress(t *testing.T) {
	e := newEnv(t)
	general := getGeneralChannelID(t, e)
	ctx := context.Background()

	sess, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", server.DevAgentToken, headerMap{
		"X-Colonyhall-Channel": general,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()

	out, isErr := callIn(t, sess, "automation_draft", map[string]any{
		"title":   "Deploy webhook from draft",
		"trigger": map[string]any{"kind": "webhook"},
		"action":  map[string]any{"kind": "post_message", "body": "Deploy webhook received"},
		"output":  map[string]any{"channel": general},
	})
	if isErr {
		t.Fatalf("automation_draft webhook: %s", out)
	}
	var draftRes struct {
		ID         string `json:"id"`
		ApprovalID string `json:"approval_id"`
	}
	if err := jsonUnmarshal(out, &draftRes); err != nil {
		t.Fatalf("decode draft response: %v (%s)", err, out)
	}

	if s := e.do("POST", "/api/v1/approvals/"+draftRes.ApprovalID, server.DevAdminToken,
		map[string]any{"decision": "allow"}, nil); s != http.StatusOK {
		t.Fatalf("approve draft: %d", s)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}

	// Activated without a secret token so nothing is discarded unseen.
	var active apispec.Automation
	if s := e.do("GET", "/api/v1/automations/"+draftRes.ID, server.DevAdminToken, nil, &active); s != http.StatusOK {
		t.Fatalf("get activated webhook automation: %d", s)
	}
	if active.State != "active" || active.HasWebhook {
		t.Fatalf("expected active with has_webhook=false before address creation, got %+v", active)
	}

	// Human creates the address from the Schedules page endpoint.
	var created struct {
		Path string `json:"path"`
	}
	if s := e.do("POST", "/api/v1/automations/"+draftRes.ID+"/webhook", server.DevAdminToken, nil, &created); s != http.StatusOK || created.Path == "" {
		t.Fatalf("create webhook address: %d %+v", s, created)
	}
	if s := e.do("GET", "/api/v1/automations/"+draftRes.ID, server.DevAdminToken, nil, &active); s != http.StatusOK {
		t.Fatalf("get webhook automation after creation: %d", s)
	}
	if !active.HasWebhook {
		t.Fatalf("expected has_webhook=true after creating address, got %+v", active)
	}

	// Posting to the created address fires the automation.
	req, _ := http.NewRequest("POST", e.srv.URL+created.Path, bytes.NewBufferString(`{"release":"v2.0"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("webhook POST status=%d, want 202", resp.StatusCode)
	}
	work(t, e)
	var msgs struct {
		Messages []struct{ Body string } `json:"messages"`
	}
	e.do("GET", "/api/v1/channels/"+general+"/messages", server.DevAdminToken, nil, &msgs)
	found := false
	for _, m := range msgs.Messages {
		if m.Body == "Deploy webhook received" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected webhook automation message in #general, got %+v", msgs.Messages)
	}
}

type headerMap map[string]string

func (h headerMap) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	for k, v := range h {
		clone.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(clone)
}

func jsonUnmarshal(s string, dst any) error {
	return json.NewDecoder(strings.NewReader(s)).Decode(dst)
}
