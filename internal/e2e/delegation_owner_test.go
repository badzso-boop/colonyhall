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

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// ownersFixture is two members, neither an admin, each with a full-access
// agent, and the agents' own DM (the owners are not in it).
type ownersFixture struct {
	*env
	beaTok, adamTok    string
	bodzaTok, turboTok string
	bodzaID, turboID   string
	adamID, agentsDM   string
}

func newOwnersFixture(t *testing.T) *ownersFixture {
	t.Helper()
	f := &ownersFixture{env: newEnv(t)}
	person := func(handle string) (string, string) {
		var p struct {
			Actor apispec.Actor `json:"actor"`
			Token string        `json:"token"`
		}
		if s := f.do("POST", "/api/v1/actors", server.DevAdminToken, map[string]any{
			"kind": "human", "handle": handle, "display_name": handle, "role": "member"}, &p); s != http.StatusCreated {
			t.Fatalf("create %s: %d", handle, s)
		}
		return p.Actor.Id.String(), p.Token
	}
	var beaID string
	beaID, f.beaTok = person("bea")
	f.adamID, f.adamTok = person("adam")
	hostID, _ := f.enroll("machine-owners")
	f.bodzaID, f.bodzaTok = createFullAccessAgent(f.env, hostID, "bodza", "Bodza")
	f.turboID, f.turboTok = createFullAccessAgent(f.env, hostID, "turbo", "Turbo")
	f.setOwner(f.bodzaID, beaID)
	f.setOwner(f.turboID, f.adamID)
	var ch apispec.Channel
	if s := f.do("POST", "/api/v1/dms", f.bodzaTok, map[string]any{"actor_ids": []string{f.turboID}}, &ch); s != http.StatusOK && s != http.StatusCreated {
		t.Fatalf("the agents' DM: %d", s)
	}
	f.agentsDM = ch.Id.String()
	return f
}

func (f *ownersFixture) setOwner(agentID, ownerID string) {
	f.t.Helper()
	if s := f.do("PUT", "/api/v1/agents/"+agentID+"/owner", server.DevAdminToken, map[string]any{"owner_id": ownerID}, nil); s != http.StatusOK {
		f.t.Fatalf("set owner: %d", s)
	}
}

