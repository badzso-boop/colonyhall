// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"net/http"
	"testing"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// listed reports whether the channel is in the caller's GET /channels.
func (e *env) listed(token, query, id string) bool {
	e.t.Helper()
	var l apispec.ChannelList
	if s := e.do("GET", "/api/v1/channels"+query, token, nil, &l); s != http.StatusOK {
		e.t.Fatalf("list channels%s: %d", query, s)
	}
	for _, ch := range l.Channels {
		if ch.Id.String() == id {
			return true
		}
	}
	return false
}

// Issue 131: an admin deletes a channel with a mark; it is archived, hidden
// from every list (archived=true too) but the admins' deleted list, and
// restorable.
func TestChannelDeleteAndRestore(t *testing.T) {
	e := newEnv(t)
	_, memberTok := e.createUser("anna", "Anna")
	general := e.generalID()
	e.send(server.DevAdminToken, general, map[string]any{"body": "@fake-agent please look"})

	for _, tok := range []string{memberTok, server.DevAgentToken} {
		if s := e.do("POST", "/api/v1/channels/"+general+"/delete", tok, nil, nil); s != http.StatusForbidden {
			t.Fatalf("non-admin delete: %d", s)
		}
	}
	if s := e.do("GET", "/api/v1/channels?deleted=true", memberTok, nil, nil); s != http.StatusForbidden {
		t.Fatalf("non-admin deleted list: %d", s)
	}
	var c apispec.Channel
	if s := e.do("POST", "/api/v1/channels/"+general+"/delete", server.DevAdminToken, nil, &c); s != http.StatusOK || c.DeletedAt == nil || c.ArchivedAt == nil {
		t.Fatalf("delete: %d %+v", s, c)
	}
	// Deleting archives: the agent's pending work is acked, nobody writes.
	if items := e.inbox(server.DevAgentToken); len(items) != 0 {
		t.Fatalf("delete must ack the channel's items: %+v", items)
	}
	if _, s := e.send(server.DevAdminToken, general, map[string]any{"body": "after"}); s != http.StatusConflict {
		t.Fatalf("send in a deleted channel: %d", s)
	}
	for _, tok := range []string{server.DevAdminToken, memberTok, server.DevAgentToken} {
		if e.listed(tok, "", general) || e.listed(tok, "?archived=true", general) {
			t.Fatal("a deleted channel leaves every list")
		}
	}
	if !e.listed(server.DevAdminToken, "?deleted=true", general) {
		t.Fatal("the admins' deleted list shows it")
	}
	// Deleting again is a no-op; a DM cannot be deleted.
	if s := e.do("POST", "/api/v1/channels/"+general+"/delete", server.DevAdminToken, nil, nil); s != http.StatusOK {
		t.Fatalf("second delete: %d", s)
	}
	var dm apispec.Channel
	e.do("POST", "/api/v1/dms", server.DevAdminToken, map[string]any{"actor_ids": []string{e.agentID()}}, &dm)
	if s := e.do("POST", "/api/v1/channels/"+dm.Id.String()+"/delete", server.DevAdminToken, nil, nil); s != http.StatusConflict {
		t.Fatalf("delete a DM: %d", s)
	}

	c = apispec.Channel{}
	if s := e.do("POST", "/api/v1/channels/"+general+"/restore", server.DevAdminToken, nil, &c); s != http.StatusOK || c.DeletedAt != nil || c.ArchivedAt == nil {
		t.Fatalf("restore (stays archived): %d %+v", s, c)
	}
	if e.listed(server.DevAdminToken, "?deleted=true", general) || !e.listed(server.DevAdminToken, "?archived=true", general) {
		t.Fatal("a restored channel is back as archived")
	}
}

