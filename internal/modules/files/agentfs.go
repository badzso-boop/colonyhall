// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package files

import (
	"context"
	"regexp"
	"slices"
	"time"

	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

func (s *Service) fsRelay() *FsRelay {
	if s.FsRelay == nil {
		s.FsRelay = NewFsRelay()
	}
	return s.FsRelay
}

// terminalName is a terminal's name as the guard creates it.
var terminalName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// RequestAgentFs relays an ephemeral filesystem request to the agent's guard and waits up to 15s.
func (s *Service) RequestAgentFs(ctx context.Context, by identity.Actor, agentID ids.ID, channelID ids.ID, op, root, path, query, name string, lines int) (any, error) {
	if by.Kind != identity.KindHuman {
		return nil, ErrForbidden
	}
	switch op {
	case "list", "search", "git_status", "term_list", "term_output", "term_kill":
	default:
		return nil, &httpx.BadRequest{Detail: "invalid op"}
	}
	if op == "term_kill" && !by.IsAdmin() {
		return nil, ErrForbidden
	}
	// The guard checks it too; a name like "../other-agent/build" must not
	// even leave the server (round 40).
	if (op == "term_output" || op == "term_kill") && !terminalName.MatchString(name) {
		return nil, &httpx.BadRequest{Detail: "invalid terminal name"}
	}
	if s.Actors == nil {
		return nil, ErrNotFound
	}
	targetAgent, err := s.Actors.ActorByID(ctx, agentID)
	if err != nil {
		return nil, err
	}
	if targetAgent.WorkspaceID != by.WorkspaceID || targetAgent.Kind != identity.KindAgent {
		return nil, ErrNotFound
	}
	canRead, err := s.Conversation.CanRead(ctx, by, channelID)
	if err != nil {
		return nil, err
	}
	if !canRead {
		return nil, ErrForbidden
	}
	members, err := s.Conversation.MemberIDs(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(members, agentID) {
		return nil, ErrForbidden
	}
	// Another person's agent's folders and terminals are not found (round 38).
	if !by.SeesAgent(targetAgent) {
		return nil, ErrNotFound
	}
	if s.Hosts == nil {
		return nil, ErrAgentNotAssigned
	}
	if _, err := s.Hosts.Assignment(ctx, agentID); err != nil {
		return nil, ErrAgentNotAssigned
	}

	killedBy := ""
	if op == "term_kill" {
		killedBy = "@" + by.Handle
	}

	// Audit request (who, which agent, op, path — never file names from answer, never content)
	if s.Logger != nil {
		if op == "term_kill" {
			s.Logger.Info("audit: term kill", "actor_id", by.ID, "actor_handle", by.Handle, "agent_id", agentID, "name", name, "killed_by", killedBy)
		} else {
			s.Logger.Info("audit: fs request", "actor_id", by.ID, "agent_id", agentID, "op", op, "path", path)
		}
	}

	reqID := s.IDs.New().String()
	relay := s.fsRelay()
	now := s.Clock.Now()
	pending := relay.Register(reqID, agentID, op, root, path, query, name, lines, killedBy, now)

	if s.FsPusher != nil {
		s.FsPusher.PushFsRequest(agentID, reqID)
	}

	timeout := s.FsTimeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	select {
	case res := <-pending.ResultCh:
		if res.Err != nil {
			return nil, res.Err
		}
		return res.Payload, nil
	case <-time.After(timeout):
		relay.Timeout(reqID)
		return nil, ErrFsTimeout
	case <-ctx.Done():
		relay.Timeout(reqID)
		return nil, ctx.Err()
	}
}

// GetAgentFsRequest returns a pending filesystem request for the calling agent.
func (s *Service) GetAgentFsRequest(ctx context.Context, by identity.Actor, requestID string) (*FsPendingRequest, error) {
	if by.Kind != identity.KindAgent {
		return nil, ErrForbidden
	}
	return s.fsRelay().Get(requestID, by.ID)
}

// DeliverAgentFsResult delivers the result from the agent's guard to the waiting human handler.
func (s *Service) DeliverAgentFsResult(ctx context.Context, by identity.Actor, requestID string, res FsResult) error {
	if by.Kind != identity.KindAgent {
		return ErrForbidden
	}
	return s.fsRelay().Deliver(requestID, by.ID, res)
}
