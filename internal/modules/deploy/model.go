// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package deploy manages environment deployments requested by tester agents or
// humans and executed on target hosts by the guard (Focus plan, docs/27 §10.3,
// §13.1-13.2, §13.6, §17.10, F6).
package deploy

import (
	"errors"
	"slices"
	"strings"
	"time"

	"colonyhall/internal/platform/ids"
)

// Domain errors.
var (
	ErrForbidden           = errors.New("you cannot perform this deployment action")
	ErrProductionHumanOnly = errors.New("only a human may deploy to a production or human-only environment")
	ErrNotFound            = errors.New("deploy request not found")
	ErrProjectNotFound     = errors.New("project not found")
	ErrEnvironmentNotFound = errors.New("environment not found")
	ErrHostRequired        = errors.New("environment has no assigned host machine")
	ErrInvalidInput        = errors.New("invalid deploy request input")
	ErrInvalidRef          = errors.New("git ref must not be empty or start with '-'")
	ErrNotAwaitingApproval = errors.New("deploy request is not awaiting approval")
	ErrInvalidState        = errors.New("deploy request cannot transition from its current state")
	ErrLeaseTaken          = errors.New("environment lease or active deployment is already in progress")
	ErrNotHost             = errors.New("deploy request is assigned to another host")
)

// States of a deploy_request.
const (
	StateAwaitingApproval = "awaiting_approval"
	StateRejected         = "rejected"
	StateQueued           = "queued"
	StateRunning          = "running"
	StateSucceeded        = "succeeded"
	StateFailed           = "failed"
	StateError            = "error"
	StateStopped          = "stopped"
	StateCancelled        = "cancelled"
)

// Approval modes mirrored from projects.Approvals (§10.3, §17.10).
const (
	ApprovalNone      = "none"
	ApprovalFirst     = "first"
	ApprovalAlways    = "always"
	ApprovalHumanOnly = "human_only"
)

// Environment kinds mirrored from projects.EnvironmentKinds (§10.3).
const (
	KindPreview       = "preview"
	KindComposeRemote = "compose-remote"
	KindScript        = "script"
	KindStatic        = "static"
)

// Log stream types for append-only deploy_run_log entries.
const (
	StreamStdout = "stdout"
	StreamStderr = "stderr"
	StreamSystem = "system"
)

// ValidStates lists every allowed state.
var ValidStates = []string{
	StateAwaitingApproval,
	StateRejected,
	StateQueued,
	StateRunning,
	StateSucceeded,
	StateFailed,
	StateError,
	StateStopped,
	StateCancelled,
}

// ValidStreams lists every allowed log stream.
var ValidStreams = []string{StreamStdout, StreamStderr, StreamSystem}

// Request is a tracked deployment to a project environment.
type Request struct {
	ID              ids.ID
	WorkspaceID     ids.ID
	ProjectID       ids.ID
	ProjectName     string
	EnvironmentID   ids.ID
	EnvironmentName string
	Kind            string
	Production      bool
	HostID          *ids.ID
	CommandPath     string
	URL             string
	LeaseName       string
	TTLMinutes      int
	SecretNames     []string
	PlanID          *ids.ID
	WorkItemID      *ids.ID
	GitRef          string
	CommitSHA       string
	RequestedBy     ids.ID
	State           string
	ApprovalMode    string
	ApprovedBy      *ids.ID
	ApprovedAt      *time.Time
	DecisionReason  string
	RunID           string
	LeaseID         *ids.ID
	ExpiresAt       *time.Time
	ExitCode        *int
	ErrorMessage    string
	StartedAt       *time.Time
	FinishedAt      *time.Time
	StoppedAt       *time.Time
	TeardownPending bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Terminal reports whether no further execution can happen without a new deploy request.
func (r Request) Terminal() bool {
	return r.State == StateRejected || r.State == StateFailed || r.State == StateError ||
		r.State == StateStopped || r.State == StateCancelled
}

// LogEntry is one append-only line of guard deployment output.
type LogEntry struct {
	ID          ids.ID
	WorkspaceID ids.ID
	DeployID    ids.ID
	Seq         int
	Stream      string
	Line        string
	CreatedAt   time.Time
}

// ListFilter narrows List queries.
type ListFilter struct {
	ProjectID     *ids.ID
	EnvironmentID *ids.ID
	PlanID        *ids.ID
	State         string
	Limit         int
}

// RequestInput creates a deploy request.
type RequestInput struct {
	ProjectID       ids.ID
	EnvironmentID   *ids.ID
	EnvironmentName string
	GitRef          string
	CommitSHA       string
	PlanID          *ids.ID
	WorkItemID      *ids.ID
}

// LogInput appends one line on behalf of the host guard.
type LogInput struct {
	Stream string
	Line   string
}

// FinishInput records completion or teardown of a deploy request by the guard.
type FinishInput struct {
	Status       string
	ExitCode     *int
	CommitSHA    string
	ErrorMessage string
	RunID        string
}

func validState(s string) bool  { return slices.Contains(ValidStates, s) }
func validStream(s string) bool { return slices.Contains(ValidStreams, s) }

func cleanRef(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" || len(ref) > 255 || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, "\x00\r\n") {
		return "", false
	}
	return ref, true
}
