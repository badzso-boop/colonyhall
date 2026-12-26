// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package gateway serves live events to browsers over WebSocket.
//
// Protocol (JSON text frames):
//
//	client → {"type":"hello","token":"…","last_seq":123}
//	server → {"type":"welcome","protocol":1,"head":456}
//	server → {"type":"event","seq":124,"event_type":"message.created",…}
//	server → {"type":"replay_done","seq":456}
//
// Every connection keeps its own cursor and reads events from the event log
// itself; the bus only wakes it up (Dendrite notifier pattern). The
// connections of a workspace read through a shared feed (feed.go), so one
// event costs about one query, not one per open socket. A client
// that reconnects with last_seq gets everything it missed, on any server
// instance. A connection that falls behind is closed; the client then
// reconnects and replays from its last sequence, so nothing is lost.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"colonyhall/internal/apispec"
	"colonyhall/internal/eventlog"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/activity"
	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/delegation"
	"colonyhall/internal/modules/delivery"
	"colonyhall/internal/modules/draft"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/saved"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Protocol is the WebSocket protocol version.
const Protocol = 1

const (
	helloTimeout = 10 * time.Second
	writeTimeout = 10 * time.Second
	readBatch    = 200
	// maxReplay bounds how far back a client may replay; older cursors must
	// reload state over REST.
	maxReplay = 5000
	// defaultRevalidate bounds how long a logged-out browser keeps its socket.
	defaultRevalidate = time.Minute
)

// Gateway accepts WebSocket connections.
type Gateway struct {
	Events       eventlog.Store
	Bus          bus.Bus
	Auth         identity.RequestAuthenticator
	Conversation conversation.Reader
	Directory    identity.Directory
	Clock        clock.Clock
	Logger       *slog.Logger
	// OriginPatterns allows cross-origin browsers (e.g. a Vite dev server).
	OriginPatterns []string

	revalidate atomic.Int64
	// feedSize overrides how many recent events a workspace feed keeps
	// (tests); 0 means feedSize.
	feedSize int

	mu         sync.Mutex
	conns      map[*connection]struct{}
	feeds      map[ids.ID]*feed
	activities map[activityKey]time.Time
	progress   map[progressKey]*runProgress
}

// ConnectionCounts counts the open WebSocket connections of people and agents.
func (g *Gateway) ConnectionCounts() (humans, agents int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for c := range g.conns {
		if c.actor.Kind == identity.KindHuman {
			humans++
		} else {
			agents++
		}
	}
	return humans, agents
}

// CloseWorkspace closes every connection of a workspace (round 51: the
// operator suspended it); the tenant layer refuses the reconnect. It
// returns how many it closed.
func (g *Gateway) CloseWorkspace(workspaceID ids.ID) int {
	g.mu.Lock()
	var list []*connection
	for c := range g.conns {
		if c.actor.WorkspaceID == workspaceID {
			list = append(list, c)
		}
	}
	g.mu.Unlock()
	for _, c := range list {
		go func() { _ = c.ws.Close(websocket.StatusPolicyViolation, "workspace suspended") }()
	}
	return len(list)
}

// SetRevalidateEvery changes how often people's connections are re-checked.
func (g *Gateway) SetRevalidateEvery(d time.Duration) { g.revalidate.Store(int64(d)) }

func (g *Gateway) revalidateEvery() time.Duration {
	if d := g.revalidate.Load(); d > 0 {
		return time.Duration(d)
	}
	return defaultRevalidate
}

type activityKey struct {
	agentID      ids.ID
	channelID    ids.ID
	threadRootID ids.ID
}

// progressKey scopes a run to its workspace and agent: run keys come from
// the guards, so one agent must not be able to add steps to another's run.
type progressKey struct {
	workspaceID ids.ID
	agentID     ids.ID
	runKey      string
}

type runProgress struct {
	AgentID ids.ID
	// Agent is the reporting agent as it authenticated; its steps go only
	// to the people who may see it (its owner and admins, round 38).
	Agent        identity.Actor
	ChannelID    ids.ID
	ThreadRootID ids.ID
	RunKey       string
	Steps        []apispec.AgentStep
	Done         bool
	DoneAt       time.Time
	UpdatedAt    time.Time
}

