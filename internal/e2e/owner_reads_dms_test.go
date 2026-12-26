// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
	"colonyhall/internal/fakeagent"
	"colonyhall/internal/server"
)

func (f *ownersFixture) listed(token, channelID string) *apispec.Channel {
	f.t.Helper()
	var l apispec.ChannelList
	if s := f.do("GET", "/api/v1/channels", token, nil, &l); s != http.StatusOK {
		f.t.Fatalf("channels: %d", s)
	}
	for i := range l.Channels {
		if l.Channels[i].Id.String() == channelID {
			return &l.Channels[i]
		}
	}
	return nil
}

func (f *ownersFixture) dm(token string, others ...string) string {
	f.t.Helper()
	var ch apispec.Channel
	if s := f.do("POST", "/api/v1/dms", token, map[string]any{"actor_ids": others}, &ch); s != http.StatusOK && s != http.StatusCreated {
		f.t.Fatalf("open DM: %d", s)
	}
	return ch.Id.String()
}

// Live test, 2026-12-24: two members let their agents talk, and neither
// could read what the agents said. An owner reads, and only reads.
func TestOwnerReadsTheirAgentsDM(t *testing.T) {
	f := newOwnersFixture(t)
	f.write(f.bodzaTok, "Please help with parsing 3,5")
	msg := f.getMessages(f.agentsDM)[0]
	msgID := msg.Id.String()
	_, strangerTok := f.createUser("stranger", "Stranger")
	base := "/api/v1/channels/" + f.agentsDM

	for name, tok := range map[string]string{"bea": f.beaTok, "adam": f.adamTok} {
		var l apispec.MessageList
		if s := f.do("GET", base+"/messages", tok, nil, &l); s != http.StatusOK || len(l.Messages) == 0 {
			t.Fatalf("%s reads: %d, %d messages", name, s, len(l.Messages))
		}
		if s := f.do("GET", "/api/v1/messages/"+msgID+"/thread", tok, nil, nil); s != http.StatusOK {
			t.Errorf("%s reads the thread: %d", name, s)
		}
		ch := f.listed(tok, f.agentsDM)
		if ch == nil {
			t.Fatalf("%s: the agents' DM is not listed", name)
		}
		if ch.IsMember || ch.Unread != 0 || ch.MemberIds == nil || len(*ch.MemberIds) != 2 {
			t.Errorf("%s: listed as %+v, want an observed DM with both agents", name, ch)
		}
		for what, call := range map[string]func() int{
			"writes": func() int {
				return f.do("POST", base+"/messages", tok, apispec.SendMessageRequest{Body: "hi"}, nil)
			},
			"replies": func() int {
				return f.do("POST", base+"/messages", tok, map[string]any{"body": "hi", "thread_root_id": msgID}, nil)
			},
			"reacts": func() int { return f.do("PUT", "/api/v1/messages/"+msgID+"/reactions/👍", tok, nil, nil) },
			"pins":   func() int { return f.do("PUT", "/api/v1/messages/"+msgID+"/pin", tok, nil, nil) },
			"compacts": func() int {
				return f.do("POST", base+"/compactions", tok, map[string]any{}, nil)
			},
			"uploads":    func() int { s, _ := uploadMultipart(t, f.env, f.agentsDM, "a.txt", []byte("x"), tok); return s },
			"marks read": func() int { return f.do("POST", base+"/read", tok, nil, nil) },
		} {
			if s := call(); s != http.StatusForbidden && s != http.StatusNotFound {
				t.Errorf("%s %s: %d, want a refusal", name, what, s)
			}
		}
	}
	if s := f.do("GET", base+"/messages", strangerTok, nil, nil); s != http.StatusForbidden {
		t.Errorf("a member who owns neither agent reads: %d, want 403", s)
	}
	if f.listed(strangerTok, f.agentsDM) != nil {
		t.Error("a member who owns neither agent has it listed")
	}
}

// A person's words to an agent stay between them: only DMs of agents alone
// are open to the owners.
func TestOwnerDoesNotReadPeoplesDMs(t *testing.T) {
	f := newOwnersFixture(t)
	admin := server.DevAdminToken
	single := f.dm(admin, f.bodzaID) // bodza is Bea's
	group := f.dm(admin, f.bodzaID, f.turboID)
	for name, id := range map[string]string{"a person's DM with the agent": single, "a group DM with a person": group} {
		if s := f.do("GET", "/api/v1/channels/"+id+"/messages", f.beaTok, nil, nil); s != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, s)
		}
		if f.listed(f.beaTok, id) != nil {
			t.Errorf("%s is listed", name)
		}
	}
}

// Reading follows the ownership, also on a page that is already open.
func TestOwnerReadingEndsWithOwnership(t *testing.T) {
	f := newOwnersFixture(t)
	general := f.generalID()
	f.addMember(general, f.adamID, true)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	sock := f.dialWS(ctx, f.adamTok)
	heard := func(marker string) int {
		t.Helper()
		f.send(server.DevAdminToken, general, map[string]any{"body": marker})
		n := 0
		for _, ev := range eventsUntilMessage(t, ctx, sock, marker) {
			var p struct {
				ChannelID string `json:"channel_id"`
			}
			_ = json.Unmarshal(ev.Data, &p)
			if ev.EventType == "message.created" && p.ChannelID == f.agentsDM {
				n++
			}
		}
		return n
	}
	f.write(f.bodzaTok, "Please help")
	if n := heard("one"); n == 0 {
		t.Fatal("the owner's open page does not hear the agents")
	}
	f.setOwner(f.turboID, f.actorIDByHandle("norbi"))
	f.write(f.bodzaTok, "One more")
	if n := heard("two"); n != 0 {
		t.Fatalf("a former owner still hears %d messages", n)
	}
	if s := f.do("GET", "/api/v1/channels/"+f.agentsDM+"/messages", f.adamTok, nil, nil); s != http.StatusForbidden {
		t.Fatalf("a former owner reads: %d, want 403", s)
	}
}

