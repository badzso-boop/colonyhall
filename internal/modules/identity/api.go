// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package identity

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/systext"
)

// Directory is the read-only view other modules may use to resolve actors.
type Directory interface {
	ActorByID(ctx context.Context, id ids.ID) (Actor, error)
	ActorByHandle(ctx context.Context, workspaceID ids.ID, handle string) (Actor, error)
	ActorsByIDs(ctx context.Context, idList []ids.ID) ([]Actor, error)
	Admins(ctx context.Context, workspaceID ids.ID) ([]Actor, error)
	WorkspaceByID(ctx context.Context, id ids.ID) (Workspace, error)
}

// Authenticator turns a bearer token into an actor.
type Authenticator interface {
	Authenticate(ctx context.Context, secret string) (Actor, error)
}

// RequestAuthenticator accepts both bearer tokens (agents, scripts) and
// browser session cookies (humans).
type RequestAuthenticator interface {
	Authenticator
	AuthenticateSession(ctx context.Context, secret string) (Actor, Session, error)
	// RecordBreakGlassRead writes a break-glass session's read into the
	// workspace's audit (round 51b).
	RecordBreakGlassRead(ctx context.Context, a Actor, method, path string) error
}

// HostTokens lets the hosts module mint and revoke the short-lived agent
// tokens guards request for their assigned agents.
type HostTokens interface {
	IssueHostToken(ctx context.Context, agentID, hostID ids.ID, ttl time.Duration) (string, time.Time, error)
	RevokeHostTokens(ctx context.Context, hostID, agentID ids.ID) error
}

var (
	_ HostTokens           = (*Service)(nil)
	_ Directory            = (*Service)(nil)
	_ RequestAuthenticator = (*Service)(nil)
)

// WorkspaceLanguage returns the language of the texts the server writes into
// the workspace's chat (systext.HU or systext.EN). A lookup error gives the
// default: a system note is never worth failing the change it describes.
func WorkspaceLanguage(ctx context.Context, d Directory, workspaceID ids.ID) string {
	if d == nil {
		return systext.Default
	}
	ws, err := d.WorkspaceByID(ctx, workspaceID)
	if err != nil {
		return systext.Default
	}
	return systext.Normalize(ws.Language)
}