// ActivityFrame is pushed to WebSocket clients when an agent begins or finishes work.
type ActivityFrame struct {
	Type         string  `json:"type"`
	AgentID      string  `json:"agent_id"`
	ChannelID    string  `json:"channel_id"`
	ThreadRootID *string `json:"thread_root_id,omitempty"`
	State        string  `json:"state"`
}

// ProgressFrame is pushed to WebSocket clients when an agent reports progress steps.
type ProgressFrame struct {
	Type         string              `json:"type"`
	AgentID      string              `json:"agent_id"`
	ChannelID    string              `json:"channel_id"`
	ThreadRootID *string             `json:"thread_root_id,omitempty"`
	RunKey       string              `json:"run_key"`
	Steps        []apispec.AgentStep `json:"steps"`
	Done         bool                `json:"done"`
}

// FsRequestFrame is pushed to WebSocket clients when a filesystem request arrives for an agent.
type FsRequestFrame struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id"`
}

type hello struct {
	Type    string `json:"type"`
	Token   string `json:"token"`
	LastSeq *int64 `json:"last_seq"`
}

type outEvent struct {
	Type      string          `json:"type"`
	Seq       int64           `json:"seq"`
	EventType string          `json:"event_type"`
	ChannelID string          `json:"channel_id,omitempty"`
	ActorID   string          `json:"actor_id"`
	At        time.Time       `json:"at"`
	Data      json.RawMessage `json:"data"`
}

func (g *Gateway) now() time.Time {
	if g.Clock != nil {
		return g.Clock.Now()
	}
	return time.Now()
}

// register adds the connection and attaches it to its workspace's feed.
func (g *Gateway) register(c *connection) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.conns == nil {
		g.conns = make(map[*connection]struct{})
	}
	if g.feeds == nil {
		g.feeds = make(map[ids.ID]*feed)
	}
	f := g.feeds[c.actor.WorkspaceID]
	if f == nil {
		f = newFeed(g.Events, c.actor.WorkspaceID, g.feedSize, readBatch)
		g.feeds[c.actor.WorkspaceID] = f
	}
	f.refs++
	c.feed = f
	g.conns[c] = struct{}{}
}

// unregister removes the connection; the last one of a workspace releases
// the workspace's feed and its buffer.
func (g *Gateway) unregister(c *connection) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.conns[c]; !ok {
		return
	}
	delete(g.conns, c)
	if f := c.feed; f != nil {
		f.refs--
		if f.refs == 0 && g.feeds[c.actor.WorkspaceID] == f {
			delete(g.feeds, c.actor.WorkspaceID)
		}
	}
}

// IsWorking reports whether the agent currently has an active, unexpired working activity.
func (g *Gateway) IsWorking(agentID ids.ID) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for k, exp := range g.activities {
		if exp.Before(now) {
			delete(g.activities, k)
			continue
		}
		if k.agentID == agentID {
			return true
		}
	}
	return false
}

// ReportActivity updates the in-memory activity state for an agent and pushes
// an ephemeral WebSocket frame to viewers who can read that channel.
func (g *Gateway) ReportActivity(ctx context.Context, actor identity.Actor, channelID, threadRootID ids.ID, state string) error {
	if actor.Kind != identity.KindAgent {
		return identity.ErrForbidden
	}
	if actor.Halted {
		return identity.ErrHalted
	}
	if state != "working" && state != "idle" {
		return &httpx.BadRequest{Detail: "state must be working or idle"}
	}
	if channelID == ids.Nil {
		return &httpx.BadRequest{Detail: "channel_id is required"}
	}
	canRead, err := g.Conversation.CanRead(ctx, actor, channelID)
	if err != nil {
		return err
	}
	if !canRead {
		return identity.ErrForbidden
	}

	now := g.now()
	key := activityKey{agentID: actor.ID, channelID: channelID, threadRootID: threadRootID}
	g.mu.Lock()
	if g.activities == nil {
		g.activities = make(map[activityKey]time.Time)
	}
	if state == "working" {
		g.activities[key] = now.Add(60 * time.Second)
	} else {
		delete(g.activities, key)
	}
	recipients := make([]*connection, 0, len(g.conns))
	for c := range g.conns {
		if c.actor.WorkspaceID == actor.WorkspaceID {
			recipients = append(recipients, c)
		}
	}
	g.mu.Unlock()

	frame := ActivityFrame{
		Type:      "agent.activity",
		AgentID:   actor.ID.String(),
		ChannelID: channelID.String(),
		State:     state,
	}
	if threadRootID != ids.Nil {
		tr := threadRootID.String()
		frame.ThreadRootID = &tr
	}

	for _, c := range recipients {
		visible, err := c.visibleChannel(ctx, channelID)
		if err == nil && visible {
			_ = c.writeJSON(ctx, frame)
		}
	}
	return nil
}