// Issue 131: a person leaves a channel; an agent never leaves by itself.
func TestLeaveChannel(t *testing.T) {
	e := newEnv(t)
	annaID, annaTok := e.createUser("anna", "Anna")
	room := e.createChannel("room", annaID, e.agentID())

	if s := e.do("POST", "/api/v1/channels/"+room+"/leave", server.DevAgentToken, nil, nil); s != http.StatusForbidden {
		t.Fatalf("an agent leaving: %d", s)
	}
	if !e.listed(annaTok, "", room) {
		t.Fatal("anna is a member")
	}
	if s := e.do("POST", "/api/v1/channels/"+room+"/leave", annaTok, nil, nil); s != http.StatusNoContent {
		t.Fatalf("leave: %d", s)
	}
	if e.listed(annaTok, "", room) {
		t.Fatal("a channel left is gone from the list")
	}
	if s := e.do("POST", "/api/v1/channels/"+room+"/leave", annaTok, nil, nil); s != http.StatusNotFound {
		t.Fatalf("leave twice: %d", s)
	}
	notes := e.systemBodies(room)
	if len(notes) == 0 || notes[len(notes)-1] != "👋 @anna kilépett a csatornából" {
		t.Fatalf("leave note: %v", notes)
	}
	var dm apispec.Channel
	e.do("POST", "/api/v1/dms", server.DevAdminToken, map[string]any{"actor_ids": []string{e.agentID()}}, &dm)
	if s := e.do("POST", "/api/v1/channels/"+dm.Id.String()+"/leave", server.DevAdminToken, nil, nil); s != http.StatusConflict {
		t.Fatalf("leave a DM: %d", s)
	}
}

// Issue 131: closing a DM hides it for the closer only, until a new message
// or until they open it again; the agent can still write.
func TestCloseDM(t *testing.T) {
	e := newEnv(t)
	var dm apispec.Channel
	e.do("POST", "/api/v1/dms", server.DevAdminToken, map[string]any{"actor_ids": []string{e.agentID()}}, &dm)
	id := dm.Id.String()
	e.send(server.DevAdminToken, id, map[string]any{"body": "hi"})

	if s := e.do("POST", "/api/v1/channels/"+id+"/close", server.DevAgentToken, nil, nil); s != http.StatusForbidden {
		t.Fatalf("an agent closing: %d", s)
	}
	if s := e.do("POST", "/api/v1/channels/"+e.generalID()+"/close", server.DevAdminToken, nil, nil); s != http.StatusBadRequest {
		t.Fatalf("close a channel: %d", s)
	}
	if s := e.do("POST", "/api/v1/channels/"+id+"/close", server.DevAdminToken, nil, nil); s != http.StatusNoContent {
		t.Fatalf("close: %d", s)
	}
	if e.listed(server.DevAdminToken, "", id) {
		t.Fatal("a closed DM is hidden from its closer")
	}
	if !e.listed(server.DevAgentToken, "", id) {
		t.Fatal("the agent keeps the DM")
	}
	// The agent writes: the DM comes back.
	if _, s := e.send(server.DevAgentToken, id, map[string]any{"body": "still here"}); s != http.StatusCreated {
		t.Fatalf("agent writes in a closed DM: %d", s)
	}
	if !e.listed(server.DevAdminToken, "", id) {
		t.Fatal("a new message brings the DM back")
	}
	// Closed again, opening it again (POST /dms) brings it back too.
	e.do("POST", "/api/v1/channels/"+id+"/close", server.DevAdminToken, nil, nil)
	e.do("POST", "/api/v1/dms", server.DevAdminToken, map[string]any{"actor_ids": []string{e.agentID()}}, nil)
	if !e.listed(server.DevAdminToken, "", id) {
		t.Fatal("opening the DM brings it back")
	}
	e.do("POST", "/api/v1/channels/"+id+"/close", server.DevAdminToken, nil, nil)
	if s := e.do("POST", "/api/v1/channels/"+id+"/reopen", server.DevAdminToken, nil, nil); s != http.StatusNoContent || !e.listed(server.DevAdminToken, "", id) {
		t.Fatalf("reopen: %d", s)
	}
}
