// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/server"
)

// listIDs is the caller's GET /channels, as channel id -> member_archived_at set.
func (e *env) listIDs(token, query string) map[string]bool {
	e.t.Helper()
	var l apispec.ChannelList
	if s := e.do("GET", "/api/v1/channels"+query, token, nil, &l); s != http.StatusOK {
		e.t.Fatalf("GET /channels%s: %d", query, s)
	}
	out := map[string]bool{}
	for _, c := range l.Channels {
		out[c.Id.String()] = c.MemberArchivedAt != nil
	}
	return out
}

func (e *env) openDM(token string, others ...string) string {
	e.t.Helper()
	var dm apispec.Channel
	if s := e.do("POST", "/api/v1/dms", token, map[string]any{"actor_ids": others}, &dm); s != http.StatusOK && s != http.StatusCreated {
		e.t.Fatalf("open DM: %d", s)
	}
	return dm.Id.String()
}

func (e *env) meID(token string) string {
	e.t.Helper()
	var me struct{ ID string }
	if s := e.do("GET", "/api/v1/me", token, nil, &me); s != http.StatusOK {
		e.t.Fatalf("GET /me: %d", s)
	}
	return me.ID
}

// TestMemberArchiveIsPerMember: archiving a DM or a channel is the
// archiving member's own business. It leaves their list and becomes
// read-only for them only; the other members see nothing change and keep
// writing; the member reads the history and can unarchive it.
func TestMemberArchiveIsPerMember(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	annaID, annaTok := e.createUser("anna", "Anna")
	_, bobTok := e.createUser("bob", "Bob")
	_, admin2Tok := e.createActor("human", "admin2", "admin")
	adminID := e.meID(server.DevAdminToken)
	dm := e.openDM(annaTok, adminID)
	team := e.createChannel("team", annaID)
	first, _ := e.send(server.DevAdminToken, dm, map[string]any{"body": "hello anna"})

	annaWS := e.dialWS(ctx, annaTok)
	adminWS := e.dialWS(ctx, server.DevAdminToken)
	admin2WS := e.dialWS(ctx, admin2Tok)

	// Agents have no list of their own to tidy; outsiders learn nothing.
	if s := e.do("PUT", "/api/v1/channels/"+e.generalID()+"/member-archive", server.DevAgentToken, nil, nil); s != http.StatusForbidden {
		t.Fatalf("agent archiving for itself: %d", s)
	}
	if s := e.do("PUT", "/api/v1/channels/"+dm+"/member-archive", bobTok, nil, nil); s != http.StatusNotFound {
		t.Fatalf("an outsider archiving anna's DM: %d", s)
	}

	var c apispec.Channel
	if s := e.do("PUT", "/api/v1/channels/"+dm+"/member-archive", annaTok, nil, &c); s != http.StatusOK || c.MemberArchivedAt == nil {
		t.Fatalf("archive the DM for anna: %d %+v", s, c)
	}
	// Again: nothing changes, still archived.
	var again apispec.Channel
	if s := e.do("PUT", "/api/v1/channels/"+dm+"/member-archive", annaTok, nil, &again); s != http.StatusOK || again.MemberArchivedAt == nil ||
		!again.MemberArchivedAt.Equal(*c.MemberArchivedAt) {
		t.Fatalf("archive again must change nothing: %d %+v", s, again)
	}

	// Anna's active list drops it; the full list marks it.
	if _, ok := e.listIDs(annaTok, "")[dm]; ok {
		t.Fatal("an archived DM is still on anna's active list")
	}
	if archived, ok := e.listIDs(annaTok, "?include_member_archived=true")[dm]; !ok || !archived {
		t.Fatalf("include_member_archived must list it marked: %v %v", ok, archived)
	}
	// Per member: the admin (the other member) sees it live, unmarked.
	if archived, ok := e.listIDs(server.DevAdminToken, "")[dm]; !ok || archived {
		t.Fatalf("the other member's view changed: listed %v, marked %v", ok, archived)
	}
	if v := e.channelView(server.DevAdminToken, dm); v.MemberArchivedAt != nil {
		t.Fatalf("the other member's channel carries anna's archive: %+v", v)
	}

	// Read-only for anna: send, reply, react, pin, upload.
	st, body := e.raw("POST", "/api/v1/channels/"+dm+"/messages", annaTok, map[string]any{"body": "x"})
	if st != http.StatusConflict || !strings.Contains(body, "conversation_archived") {
		t.Fatalf("anna sends into her archived DM: %d %s", st, body)
	}
	if s := e.do("POST", "/api/v1/channels/"+dm+"/messages", annaTok, map[string]any{"body": "x", "thread_root_id": first.ID}, nil); s != http.StatusConflict {
		t.Fatalf("anna replies in a thread: %d", s)
	}
	if s := e.do("PUT", "/api/v1/messages/"+first.ID+"/reactions/%F0%9F%91%8D", annaTok, nil, nil); s != http.StatusConflict {
		t.Fatalf("anna reacts: %d", s)
	}
	if s := e.do("PUT", "/api/v1/messages/"+first.ID+"/pin", annaTok, nil, nil); s != http.StatusConflict {
		t.Fatalf("anna pins: %d", s)
	}
	if s, _ := uploadMultipart(t, e, dm, "a.txt", []byte("x"), annaTok); s != http.StatusConflict {
		t.Fatalf("anna uploads: %d", s)
	}
	// The other member still writes, and anna still reads all of it.
	later, s := e.send(server.DevAdminToken, dm, map[string]any{"body": "still here"})
	if s != http.StatusCreated {
		t.Fatalf("the other member writes into the DM: %d", s)
	}
	var msgs apispec.MessageList
	if s := e.do("GET", "/api/v1/channels/"+dm+"/messages", annaTok, nil, &msgs); s != http.StatusOK || len(msgs.Messages) < 2 ||
		msgs.Messages[len(msgs.Messages)-1].Id.String() != later.ID {
		t.Fatalf("anna reads the history: %d %+v", s, msgs)
	}
	if v := e.channelView(annaTok, dm); v.MemberArchivedAt == nil {
		t.Fatalf("anna's channel view lost her archive: %+v", v)
	}

	// The event reaches anna's other tabs only: not the other member, not another admin.
	e.send(server.DevAdminToken, e.generalID(), map[string]any{"body": "sentinel"})
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if seen := eventsUntil(t, ctx, annaWS, "message.created"); !slices.Contains(seen, "conversation.archived") {
		t.Fatalf("anna's other tabs must hear of her archive: %v", seen)
	}
	for name, ws := range map[string]*websocket.Conn{"the other member": adminWS, "another admin": admin2WS} {
		if seen := eventsUntilBody(t, ctx, ws, "sentinel"); slices.Contains(seen, "conversation.archived") {
			t.Fatalf("%s heard of anna's archive: %v", name, seen)
		}
	}

	// A group channel too: anna is out, the admin keeps talking.
	if s := e.do("PUT", "/api/v1/channels/"+team+"/member-archive", annaTok, nil, nil); s != http.StatusOK {
		t.Fatalf("archive #team for anna: %d", s)
	}
	if s := e.do("POST", "/api/v1/channels/"+team+"/messages", annaTok, map[string]any{"body": "x"}, nil); s != http.StatusConflict {
		t.Fatalf("anna writes in her archived channel: %d", s)
	}
	if _, s := e.send(server.DevAdminToken, team, map[string]any{"body": "team news"}); s != http.StatusCreated {
		t.Fatalf("the admin writes in #team: %d", s)
	}
	if v := e.channelView(server.DevAdminToken, team); v.MemberArchivedAt != nil {
		t.Fatalf("#team is archived for the admin too: %+v", v)
	}

	// Not the global archive: a DM still cannot be archived globally, and
	// the global archive of #team leaves anna's own archive alone.
	if s := e.do("POST", "/api/v1/channels/"+dm+"/archive", server.DevAdminToken, nil, nil); s != http.StatusConflict {
		t.Fatalf("global archive of a DM: %d", s)
	}
	e.do("POST", "/api/v1/channels/"+team+"/archive", server.DevAdminToken, nil, nil)
	e.do("POST", "/api/v1/channels/"+team+"/unarchive", server.DevAdminToken, nil, nil)
	if v := e.channelView(annaTok, team); v.MemberArchivedAt == nil || v.ArchivedAt != nil {
		t.Fatalf("the global archive changed anna's own: %+v", v)
	}

	// Unarchive: back on her list and writable again.
	var back apispec.Channel
	if s := e.do("DELETE", "/api/v1/channels/"+dm+"/member-archive", annaTok, nil, &back); s != http.StatusOK || back.MemberArchivedAt != nil {
		t.Fatalf("unarchive the DM: %d %+v", s, back)
	}
	if archived, ok := e.listIDs(annaTok, "")[dm]; !ok || archived {
		t.Fatalf("the DM is back on anna's list: %v %v", ok, archived)
	}
	if _, s := e.send(annaTok, dm, map[string]any{"body": "back"}); s != http.StatusCreated {
		t.Fatalf("anna writes after unarchiving: %d", s)
	}
	// #team stays archived for her: the unarchive was for the DM only.
	if _, ok := e.listIDs(annaTok, "")[team]; ok {
		t.Fatal("unarchiving the DM brought #team back too")
	}
}