// PushFsRequest delivers an ephemeral fs.request frame only to the open connections of the given agent.
func (g *Gateway) PushFsRequest(agentID ids.ID, requestID string) bool {
	g.mu.Lock()
	var recipients []*connection
	for c := range g.conns {
		if c.actor.Kind == identity.KindAgent && c.actor.ID == agentID {
			recipients = append(recipients, c)
		}
	}
	g.mu.Unlock()

	if len(recipients) == 0 {
		return false
	}

	frame := FsRequestFrame{
		Type:      "fs.request",
		RequestID: requestID,
	}
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()

	pushed := false
	for _, c := range recipients {
		if err := c.writeJSON(ctx, frame); err == nil {
			pushed = true
		}
	}
	return pushed
}

// IsAgentWorking returns whether the agent is currently working in any channel.
func (g *Gateway) IsAgentWorking(agentID ids.ID) bool {
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, exp := range g.activities {
		if exp.Before(now) {
			delete(g.activities, k)
			continue
		}
		if k.agentID == agentID {
			return true
		}
	}
	return false
}

func (g *Gateway) pruneProgressLocked(now time.Time) {
	for k, rp := range g.progress {
		if rp.Done && now.Sub(rp.DoneAt) >= 2*time.Minute {
			delete(g.progress, k)
			continue
		}
		if now.Sub(rp.UpdatedAt) >= 15*time.Minute {
			delete(g.progress, k)
			continue
		}
	}
}

// ReportProgress updates the in-memory progress for a run and pushes an ephemeral
// agent.progress WebSocket frame to viewers who can read that channel.
func (g *Gateway) ReportProgress(ctx context.Context, actor identity.Actor, in apispec.AgentProgressRequest) error {
	if actor.Kind != identity.KindAgent {
		return identity.ErrForbidden
	}
	if actor.Halted {
		return identity.ErrHalted
	}
	if in.ChannelId == uuid.Nil {
		return &httpx.BadRequest{Detail: "channel_id is required"}
	}
	if in.RunKey == "" {
		return &httpx.BadRequest{Detail: "run_key is required"}
	}
	canRead, err := g.Conversation.CanRead(ctx, actor, ids.ID(in.ChannelId))
	if err != nil {
		return err
	}
	if !canRead {
		return identity.ErrForbidden
	}

	now := g.now()
	g.mu.Lock()
	if g.progress == nil {
		g.progress = make(map[progressKey]*runProgress)
	}
	g.pruneProgressLocked(now)

	var trID ids.ID
	if in.ThreadRootId != nil {
		trID = ids.ID(*in.ThreadRootId)
	}

	key := progressKey{workspaceID: actor.WorkspaceID, agentID: actor.ID, runKey: in.RunKey}
	rp, ok := g.progress[key]
	if ok && rp.ChannelID != ids.ID(in.ChannelId) {
		g.mu.Unlock()
		return &httpx.BadRequest{Detail: "run_key belongs to another channel"}
	}
	if !ok {
		rp = &runProgress{
			AgentID:      actor.ID,
			Agent:        actor,
			ChannelID:    ids.ID(in.ChannelId),
			ThreadRootID: trID,
			RunKey:       in.RunKey,
			UpdatedAt:    now,
		}
		g.progress[key] = rp
	}
	rp.Steps = append(rp.Steps, in.Steps...)
	if len(rp.Steps) > 200 {
		rp.Steps = rp.Steps[:200]
	}
	rp.UpdatedAt = now
	isDone := in.Done != nil && *in.Done
	if isDone {
		rp.Done = true
		rp.DoneAt = now
	}

	recipients := make([]*connection, 0, len(g.conns))
	for c := range g.conns {
		if c.actor.WorkspaceID == actor.WorkspaceID {
			recipients = append(recipients, c)
		}
	}
	g.mu.Unlock()

	frame := ProgressFrame{
		Type:      "agent.progress",
		AgentID:   actor.ID.String(),
		ChannelID: in.ChannelId.String(),
		RunKey:    in.RunKey,
		Steps:     in.Steps,
		Done:      isDone,
	}
	if in.ThreadRootId != nil && *in.ThreadRootId != uuid.Nil {
		tr := in.ThreadRootId.String()
		frame.ThreadRootID = &tr
	}

	for _, c := range recipients {
		// Steps are for humans only: other agents' guards never get them,
		// and another person's agent's steps stay its owner's (round 38).
		if c.actor.Kind != identity.KindHuman || !c.actor.SeesAgent(actor) {
			continue
		}
		visible, err := c.visibleChannel(ctx, ids.ID(in.ChannelId))
		if err == nil && visible {
			_ = c.writeJSON(ctx, frame)
		}
	}
	return nil
}

