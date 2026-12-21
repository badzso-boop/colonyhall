// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/secretbox"
)

// OAuthPending is a short-lived PKCE authorization request in progress.
type OAuthPending struct {
	ID             ids.ID
	WorkspaceID    ids.ID
	ConnectorID    ids.ID
	ActorID        ids.ID
	StateHash      []byte
	VerifierSealed secretbox.Sealed
	TokenEndpoint  string
	Scopes         string
	Issuer         string
	RedirectURI    string
	ExpiresAt      time.Time
	CreatedAt      time.Time
}

// Store persists the Workshop. Every call runs in the workspace's scope;
// "not found" is db.ErrNotFound.
type Store interface {
	InsertConnector(ctx context.Context, c Connector) error
	// UpdateConnector writes title, base URL, auth, header, secret, OAuth
	// metadata, approval_off and the risk overrides.
	UpdateConnector(ctx context.Context, c Connector) error
	SetConnectorState(ctx context.Context, workspaceID, id ids.ID, state, lastError string, oauthNotified bool, at time.Time) error
	SetConnectorTools(ctx context.Context, workspaceID, id ids.ID, tools []ToolInfo, at time.Time, state, lastError string) error
	GetConnector(ctx context.Context, workspaceID, id ids.ID) (Connector, error)
	// WithConnectorLock runs fn while holding a per-connector lock
	// (SELECT ... FOR UPDATE in Postgres, a per-connector mutex in memory)
	// and passes the latest connector row.
	WithConnectorLock(ctx context.Context, workspaceID, id ids.ID, fn func(ctx context.Context, c Connector) error) error
	ListConnectors(ctx context.Context, workspaceID ids.ID) ([]Connector, error)
	DeleteConnector(ctx context.Context, workspaceID, id ids.ID, at time.Time) error

	// Custom MCP server project versions (#107).
	InsertConnectorVersion(ctx context.Context, v ConnectorVersion) error
	GetConnectorVersion(ctx context.Context, workspaceID, connectorID ids.ID, version int) (ConnectorVersion, error)
	ListConnectorVersions(ctx context.Context, workspaceID, connectorID ids.ID) ([]ConnectorVersion, error)
	AcceptConnectorVersionRisk(ctx context.Context, workspaceID, connectorID ids.ID, version int, acceptedBy ids.ID, acceptedAt time.Time) error
	CountArchiveRefs(ctx context.Context, sha256Hex string) (int64, error)

	InsertOAuthPending(ctx context.Context, p OAuthPending) error
	GetOAuthPendingByHash(ctx context.Context, workspaceID ids.ID, stateHash []byte) (OAuthPending, error)
	DeleteOAuthPending(ctx context.Context, workspaceID, id ids.ID) error
	// DeleteExpiredOAuthPending sweeps expired rows across workspaces (system scope).
	DeleteExpiredOAuthPending(ctx context.Context, before time.Time) (int64, error)

	InsertGrant(ctx context.Context, g Grant) error
	RevokeGrant(ctx context.Context, workspaceID, id ids.ID, at time.Time) error
	RevokeGrantsForTarget(ctx context.Context, workspaceID ids.ID, kind string, targetID ids.ID, at time.Time) error
	ListGrants(ctx context.Context, workspaceID ids.ID) ([]Grant, error)
	GrantsForAgent(ctx context.Context, workspaceID, agentID ids.ID) ([]Grant, error)

	InsertToolCall(ctx context.Context, c ToolCall) error
	// ListToolCalls returns the newest calls first, before the given time
	// (nil: from now), optionally of one target.
	ListToolCalls(ctx context.Context, workspaceID ids.ID, targetID *ids.ID, before *time.Time, limit int) ([]ToolCall, error)
	// CountCallsSince counts the calls that ran (not the denied ones) since t.
	CountCallsSince(ctx context.Context, workspaceID ids.ID, since time.Time) (int, error)

	InsertExtension(ctx context.Context, e Extension) error
	// UpdateExtension writes title, description, state, live version,
	// approval_off and the disabled reason.
	UpdateExtension(ctx context.Context, e Extension) error
	SetExtensionErrors(ctx context.Context, workspaceID, id ids.ID, consecutive int, recent []time.Time) error
	GetExtension(ctx context.Context, workspaceID, id ids.ID) (Extension, error)
	ListExtensions(ctx context.Context, workspaceID ids.ID) ([]Extension, error)
	DeleteExtension(ctx context.Context, workspaceID, id ids.ID, at time.Time) error

	InsertVersion(ctx context.Context, v Version) error
	GetVersion(ctx context.Context, workspaceID, extensionID ids.ID, version int) (Version, error)
	// ListVersions returns the versions newest first, without source and bundle.
	ListVersions(ctx context.Context, workspaceID, extensionID ids.ID) ([]Version, error)
	InsertApproval(ctx context.Context, a Approval) error
	ListApprovals(ctx context.Context, workspaceID, extensionID ids.ID) ([]Approval, error)

	GetDoc(ctx context.Context, workspaceID, extensionID ids.ID, collection, docID string) (StoreDoc, error)
	PutDoc(ctx context.Context, d StoreDoc) error
	DeleteDoc(ctx context.Context, workspaceID, extensionID ids.ID, collection, docID string) error
	// ListDocs returns a collection's documents by id, after the given id.
	ListDocs(ctx context.Context, workspaceID, extensionID ids.ID, collection, after string, limit int) ([]StoreDoc, error)
	// StoreUsage returns the number of documents and their bytes.
	StoreUsage(ctx context.Context, workspaceID, extensionID ids.ID) (int, int, error)

	// Routines & automations (round 56c + #108).
	UpsertRoutineState(ctx context.Context, st RoutineState) error
	UpsertAutomationRoutineState(ctx context.Context, st RoutineState) error
	ListRoutineStates(ctx context.Context, workspaceID, extensionID ids.ID) ([]RoutineState, error)
	GetRoutineState(ctx context.Context, workspaceID, id ids.ID) (RoutineState, error)
	GetRoutineStateByAutomation(ctx context.Context, workspaceID, automationID ids.ID) (RoutineState, error)
	SetRoutineNext(ctx context.Context, workspaceID, id ids.ID, next, last *time.Time) error
	// ClaimRoutineState advances next_run_at conditionally so concurrent tickers
	// only enqueue one run per due time.
	ClaimRoutineState(ctx context.Context, workspaceID, id ids.ID, dueAt time.Time, next *time.Time, last time.Time) (bool, error)
	SetRoutineWebhook(ctx context.Context, workspaceID, id ids.ID, hash []byte) error
	// DueRoutines lists the routines and automations due across workspaces (system scope).
	DueRoutines(ctx context.Context, now time.Time, limit int) ([]RoutineState, error)
	InsertRoutineRun(ctx context.Context, r RoutineRun) error
	// ClaimRoutineRuns marks pending runs running and returns them
	// (system scope; each once).
	ClaimRoutineRuns(ctx context.Context, now time.Time, limit int) ([]RoutineRun, error)
	SetRoutineRunState(ctx context.Context, workspaceID, id ids.ID, state string) error
	FinishRoutineRun(ctx context.Context, workspaceID, id ids.ID, state, errText string, messageID ids.ID, at time.Time) error
	ListRoutineRuns(ctx context.Context, workspaceID, extensionID ids.ID, limit int) ([]RoutineRun, error)
	ListAutomationRuns(ctx context.Context, workspaceID, automationID ids.ID, limit int) ([]RoutineRun, error)
	DeleteRoutineRunsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// Automations (#108).
	InsertAutomation(ctx context.Context, a Automation) error
	UpdateAutomation(ctx context.Context, a Automation) error
	GetAutomation(ctx context.Context, workspaceID, id ids.ID) (Automation, error)
	ListAutomations(ctx context.Context, workspaceID ids.ID) ([]Automation, error)
	SetAutomationState(ctx context.Context, workspaceID, id ids.ID, state string, updatedAt time.Time) error
	RecordAutomationRun(ctx context.Context, workspaceID, id ids.ID, at time.Time, messageID ids.ID, runErr string) error
	SetAutomationFailureState(ctx context.Context, workspaceID, id ids.ID, consecutive int, notified bool) error
	DeleteAutomation(ctx context.Context, workspaceID, id ids.ID, at time.Time) error
	// Agent automation drafts (#111).
	GetAutomationByApproval(ctx context.Context, workspaceID, approvalID ids.ID) (Automation, error)
	CountOpenDraftsByAgent(ctx context.Context, workspaceID, agentID ids.ID, now time.Time) (int, error)
	ListAutomationsByDrafter(ctx context.Context, workspaceID, agentID ids.ID) ([]Automation, error)
	ActivateDraftAutomation(ctx context.Context, workspaceID, id, createdBy ids.ID, updatedAt time.Time) error
	ExpireDraftAutomations(ctx context.Context, now time.Time) (int64, error)
}