// TestAgentDMArchiveByAdmin: agents have no interface, so an admin closes an
// agent-to-agent DM for both agents at once; nobody else can.
func TestAgentDMArchiveByAdmin(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, a1Tok := e.createActor("agent", "bot-one", "")
	a2, a2Tok := e.createActor("agent", "bot-two", "")
	_, annaTok := e.createUser("anna", "Anna")
	dm := e.openDM(a1Tok, a2)
	humanDM := e.openDM(annaTok, e.meID(server.DevAdminToken))
	if _, s := e.send(a1Tok, dm, map[string]any{"body": "hello bot-two"}); s != http.StatusCreated {
		t.Fatalf("agent to agent before the archive: %d", s)
	}
	if items := e.inbox(a2Tok); len(items) == 0 {
		t.Fatal("bot-two must have the DM's item before the archive (the archive acks it)")
	}
	a1WS := e.dialWS(ctx, a1Tok)
	annaWS := e.dialWS(ctx, annaTok)

	// Only human admins, and only for a DM of agents.
	for name, tok := range map[string]string{"a member": annaTok, "an agent": a1Tok} {
		if s := e.do("POST", "/api/v1/agent-dms/"+dm+"/archive", tok, nil, nil); s != http.StatusForbidden {
			t.Fatalf("%s archiving an agent DM: %d", name, s)
		}
		if s := e.do("GET", "/api/v1/agent-dms", tok, nil, nil); s != http.StatusForbidden {
			t.Fatalf("%s listing agent DMs: %d", name, s)
		}
	}
	for name, id := range map[string]string{"a DM with people": humanDM, "a channel": e.generalID()} {
		if s := e.do("POST", "/api/v1/agent-dms/"+id+"/archive", server.DevAdminToken, nil, nil); s != http.StatusConflict {
			t.Fatalf("agent-DM archive of %s: %d", name, s)
		}
	}
	var list apispec.AgentDmList
	if s := e.do("GET", "/api/v1/agent-dms", server.DevAdminToken, nil, &list); s != http.StatusOK || len(list.Dms) != 1 ||
		list.Dms[0].ChannelId.String() != dm || list.Dms[0].ArchivedAt != nil || len(list.Dms[0].MemberIds) != 2 {
		t.Fatalf("agent DMs before: %d %+v", s, list)
	}

	var got apispec.AgentDm
	if s := e.do("POST", "/api/v1/agent-dms/"+dm+"/archive", server.DevAdminToken, nil, &got); s != http.StatusOK || got.ArchivedAt == nil {
		t.Fatalf("archive the agent DM: %d %+v", s, got)
	}
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	// Both agents at once: neither writes, by REST or MCP; both have it off their list.
	for name, tok := range map[string]string{"bot-one": a1Tok, "bot-two": a2Tok} {
		if s := e.do("POST", "/api/v1/channels/"+dm+"/messages", tok, map[string]any{"body": "x"}, nil); s != http.StatusConflict {
			t.Fatalf("%s writes into the archived agent DM: %d", name, s)
		}
		if _, ok := e.listIDs(tok, "")[dm]; ok {
			t.Fatalf("the agent DM is still on %s's list", name)
		}
		if v := e.channelView(tok, dm); v.MemberArchivedAt == nil {
			t.Fatalf("%s's view of the DM is not archived: %+v", name, v)
		}
	}
	sess, err := fakeagent.Connect(ctx, e.srv.URL+"/mcp", a1Tok, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "send", Arguments: map[string]any{"channel": "@bot-two", "text": "x"}})
	if err != nil || !res.IsError {
		t.Fatalf("MCP send into the archived agent DM: %v %+v", err, res)
	}
	// Its pending items are gone and nothing written there wakes them (an
	// admin can still post in any conversation).
	if _, s := e.send(server.DevAdminToken, dm, map[string]any{"body": "@bot-one @bot-two admin note"}); s != http.StatusCreated {
		t.Fatalf("admin note in the archived agent DM: %d", s)
	}
	for name, tok := range map[string]string{"bot-one": a1Tok, "bot-two": a2Tok} {
		if items := e.inbox(tok); len(items) != 0 {
			t.Fatalf("%s still has items from the archived agent DM: %+v", name, items)
		}
	}
	if s := e.do("GET", "/api/v1/agent-dms", server.DevAdminToken, nil, &list); s != http.StatusOK || list.Dms[0].ArchivedAt == nil {
		t.Fatalf("agent DMs after: %d %+v", s, list)
	}
	// The agents hear of it (their guards stop the work there); people in no way involved do not.
	e.send(server.DevAdminToken, humanDM, map[string]any{"body": "sentinel"})
	if err := e.app.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if seen := eventsUntil(t, ctx, a1WS, "conversation.archived"); len(seen) == 0 {
		t.Fatal("the agent did not hear of the archive")
	}
	if seen := eventsUntilBody(t, ctx, annaWS, "sentinel"); slices.Contains(seen, "conversation.archived") {
		t.Fatalf("an uninvolved member heard of the agent DM's archive: %v", seen)
	}

	// Symmetric: the admin reopens it for both.
	if s := e.do("POST", "/api/v1/agent-dms/"+dm+"/unarchive", annaTok, nil, nil); s != http.StatusForbidden {
		t.Fatalf("a member reopening the agent DM: %d", s)
	}
	var reopened apispec.AgentDm
	if s := e.do("POST", "/api/v1/agent-dms/"+dm+"/unarchive", server.DevAdminToken, nil, &reopened); s != http.StatusOK || reopened.ArchivedAt != nil {
		t.Fatalf("unarchive the agent DM: %d %+v", s, reopened)
	}
	for name, tok := range map[string]string{"bot-one": a1Tok, "bot-two": a2Tok} {
		if _, s := e.send(tok, dm, map[string]any{"body": "back from " + name}); s != http.StatusCreated {
			t.Fatalf("%s writes after the reopen: %d", name, s)
		}
	}
}

// eventsUntil reads event frames until one of eventType, returning the types seen.
func eventsUntil(t *testing.T, ctx context.Context, ws *websocket.Conn, eventType string) []string {
	t.Helper()
	var seen []string
	for {
		f := expectFrame(t, ctx, ws, "event")
		seen = append(seen, f.EventType)
		if f.EventType == eventType {
			return seen
		}
	}
}

// eventsUntilBody reads event frames until the message with body, returning the types seen.
func eventsUntilBody(t *testing.T, ctx context.Context, ws *websocket.Conn, body string) []string {
	t.Helper()
	var seen []string
	for _, f := range eventsUntilMessage(t, ctx, ws, body) {
		seen = append(seen, f.EventType)
	}
	return seen
}