// ChannelProgress returns active runs with their steps in the channel for humans who can read it.
func (g *Gateway) ChannelProgress(ctx context.Context, actor identity.Actor, channelID ids.ID) ([]apispec.ActiveRunProgress, error) {
	if actor.Kind != identity.KindHuman {
		return nil, identity.ErrForbidden
	}
	canRead, err := g.Conversation.CanRead(ctx, actor, channelID)
	if err != nil {
		return nil, err
	}
	if !canRead {
		return nil, identity.ErrForbidden
	}

	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneProgressLocked(now)

	out := make([]apispec.ActiveRunProgress, 0)
	for _, rp := range g.progress {
		if rp.ChannelID == channelID && actor.SeesAgent(rp.Agent) {
			var tr *openapi_types.UUID
			if rp.ThreadRootID != ids.Nil {
				u := openapi_types.UUID(rp.ThreadRootID)
				tr = &u
			}
			done := rp.Done
			stepsCopy := make([]apispec.AgentStep, len(rp.Steps))
			copy(stepsCopy, rp.Steps)
			out = append(out, apispec.ActiveRunProgress{
				AgentId:      openapi_types.UUID(rp.AgentID),
				ChannelId:    openapi_types.UUID(rp.ChannelID),
				ThreadRootId: tr,
				RunKey:       rp.RunKey,
				Steps:        stepsCopy,
				Done:         &done,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].RunKey < out[j].RunKey
	})
	return out, nil
}

// ServeHTTP upgrades the request and runs the connection until it closes.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Browsers authenticate with the session cookie sent on the upgrade
	// request (the origin check below blocks cross-site use of it); agents
	// and scripts send a token in the hello frame instead.
	var cookie string
	if c, err := r.Cookie(httpx.SessionCookieName(r)); err == nil {
		cookie = c.Value
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: g.OriginPatterns})
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	ctx := r.Context()

	helloCtx, cancel := context.WithTimeout(ctx, helloTimeout)
	var h hello
	err = wsjson.Read(helloCtx, c, &h)
	cancel()
	if err != nil || h.Type != "hello" {
		_ = c.Close(websocket.StatusPolicyViolation, "expected hello")
		return
	}
	// Read before authenticating and start from it: an access change in between
	// is replayed, so it closes once too often, never too rarely.
	head, err := g.Events.Head(ctx)
	if err != nil {
		_ = c.Close(websocket.StatusInternalError, "unavailable")
		return
	}
	reauth := func(ctx context.Context) (identity.Actor, error) {
		if h.Token != "" {
			return g.Auth.Authenticate(ctx, h.Token)
		}
		a, _, err := g.Auth.AuthenticateSession(ctx, cookie)
		return a, err
	}
	actor, err := reauth(ctx)
	if err != nil {
		_ = c.Close(websocket.StatusPolicyViolation, "unauthorized")
		return
	}
	ctx = db.WithWorkspace(ctx, actor.WorkspaceID)

	signals, unsubscribe := g.Bus.Subscribe()
	defer unsubscribe()

	cursor := head
	if h.LastSeq != nil {
		cursor = *h.LastSeq
		if head-cursor > maxReplay || cursor > head {
			if err := g.writeRaw(ctx, c, map[string]any{"type": "resync_required", "head": head}); err != nil {
				return
			}
			cursor = head
		}
	}
	if err := g.writeRaw(ctx, c, map[string]any{"type": "welcome", "protocol": Protocol, "head": head}); err != nil {
		return
	}

	conn := &connection{g: g, ws: c, actor: actor, cursor: cursor, authSeq: head, reauth: reauth, canRead: map[ids.ID]bool{}}
	g.register(conn)
	defer g.unregister(conn)

	if err := conn.catchUp(ctx); err != nil {
		return
	}
	if err := conn.writeJSON(ctx, map[string]any{"type": "replay_done", "seq": conn.cursor}); err != nil {
		return
	}

	// The client sends only ephemeral signals (typing); the read loop also
	// notices the client closing, which ends the connection.
	ctx, stopRead := context.WithCancel(ctx)
	defer stopRead()
	go func() {
		defer stopRead()
		conn.readLoop(ctx)
	}()
	// Logouts and expiries leave no event, and agents' short-lived tokens are
	// rotated by the guard, so only people's connections are re-checked.
	var recheck <-chan time.Time
	if actor.Kind == identity.KindHuman {
		ticker := time.NewTicker(g.revalidateEvery())
		defer ticker.Stop()
		recheck = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-recheck:
			if !conn.stillValid(ctx) {
				return
			}
		case <-signals:
			if err := conn.catchUp(ctx); err != nil {
				if !errors.Is(err, context.Canceled) {
					g.logger().Debug("websocket closed", "actor", actor.Handle, "err", err)
				}
				return
			}
		}
	}
}