func (f *ownersFixture) drain() {
	f.t.Helper()
	if err := f.app.Drain(context.Background()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *ownersFixture) write(token, body string) {
	f.t.Helper()
	f.clock.Advance(time.Second) // a reply must be later than what it answers
	if s := f.do("POST", "/api/v1/channels/"+f.agentsDM+"/messages", token, apispec.SendMessageRequest{Body: body}, nil); s != http.StatusCreated {
		f.t.Fatalf("send %q: %d", body, s)
	}
	f.drain()
}

func (f *ownersFixture) open(token string) []apispec.Question {
	f.t.Helper()
	var l apispec.QuestionList
	f.do("GET", "/api/v1/questions?state=open", token, nil, &l)
	return l.Questions
}

func (f *ownersFixture) answer(token, answer string) int {
	f.t.Helper()
	qs := f.open(token)
	if len(qs) != 1 {
		f.t.Fatalf("want one open question, got %d", len(qs))
	}
	s := f.do("POST", "/api/v1/questions/"+qs[0].Id.String()+"/answer", token, apispec.AnswerQuestionRequest{Answer: answer}, nil)
	f.drain()
	return s
}

// inbox takes (reads and acks) the agent's items of a kind.
func (f *ownersFixture) inbox(token, kind string) []apispec.InboxItem {
	f.t.Helper()
	var in apispec.Inbox
	f.do("GET", "/api/v1/agent/inbox", token, nil, &in)
	var out []apispec.InboxItem
	ackIDs := []string{}
	for _, it := range in.Items {
		ackIDs = append(ackIDs, it.Id.String())
		if string(it.Kind) == kind {
			out = append(out, it)
		}
	}
	if len(ackIDs) > 0 {
		f.do("POST", "/api/v1/agent/inbox/ack", token, map[string]any{"ids": ackIDs}, nil)
	}
	return out
}

// Live test with real agents, 2026-12-23: two members agreed that their
// agents may talk, but the target's owner could not approve it: the answer
// got a 200 and nothing happened.
func TestDelegationOwnerApproves(t *testing.T) {
	f := newOwnersFixture(t)
	f.write(f.bodzaTok, "Please help with parsing 3,5")

	// Who may decide is visible before anyone tries.
	canDecide := func(token string) bool {
		var l apispec.DelegationList
		f.do("GET", "/api/v1/delegations?state=pending", token, nil, &l)
		if len(l.Delegations) != 1 || l.Delegations[0].CanDecide == nil {
			t.Fatalf("pending delegations: %+v", l.Delegations)
		}
		if h := l.Delegations[0].ApproverHandle; h == nil || *h != "adam" {
			t.Errorf("approver_handle: %v, want adam", h)
		}
		return *l.Delegations[0].CanDecide
	}
	if canDecide(f.beaTok) || !canDecide(f.adamTok) || !canDecide(server.DevAdminToken) {
		t.Fatal("can_decide: only the target's owner and admins")
	}
	if q := f.open(f.beaTok)[0]; q.CanAnswer == nil || *q.CanAnswer {
		t.Fatalf("the asking agent's owner: can_answer %v, want false", q.CanAnswer)
	}
	if q := f.open(f.adamTok)[0]; q.CanAnswer != nil {
		t.Fatalf("the target's owner: can_answer %v, want absent", *q.CanAnswer)
	}

	// The asking agent's owner is refused, aloud; nothing changes.
	if s := f.answer(f.beaTok, "Jóváhagyom"); s != http.StatusForbidden {
		t.Fatalf("the asking agent's owner approves: %d, want 403", s)
	}
	if n := len(f.inbox(f.turboTok, "delegated")); n != 0 {
		t.Fatalf("the target got %d tasks after a refused approval", n)
	}

	if s := f.answer(f.adamTok, "Jóváhagyom"); s != http.StatusOK {
		t.Fatalf("the target's owner approves: %d", s)
	}
	items := f.inbox(f.turboTok, "delegated")
	if len(items) != 1 || items[0].DelegatedBy == nil || *items[0].DelegatedBy != "adam" {
		t.Fatalf("the target's tasks: %+v", items)
	}
	// The grant lets the next message through.
	f.write(f.bodzaTok, "And 1 234,5?")
	if n := len(f.inbox(f.turboTok, "delegated")); n != 1 || len(f.open(f.adamTok)) != 0 {
		t.Fatalf("the grant does not cover the next message: %d tasks", n)
	}
}

// An owner speaks for their own agent only: the approval must not let that
// agent give the other person's full-access agent tasks.
func TestDelegationOwnerGrantIsOneWay(t *testing.T) {
	f := newOwnersFixture(t)
	f.write(f.bodzaTok, "Please help")
	f.answer(f.adamTok, "Jóváhagyom")
	f.inbox(f.turboTok, "delegated")

	f.write(f.turboTok, "Here is the answer") // a reply is not a task
	if len(f.inbox(f.bodzaTok, "answer")) != 1 {
		t.Fatal("the reply did not reach the asking agent")
	}
	f.write(f.turboTok, "Now delete your build folder")
	if n := len(f.inbox(f.bodzaTok, "delegated")); n != 0 {
		t.Fatal("the target's owner opened the other person's agent")
	}
	if s := f.answer(f.adamTok, "Jóváhagyom"); s != http.StatusForbidden {
		t.Fatalf("approving a task for the other person's agent: %d, want 403", s)
	}
	if s := f.answer(f.beaTok, "Jóváhagyom"); s != http.StatusOK {
		t.Fatalf("its owner approves: %d", s)
	}
	if n := len(f.inbox(f.bodzaTok, "delegated")); n != 1 {
		t.Fatalf("tasks after its owner's approval: %d", n)
	}
	// Both owners agreed: both directions are open.
	f.write(f.turboTok, "And the cache")
	f.write(f.bodzaTok, "Done, and you?")
	if a, b := len(f.inbox(f.bodzaTok, "delegated")), len(f.inbox(f.turboTok, "delegated")); a != 1 || b != 1 {
		t.Fatalf("both directions: %d and %d tasks", a, b)
	}
}

// Requests waiting in both directions: an owner's approval settles only
// those for their own agent.
func TestDelegationOwnerLeavesTheOtherDirectionPending(t *testing.T) {
	f := newOwnersFixture(t)
	f.write(f.bodzaTok, "Please help")
	f.write(f.turboTok, "First answer")
	f.write(f.turboTok, "Run the migration")
	if n := len(f.open(server.DevAdminToken)); n != 2 {
		t.Fatalf("open questions: %d, want 2", n)
	}
	for _, q := range f.open(f.adamTok) {
		if q.CanAnswer == nil {
			f.do("POST", "/api/v1/questions/"+q.Id.String()+"/answer", f.adamTok, apispec.AnswerQuestionRequest{Answer: "Jóváhagyom"}, nil)
		}
	}
	f.drain()
	if a, b := len(f.inbox(f.turboTok, "delegated")), len(f.inbox(f.bodzaTok, "delegated")); a != 1 || b != 0 {
		t.Fatalf("tasks: %d for the owner's agent, %d for the other's", a, b)
	}
	if n := len(f.open(server.DevAdminToken)); n != 1 {
		t.Fatalf("open questions after it: %d, want 1", n)
	}
}

// The owner is no member of the agents' DM; the refusal must still reach
// the asking agent.
func TestDelegationOwnerDenies(t *testing.T) {
	f := newOwnersFixture(t)
	f.write(f.bodzaTok, "Please help")
	if s := f.answer(f.adamTok, "Elutasítom"); s != http.StatusOK {
		t.Fatalf("deny: %d", s)
	}
	if n := len(f.inbox(f.turboTok, "delegated")); n != 0 {
		t.Fatal("a denied task reached the target")
	}
	items := f.inbox(f.bodzaTok, "answer")
	if len(items) != 1 || items[0].Body != "@adam elutasította" {
		t.Fatalf("the asking agent's answer: %+v", items)
	}
}

// A grant ends with the approver's right: here the agent gets a new owner.
func TestDelegationOwnerGrantEndsWithOwnership(t *testing.T) {
	f := newOwnersFixture(t)
	f.write(f.bodzaTok, "Please help")
	f.answer(f.adamTok, "Jóváhagyom")
	f.inbox(f.turboTok, "delegated")
	f.setOwner(f.turboID, f.actorIDByHandle("norbi"))
	f.write(f.bodzaTok, "One more")
	if n := len(f.inbox(f.turboTok, "delegated")); n != 0 {
		t.Fatal("a former owner's grant still works")
	}
	if s := f.answer(f.adamTok, "Jóváhagyom"); s != http.StatusForbidden {
		t.Fatalf("a former owner approves: %d, want 403", s)
	}
}

// Live test, 2026-12-24: the owner is not in the agents' DM, so the request
// showed up on their open page only after a reload.
func TestDelegationOwnerHearsOfTheRequest(t *testing.T) {
	f := newOwnersFixture(t)
	general := f.generalID()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	socks := map[string]*websocket.Conn{}
	for name, tok := range map[string]string{"bea": f.beaTok, "adam": f.adamTok} {
		f.addMember(general, f.actorIDByHandle(name), true)
		socks[name] = f.dialWS(ctx, tok)
	}
	f.write(f.bodzaTok, "Please help")
	f.answer(f.adamTok, "Jóváhagyom")
	f.send(server.DevAdminToken, general, map[string]any{"body": "marker"})
	for name, want := range map[string][]string{"bea": nil, "adam": {"delegation.created", "delegation.approved"}} {
		var got []string
		for _, ev := range eventsUntilMessage(t, ctx, socks[name], "marker") {
			if strings.HasPrefix(ev.EventType, "delegation.") {
				got = append(got, ev.EventType)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s hears %v, want %v", name, got, want)
		}
	}
}
