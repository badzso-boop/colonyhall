// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/fakeagent"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/server"
)

func TestSessionsFeatureSwitchOff(t *testing.T) {
	e := newEnv(t) // FeatureFocus defaults to false
	st, _ := e.raw("GET", "/api/v1/sessions", server.DevAdminToken, nil)
	if st != http.StatusNotFound {
		t.Fatalf("expected 404 when FeatureFocus is off, got %d", st)
	}

	ctx := context.Background()
	sess, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", server.DevAgentToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	tools, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if strings.HasPrefix(tl.Name, "session_") {
			t.Fatalf("did not expect MCP tool %q when FeatureFocus is off", tl.Name)
		}
	}
}

func TestSessionsEndToEndLifecycle(t *testing.T) {
	e := newEnvWith(t, func(o *server.Options) {
		o.FeatureFocus = true
	})
	ctx := context.Background()

	// Create a second agent for handover.
	var createdAgent struct {
		Actor struct{ ID string } `json:"actor"`
		Token string              `json:"token"`
	}
	st := e.do("POST", "/api/v1/agents", server.DevAdminToken, map[string]any{
		"handle": "coder-two", "display_name": "Coder Two", "api_key": true,
	}, &createdAgent)
	if st != http.StatusCreated {
		t.Fatalf("create second agent: %d", st)
	}
	// Add coder-two to #general.
	var chans struct {
		Channels []struct{ ID, Name string } `json:"channels"`
	}
	e.do("GET", "/api/v1/channels", server.DevAdminToken, nil, &chans)
	chID := chans.Channels[0].ID
	e.do("POST", "/api/v1/channels/"+chID+"/members", server.DevAdminToken, map[string]any{
		"actor_id": createdAgent.Actor.ID, "can_write": true,
	}, nil)

	// Human posts root message.
	m, st := e.send(server.DevAdminToken, chID, map[string]any{"body": "Fix OAuth callback on production"})
	if st != http.StatusCreated {
		t.Fatalf("send root: %d", st)
	}

	// Agent connects via MCP with X-Colonyhall-Thread header.
	clientSession, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", server.DevAgentToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = clientSession.Close() }()

	// 1. session_name (invalid first -> suggestions, then valid).
	res, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "session_name",
		Arguments: map[string]any{"name": "auth-fix-3", "thread": m.ID},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected error result for invalid name, got err=%v res=%+v", err, res)
	}
	res, err = clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "session_name",
		Arguments: map[string]any{"name": "fix-oauth-callback-prod", "thread": m.ID},
	})
	if err != nil || res.IsError {
		t.Fatalf("session_name failed: err=%v res=%+v", err, res)
	}
	var namedOut struct {
		SessionID string `json:"session_id"`
		Name      string `json:"name"`
	}
	_ = json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &namedOut)

	// 2. session_state_set + version conflict check.
	res, err = clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "session_state_set",
		Arguments: map[string]any{
			"thread":           m.ID,
			"goal":             "Fix OAuth callback failing on production",
			"status":           "active",
			"progress":         []string{"Reproduced clock skew failure"},
			"next":             []string{"Add tolerance in callback"},
			"expected_version": 1,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("session_state_set v2 failed: err=%v res=%+v", err, res)
	}
	res, err = clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "session_state_set",
		Arguments: map[string]any{
			"thread":           m.ID,
			"next":             []string{"Conflicting update"},
			"expected_version": 1,
		},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected version_conflict error, got err=%v res=%+v", err, res)
	}

	// 3. session_log_add with promote=true -> human approves -> decision created.
	res, err = clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "session_log_add",
		Arguments: map[string]any{
			"thread":    m.ID,
			"kind":      "decision",
			"decision":  "Tolerate 120s clock skew in OAuth callback",
			"rationale": "Shared LB cannot be reconfigured",
			"promote":   true,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("session_log_add failed: err=%v res=%+v", err, res)
	}
	var logOut struct {
		EntryID string `json:"entry_id"`
	}
	_ = json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &logOut)
	st = e.do("POST", "/api/v1/sessions/"+namedOut.SessionID+"/log/"+logOut.EntryID+"/promote", server.DevAdminToken, map[string]any{
		"approve": true,
	}, nil)
	if st != http.StatusOK {
		t.Fatalf("promote failed: %d", st)
	}

	// 4. Question asked -> automatic blocked -> question answered -> automatic active!
	res, err = clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "ask",
		Arguments: map[string]any{
			"question": "Use staging or prod for verification?",
			"channel":  "#general",
			"thread":   m.ID,
			"options":  []string{"staging", "prod"},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("ask failed: err=%v res=%+v", err, res)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	var detail struct {
		Session struct {
			Status     string `json:"status"`
			BlockerRef string `json:"blocker_ref"`
		} `json:"session"`
	}
	e.do("GET", "/api/v1/sessions/"+namedOut.SessionID, server.DevAdminToken, nil, &detail)
	if detail.Session.Status != sessions.StatusBlocked || detail.Session.BlockerRef != "Q-1" {
		t.Fatalf("expected blocked on Q-1, got %+v", detail.Session)
	}

	// Human answers Q-1.
	st = e.do("POST", "/api/v1/questions/Q-1/answer", server.DevAdminToken, map[string]any{"answer": "Use staging"}, nil)
	if st != http.StatusOK {
		t.Fatalf("answer failed: %d", st)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	e.do("GET", "/api/v1/sessions/"+namedOut.SessionID, server.DevAdminToken, nil, &detail)
	if detail.Session.Status != sessions.StatusActive {
		t.Fatalf("expected active after Q-1 answered, got %+v", detail.Session)
	}

	// 5. Legacy note_set syncs to session notes field.
	res, err = clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "note_set",
		Arguments: map[string]any{"thread": m.ID, "text": "Legacy note bridge check"},
	})
	if err != nil || res.IsError {
		t.Fatalf("note_set failed: err=%v res=%+v", err, res)
	}
	var ctxResp struct {
		PromptBlock string `json:"prompt_block"`
		LatestState struct {
			Notes string `json:"notes"`
		} `json:"latest_state"`
	}
	st = e.do("GET", "/api/v1/sessions/context?thread="+m.ID, server.DevAgentToken, nil, &ctxResp)
	if st != http.StatusOK || ctxResp.LatestState.Notes != "Legacy note bridge check" || !strings.Contains(ctxResp.PromptBlock, "<colonyhall_session") {
		t.Fatalf("unexpected context response: st=%d %+v", st, ctxResp)
	}

	// 6. ReportRun flags non-conforming reply vs conforming reply.
	badReply, _ := e.send(server.DevAgentToken, chID, map[string]any{"body": "Fixed it!", "thread_root_id": m.ID})
	goodReply, _ := e.send(server.DevAgentToken, chID, map[string]any{
		"body": "**Result:** Fixed OAuth clock skew.\n**Changes:**\n1. Updated handler", "thread_root_id": m.ID,
	})
	e.do("POST", "/api/v1/agent/runs", server.DevAgentToken, map[string]any{
		"phase": "direct", "client": "claude-code", "model": "sonnet", "session_id": "s1",
		"channel_id": chID, "thread_root_id": m.ID, "items": 1,
		"input_tokens": 10, "output_tokens": 10, "cache_read_tokens": 0, "cache_write_tokens": 0,
		"duration_ms": 100, "status": "ok", "reply_message_id": badReply.ID,
	}, nil)
	e.do("POST", "/api/v1/agent/runs", server.DevAgentToken, map[string]any{
		"phase": "direct", "client": "claude-code", "model": "sonnet", "session_id": "s2",
		"channel_id": chID, "thread_root_id": m.ID, "items": 1,
		"input_tokens": 10, "output_tokens": 10, "cache_read_tokens": 0, "cache_write_tokens": 0,
		"duration_ms": 100, "status": "ok", "reply_message_id": goodReply.ID,
	}, nil)
	var runsList struct {
		Runs []struct {
			ReplyMessageID     string `json:"reply_message_id"`
			NonConformingReply bool   `json:"non_conforming_reply"`
		} `json:"runs"`
	}
	e.do("GET", "/api/v1/runs", server.DevAdminToken, nil, &runsList)
	for _, r := range runsList.Runs {
		if r.ReplyMessageID == badReply.ID && !r.NonConformingReply {
			t.Fatalf("expected non_conforming_reply=true for bad reply")
		}
		if r.ReplyMessageID == goodReply.ID && r.NonConformingReply {
			t.Fatalf("expected non_conforming_reply=false for good reply")
		}
	}

	// 7. Handover + takeover.
	var handoverResp struct {
		OldSession struct{ Status string }     `json:"old_session"`
		NewSession struct{ ID, Status string } `json:"new_session"`
	}
	st = e.do("POST", "/api/v1/sessions/"+namedOut.SessionID+"/handover", server.DevAdminToken, map[string]any{
		"to_agent_id": createdAgent.Actor.ID, "note": "Pass to coder-two",
	}, &handoverResp)
	if st != http.StatusOK || handoverResp.OldSession.Status != sessions.StatusAbandoned {
		t.Fatalf("handover failed: st=%d %+v", st, handoverResp)
	}
	var takeoverResp struct {
		Session  struct{ Status string } `json:"session"`
		Markdown string                  `json:"markdown"`
	}
	st = e.do("POST", "/api/v1/sessions/"+handoverResp.NewSession.ID+"/takeover", server.DevAdminToken, nil, &takeoverResp)
	if st != http.StatusOK || takeoverResp.Session.Status != sessions.StatusPaused || !strings.Contains(takeoverResp.Markdown, "Tolerate 120s clock skew") {
		t.Fatalf("takeover failed: st=%d %+v", st, takeoverResp)
	}
}