func (g *Gateway) writeRaw(ctx context.Context, c *websocket.Conn, v any) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return wsjson.Write(ctx, c, v)
}

func (g *Gateway) logger() *slog.Logger {
	if g.Logger != nil {
		return g.Logger
	}
	return slog.Default()
}

type connection struct {
	g      *Gateway
	ws     *websocket.Conn
	feed   *feed
	actor  identity.Actor
	cursor int64
	// authSeq is the log head when the actor was authenticated.
	authSeq int64
	// reauth checks the connection's credentials again.
	reauth func(context.Context) (identity.Actor, error)

	writeMu sync.Mutex
	mu      sync.Mutex
	canRead map[ids.ID]bool
	// lastTyping throttles the typing signals per place (read loop only).
	lastTyping map[typingPlace]time.Time
}

func (c *connection) writeJSON(ctx context.Context, v any) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return wsjson.Write(ctx, c.ws, v)
}

// catchUp sends every visible event after the cursor. It runs right after
// a wake-up, so the ticket it observes tells the feed which reads are recent
// enough to have seen the events that woke it.
func (c *connection) catchUp(ctx context.Context) error {
	return c.replay(ctx, c.feed.observe(), c.writeJSON)
}

// replay sends every visible event after the cursor through send. The
// events come from the shared feed and must not be modified.
func (c *connection) replay(ctx context.Context, obs uint64, send func(context.Context, any) error) error {
	for {
		events, next, err := c.feed.since(ctx, c.cursor, obs)
		if err != nil {
			return err
		}
		before := c.cursor
		for _, e := range events {
			if c.accessChanged(ctx, e) {
				return errAccessChanged
			}
			visible, err := c.visible(ctx, e)
			if err != nil {
				return err
			}
			if visible {
				out := outEvent{Type: "event", Seq: e.Seq, EventType: e.Type, ActorID: e.ActorID.String(), At: e.At, Data: e.Payload}
				if e.ChannelID != ids.Nil {
					out.ChannelID = e.ChannelID.String()
				}
				if err := send(ctx, out); err != nil {
					return err
				}
			}
			c.cursor = e.Seq
		}
		c.cursor = max(c.cursor, next)
		if c.cursor == before {
			return nil
		}
	}
}

// errAccessChanged ends a connection whose actor was authorised differently:
// the client reconnects, and authenticates with the current role or not at all.
var errAccessChanged = errors.New("gateway: the actor's access changed")

// stillValid authenticates the connection's credentials again; an error closes
// it, because the client can always reconnect.
func (c *connection) stillValid(ctx context.Context) bool {
	a, err := c.reauth(ctx)
	return err == nil && a.Role == c.actor.Role
}

