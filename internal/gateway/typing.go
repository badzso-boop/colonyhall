// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package gateway

import (
	"context"
	"encoding/json"
	"time"

	"github.com/coder/websocket"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

// typingThrottle is the shortest gap between two forwarded typing signals of
// one connection in one place; clients send about every 3 s while typing.
const typingThrottle = 2 * time.Second

// clientFrame is a frame a client sends after hello.
type clientFrame struct {
	Type         string `json:"type"`
	ChannelID    string `json:"channel_id"`
	ThreadRootID string `json:"thread_root_id"`
}

type typingPlace struct {
	channelID    ids.ID
	threadRootID ids.ID
}

// TypingFrame tells the viewers of a channel that a person is typing there.
// It is ephemeral (never in the event log); clients drop it after a few
// seconds unless it is repeated.
type TypingFrame struct {
	Type         string  `json:"type"`
	ActorID      string  `json:"actor_id"`
	ChannelID    string  `json:"channel_id"`
	ThreadRootID *string `json:"thread_root_id,omitempty"`
}

// readLoop reads the client's frames until the connection closes. Unknown
// and malformed frames are ignored.
func (c *connection) readLoop(ctx context.Context) {
	for {
		typ, data, err := c.ws.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		var f clientFrame
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		if f.Type == "typing" {
			c.typing(ctx, f)
		}
	}
}

// typing forwards a person's typing signal to the other viewers of the
// channel. Agents do not send it (their work shows as agent.activity).
func (c *connection) typing(ctx context.Context, f clientFrame) {
	if c.actor.Kind != identity.KindHuman {
		return
	}
	channelID, err := ids.Parse(f.ChannelID)
	if err != nil || channelID == ids.Nil {
		return
	}
	var threadRootID ids.ID
	if f.ThreadRootID != "" {
		if threadRootID, err = ids.Parse(f.ThreadRootID); err != nil {
			return
		}
	}
	place := typingPlace{channelID: channelID, threadRootID: threadRootID}
	now := c.g.now()
	if last, ok := c.lastTyping[place]; ok && now.Sub(last) < typingThrottle {
		return
	}
	if ok, err := c.visibleChannel(ctx, channelID); err != nil || !ok {
		return
	}
	if c.lastTyping == nil {
		c.lastTyping = make(map[typingPlace]time.Time)
	}
	c.lastTyping[place] = now

	frame := TypingFrame{Type: "user.typing", ActorID: c.actor.ID.String(), ChannelID: channelID.String()}
	if threadRootID != ids.Nil {
		tr := threadRootID.String()
		frame.ThreadRootID = &tr
	}
	c.g.mu.Lock()
	recipients := make([]*connection, 0, len(c.g.conns))
	for r := range c.g.conns {
		// The typist's own tabs and devices do not show their own typing.
		if r.actor.WorkspaceID == c.actor.WorkspaceID && r.actor.ID != c.actor.ID {
			recipients = append(recipients, r)
		}
	}
	c.g.mu.Unlock()
	for _, r := range recipients {
		if ok, err := r.visibleChannel(ctx, channelID); err == nil && ok {
			_ = r.writeJSON(ctx, frame)
		}
	}
}