// askFrom sends to @turbo as Bodza does in a run for the conversation.
func (f *ownersFixture) askFrom(channelID, threadID, text string) {
	f.t.Helper()
	f.clock.Advance(time.Second)
	h := map[string]string{"X-Colonyhall-Channel": channelID}
	if threadID != "" {
		h["X-Colonyhall-Thread"] = threadID
	}
	s, err := fakeagent.Connect(f.t.Context(), f.srv.URL+"/mcp", f.bodzaTok, headerTripper{headers: h, base: http.DefaultTransport})
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	res, err := s.CallTool(f.t.Context(), &mcp.CallToolParams{Name: "send", Arguments: map[string]any{"channel": "@turbo", "text": text}})
	if err != nil || res.IsError {
		f.t.Fatalf("send: %v %+v", err, res)
	}
	f.drain()
}

// Live test, 2026-12-24: Bea asked her agent to ask Ádám's; the answer came
// and Bea never heard of it. The request left from a DM's main stream, which
// has no thread, and an answer item never said what it answers.
func TestAnswerGoesBackToTheConversationThatAsked(t *testing.T) {
	f := newOwnersFixture(t)
	beaDM := f.dm(f.beaTok, f.bodzaID)
	general := f.generalID()
	f.addMember(general, f.bodzaID, true)
	root, _ := f.send(server.DevAdminToken, general, map[string]any{"body": "@bodza ask turbo"})
	f.drain()

	for _, c := range []struct{ name, channel, thread string }{
		{"a DM's main stream", beaDM, ""},
		{"a channel thread", general, root.ID},
	} {
		t.Run(c.name, func(t *testing.T) {
			f.askFrom(c.channel, c.thread, "Please help with parsing 3,5")
			if len(f.open(f.adamTok)) == 1 {
				f.answer(f.adamTok, "Jóváhagyom")
			}
			f.inbox(f.turboTok, "delegated")
			f.write(f.turboTok, "Replace the comma")
			items := f.inbox(f.bodzaTok, "answer")
			if len(items) != 1 || items[0].ReplyOrigin == nil {
				t.Fatalf("the answer does not say where the request came from: %+v", items)
			}
			ro := items[0].ReplyOrigin
			thread := ""
			if ro.ThreadRootId != nil {
				thread = ro.ThreadRootId.String()
			}
			if ro.ChannelId.String() != c.channel || thread != c.thread {
				t.Fatalf("goes back to %s / %q, want %s / %q", ro.ChannelId, thread, c.channel, c.thread)
			}

			// The agent's report there links the answer, for those who may read it.
			body := map[string]any{"body": "Turbo says: replace the comma", "answers_message_id": items[0].ItemId}
			if c.thread != "" {
				body["thread_root_id"] = c.thread
			}
			f.send(f.bodzaTok, c.channel, body)
			if c.thread == "" {
				var l apispec.MessageList
				f.do("GET", "/api/v1/channels/"+beaDM+"/messages", f.beaTok, nil, &l)
				last := l.Messages[len(l.Messages)-1]
				if last.Answers == nil || last.Answers.ChannelId.String() != f.agentsDM {
					t.Fatalf("Bea's message has no link to the answer: %+v", last)
				}
			}
		})
	}
}

// "No" is an answer too.
func TestRefusalGoesBackToTheConversationThatAsked(t *testing.T) {
	f := newOwnersFixture(t)
	beaDM := f.dm(f.beaTok, f.bodzaID)
	f.askFrom(beaDM, "", "Please help")
	if s := f.answer(f.adamTok, "Elutasítom"); s != http.StatusOK {
		t.Fatalf("deny: %d", s)
	}
	items := f.inbox(f.bodzaTok, "answer")
	if len(items) != 1 || items[0].ReplyOrigin == nil || items[0].ReplyOrigin.ChannelId.String() != beaDM {
		t.Fatalf("the refusal does not go back to Bea: %+v", items)
	}
}

// An agent cannot name a DM it is not in, nor a channel without a thread.
func TestDMOriginIsChecked(t *testing.T) {
	f := newOwnersFixture(t)
	peoples := f.dm(f.beaTok, f.adamID)
	general := f.generalID()
	f.addMember(general, f.bodzaID, true)
	for _, origin := range []string{peoples, general} {
		f.askFrom(origin, "", "Please help")
		if len(f.open(f.adamTok)) == 1 {
			f.answer(f.adamTok, "Jóváhagyom")
		}
		f.write(f.turboTok, "Done")
		items := f.inbox(f.bodzaTok, "answer")
		if len(items) != 1 || items[0].ReplyOrigin != nil {
			t.Fatalf("origin %s was accepted: %+v", origin, items)
		}
	}
	if !slices.ContainsFunc(f.getMessages(f.agentsDM), func(m apispec.Message) bool { return m.Body == "Done" }) {
		t.Fatal("no answer in the agents' DM")
	}
}