// accessChanged tells whether the event, newer than the authentication, makes
// the connection's actor (with its role and read cache) out of date.
func (c *connection) accessChanged(ctx context.Context, e eventlog.Event) bool {
	if e.Seq <= c.authSeq {
		return false
	}
	if e.Type == identity.EventTokenRevoked {
		// The actor may hold other tokens: only this connection's own one counts.
		var p identity.TokenEvent
		if json.Unmarshal(e.Payload, &p) != nil {
			return true
		}
		return p.ActorID == c.actor.ID.String() && !c.stillValid(ctx)
	}
	if e.AggregateID != c.actor.ID {
		return false
	}
	switch e.Type {
	case identity.EventActorRoleChanged, identity.EventPasswordReset, identity.EventActorArchived:
		return true
	case identity.EventActorStateChanged:
		var p identity.StateChanged
		return json.Unmarshal(e.Payload, &p) != nil || p.State == identity.StateStopped
	}
	return false
}

// visibleChannel decides whether the connection actor may read the channel.
func (c *connection) visibleChannel(ctx context.Context, channelID ids.ID) (bool, error) {
	if c.actor.IsAdmin() {
		return true, nil
	}
	c.mu.Lock()
	ok, cached := c.canRead[channelID]
	c.mu.Unlock()
	if cached {
		return ok, nil
	}
	ok, err := c.g.Conversation.CanRead(ctx, c.actor, channelID)
	if err != nil {
		return false, err
	}
	c.mu.Lock()
	c.canRead[channelID] = ok
	c.mu.Unlock()
	return ok, nil
}

// personalEvents reach only the actor that caused them (their other tabs and
// devices), never anyone else, admins included.
var personalEvents = map[string]bool{
	conversation.EventMuteChanged: true,
	conversation.EventDMClosed:    true,
	draft.EventChanged:            true,
	saved.EventChanged:            true,
	saved.EventReminded:           true,
	activity.EventCreated:         true,
	activity.EventRead:            true,
	// Round 51b: a break-glass read is for the audit, not a live stream
	// (its actor, the operator's, has no socket).
	identity.EventBreakGlassRead: true,
}

// visible decides whether the actor may see an event.
func (c *connection) visible(ctx context.Context, e eventlog.Event) (bool, error) {
	if e.WorkspaceID != c.actor.WorkspaceID {
		return false, nil
	}
	if personalEvents[e.Type] {
		// The viewer's own state (a mute, a draft): theirs alone, even
		// for admins.
		return e.ActorID == c.actor.ID, nil
	}
	if c.actor.IsAdmin() {
		return true, nil
	}
	if e.Type == delivery.EventItemCreated {
		// An inbox signal is for its recipient alone.
		var p delivery.ItemCreated
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return false, nil
		}
		return p.RecipientID == c.actor.ID.String(), nil
	}
	if e.Type == conversation.EventMemberRemoved {
		// The removed member hears of it even though it can no longer read
		// the channel: its guard stops the work it runs there.
		var p conversation.MemberRemoved
		if json.Unmarshal(e.Payload, &p) == nil && p.ActorID == c.actor.ID.String() {
			c.mu.Lock()
			delete(c.canRead, e.ChannelID)
			c.mu.Unlock()
			return true, nil
		}
	}
	if strings.HasPrefix(e.Type, "delegation.") && c.actor.Kind == identity.KindHuman {
		// The target agent's owner may decide a delegation, usually without
		// being in the agents' DM: this is how their open page hears of it.
		var p delegation.EventPayload
		if json.Unmarshal(e.Payload, &p) != nil {
			return false, nil
		}
		id, err := ids.Parse(p.ToAgentID)
		if err != nil {
			return false, nil // a grant event: admins only
		}
		target, err := c.g.Directory.ActorByID(ctx, id)
		if errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		return err == nil && c.actor.SeesAgent(target), err
	}
	if e.Type == identity.EventAgentOwnerChanged {
		// Owners read their agents' DMs: ask again for every channel.
		c.mu.Lock()
		clear(c.canRead)
		c.mu.Unlock()
		return false, nil
	}
	if e.ChannelID == ids.Nil {
		// Workspace-wide announcements (e.g. the emergency stop) and test
		// runs (any member may read them, docs/27 §10.5; a guard wakes on
		// testrun.requested) reach everyone; other channel-less events are
		// admin-only.
		return strings.HasPrefix(e.Type, "workspace.") || strings.HasPrefix(e.Type, "testrun."), nil
	}
	// A membership change for this actor invalidates the cached answer.
	if e.Type == conversation.EventMemberAdded || e.Type == conversation.EventMemberRemoved {
		c.mu.Lock()
		delete(c.canRead, e.ChannelID)
		c.mu.Unlock()
	}
	return c.visibleChannel(ctx, e.ChannelID)
}
