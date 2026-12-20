// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package hosts

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Local stdio MCP relay (#106): same pattern as FsRelay. The server pushes
// mcp.request with a request ID over /ws/host; the guard fetches the request
// with its host token, calls its local stdio MCP server, and posts the answer.

const (
	OpMCPListTools = "tools/list"
	OpMCPCallTool  = "tools/call"
)

// DefaultMcpTimeout bounds one relayed local MCP request (matches workshop.CallTimeout).
const DefaultMcpTimeout = 60 * time.Second

// Relay errors.
var (
	ErrMcpTimeout = errors.New("the machine did not answer the MCP request in time")
	ErrMcpGone    = errors.New("the MCP request expired")
)

// HostMCPPusher wakes the guard of a host over /ws/host.
type HostMCPPusher interface {
	PushHostMCPRequest(hostID ids.ID, requestID string) bool
}

// McpToolInfo mirrors a discovered MCP tool returned by the guard.
type McpToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
	Risk        string          `json:"risk"`
}

// McpResult is the guard's answer to a relayed tools/list or tools/call request.
type McpResult struct {
	Tools   []McpToolInfo `json:"tools,omitempty"`
	Text    string        `json:"text,omitempty"`
	IsError bool          `json:"is_error,omitempty"`
	Error   string        `json:"error,omitempty"`
}

// McpPending is a pending stdio MCP request waiting for its guard.
type McpPending struct {
	ID          string
	HostID      ids.ID
	ConnectorID ids.ID
	Op          string
	Tool        string
	Args        json.RawMessage
	result      chan McpResult
}

// McpRelay relays local stdio MCP requests to guards. Safe for concurrent use.
type McpRelay struct {
	Hosts   *Service
	Pusher  HostMCPPusher
	Timeout time.Duration // DefaultMcpTimeout when zero

	mu      sync.Mutex
	pending map[string]*McpPending
	expired map[string]time.Time
}

// ListTools asks hostID's guard to list the tools of connectorID.
func (r *McpRelay) ListTools(ctx context.Context, workspaceID, hostID, connectorID ids.ID) ([]McpToolInfo, error) {
	res, err := r.roundTrip(ctx, workspaceID, hostID, connectorID, OpMCPListTools, "", nil)
	if err != nil {
		return nil, err
	}
	if res.Error != "" {
		return nil, errors.New(res.Error)
	}
	return res.Tools, nil
}

// CallTool asks hostID's guard to call a tool on connectorID.
func (r *McpRelay) CallTool(ctx context.Context, workspaceID, hostID, connectorID ids.ID, tool string, args json.RawMessage) (McpResult, error) {
	res, err := r.roundTrip(ctx, workspaceID, hostID, connectorID, OpMCPCallTool, tool, args)
	if err != nil {
		return McpResult{}, err
	}
	if res.Error != "" {
		return McpResult{}, errors.New(res.Error)
	}
	return res, nil
}

func (r *McpRelay) roundTrip(ctx context.Context, workspaceID, hostID, connectorID ids.ID, op, tool string, args json.RawMessage) (McpResult, error) {
	h, err := r.Hosts.hostIn(ctx, workspaceID, hostID)
	if err != nil || h.State != StateApproved {
		return McpResult{}, ErrHostOffline
	}
	p := &McpPending{
		ID:          r.Hosts.IDs.New().String(),
		HostID:      h.ID,
		ConnectorID: connectorID,
		Op:          op,
		Tool:        tool,
		Args:        append(json.RawMessage(nil), args...),
		result:      make(chan McpResult, 1),
	}
	r.mu.Lock()
	if r.pending == nil {
		r.pending = map[string]*McpPending{}
		r.expired = map[string]time.Time{}
	}
	r.pending[p.ID] = p
	r.mu.Unlock()

	if r.Pusher == nil || !r.Pusher.PushHostMCPRequest(h.ID, p.ID) {
		r.finish(p.ID)
		return McpResult{}, ErrHostOffline
	}

	timeout := r.Timeout
	if timeout <= 0 {
		timeout = DefaultMcpTimeout
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case res := <-p.result:
		return res, nil
	case <-t.C:
		r.finish(p.ID)
		return McpResult{}, ErrMcpTimeout
	case <-ctx.Done():
		r.finish(p.ID)
		return McpResult{}, ctx.Err()
	}
}

// Request returns a pending MCP request for host h; another host's is not found.
func (r *McpRelay) Request(h Host, id string) (McpPending, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.pending[id]
	if !ok || p.HostID != h.ID {
		return McpPending{}, db.ErrNotFound
	}
	return McpPending{
		ID:          p.ID,
		HostID:      p.HostID,
		ConnectorID: p.ConnectorID,
		Op:          p.Op,
		Tool:        p.Tool,
		Args:        append(json.RawMessage(nil), p.Args...),
	}, nil
}

// Deliver hands the guard's answer to the waiting caller.
func (r *McpRelay) Deliver(h Host, id string, res McpResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.pending[id]
	if !ok {
		if _, gone := r.expired[id]; gone {
			return ErrMcpGone
		}
		return db.ErrNotFound
	}
	if p.HostID != h.ID {
		return db.ErrNotFound
	}
	r.finishLocked(id)
	p.result <- res
	return nil
}

func (r *McpRelay) finish(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finishLocked(id)
}

func (r *McpRelay) finishLocked(id string) {
	if _, ok := r.pending[id]; !ok {
		return
	}
	delete(r.pending, id)
	now := r.Hosts.Clock.Now()
	r.expired[id] = now
	for k, at := range r.expired {
		if now.Sub(at) > 5*time.Minute {
			delete(r.expired, k)
		}
	}
}
