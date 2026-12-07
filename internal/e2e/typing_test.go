// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"colonyhall/internal/server"
)

// dialUI opens /ws/ui with a token and reads up to replay_done.
func (e *env) dialUI(ctx context.Context, token string) *websocket.Conn {
	e.t.Helper()
	ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/ws/ui", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	e.t.Cleanup(func() { _ = ws.CloseNow() })
	if err := wsjson.Write(ctx, ws, map[string]any{"type": "hello", "token": token}); err != nil {
		e.t.Fatal(err)
	}
	for {
		var f map[string]any
		if err := wsjson.Read(ctx, ws, &f); err != nil {
			e.t.Fatal(err)
		}
		if f["type"] == "replay_done" {
			return ws
		}
	}
}

// typingFrames pumps a connection's user.typing frames into a channel: a
// read that times out would close the connection, so one reader runs until
// the test ends.
func typingFrames(ctx context.Context, ws *websocket.Conn) <-chan map[string]any {
	out := make(chan map[string]any, 16)
	go func() {
		for {
			var f map[string]any
			if err := wsjson.Read(ctx, ws, &f); err != nil {
				return
			}
			if f["type"] == "user.typing" {
				out <- f
			}
		}
	}()
	return out
}

// nextFrame returns the next frame, or nil when none comes in time.
func nextFrame(frames <-chan map[string]any, wait time.Duration) map[string]any {
	select {
	case f := <-frames:
		return f
	case <-time.After(wait):
		return nil
	}
}

func TestHumanTypingReachesOtherViewers(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	general := e.generalID()
	annaID, annaTok := e.createUser("anna", "Anna")
	bellaID, bellaTok := e.createUser("bella", "Bella")
	e.addMember(general, annaID, true)
	e.addMember(general, bellaID, true)

	// A private channel only the admin and Anna can read.
	var priv struct{ ID string }
	if s := e.do("POST", "/api/v1/channels", server.DevAdminToken, map[string]any{"name": "anna-only", "kind": "private"}, &priv); s != http.StatusCreated {
		t.Fatalf("create private channel: %d", s)
	}
	e.addMember(priv.ID, annaID, true)

	anna := e.dialUI(ctx, annaTok)
	bella := e.dialUI(ctx, bellaTok)
	admin := e.dialUI(ctx, server.DevAdminToken)
	annaIn, bellaIn, adminIn := typingFrames(ctx, anna), typingFrames(ctx, bella), typingFrames(ctx, admin)

	// Anna types in a thread of #general: the admin and Bella see it, Anna does not.
	root := "0192f0c0-0000-7000-8000-000000000001"
	if err := wsjson.Write(ctx, anna, map[string]any{"type": "typing", "channel_id": general, "thread_root_id": root}); err != nil {
		t.Fatal(err)
	}
	for name, ws := range map[string]<-chan map[string]any{"admin": adminIn, "bella": bellaIn} {
		f := nextFrame(ws, 3*time.Second)
		if f == nil || f["actor_id"] != annaID || f["channel_id"] != general || f["thread_root_id"] != root {
			t.Fatalf("%s: want Anna's typing in the thread, got %v", name, f)
		}
	}
	if f := nextFrame(annaIn, 300*time.Millisecond); f != nil {
		t.Fatalf("the typist must not get their own signal: %v", f)
	}

	// A repeat within the throttle window is dropped.
	_ = wsjson.Write(ctx, anna, map[string]any{"type": "typing", "channel_id": general, "thread_root_id": root})
	if f := nextFrame(bellaIn, 300*time.Millisecond); f != nil {
		t.Fatalf("throttled repeat forwarded: %v", f)
	}

	// Typing in the private channel reaches the admin but not Bella.
	_ = wsjson.Write(ctx, anna, map[string]any{"type": "typing", "channel_id": priv.ID})
	if f := nextFrame(adminIn, 3*time.Second); f == nil || f["channel_id"] != priv.ID {
		t.Fatalf("admin: want typing in the private channel, got %v", f)
	}
	if f := nextFrame(bellaIn, 300*time.Millisecond); f != nil {
		t.Fatalf("a non-member must not see typing in a private channel: %v", f)
	}

	// Bella cannot announce typing in a channel she cannot read; garbage is ignored.
	_ = bella.Write(ctx, websocket.MessageText, []byte("not json"))
	_ = wsjson.Write(ctx, bella, map[string]any{"type": "typing", "channel_id": priv.ID})
	if f := nextFrame(adminIn, 300*time.Millisecond); f != nil {
		t.Fatalf("typing from a non-reader forwarded: %v", f)
	}

	// Agents do not send typing signals.
	agent := e.dialUI(ctx, server.DevAgentToken)
	_ = wsjson.Write(ctx, agent, map[string]any{"type": "typing", "channel_id": general})
	if f := nextFrame(adminIn, 300*time.Millisecond); f != nil {
		t.Fatalf("agent typing forwarded: %v", f)
	}
}
