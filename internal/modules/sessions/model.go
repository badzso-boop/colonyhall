// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package sessions manages agent work sessions: validated names, structured
// versioned state, append-only decision logs, and handovers (docs/27 §19).
package sessions

import (
	"errors"
	"time"

	"colonyhall/internal/platform/ids"
)

// ConsumerName is the eventlog consumer name for automatic session transitions.
const ConsumerName = "sessions"

// Session statuses (§19.5).
const (
	StatusPlanning  = "planning"
	StatusActive    = "active"
	StatusWaiting   = "waiting"
	StatusBlocked   = "blocked"
	StatusPaused    = "paused"
	StatusDone      = "done"
	StatusAbandoned = "abandoned"
)

// ValidStatuses lists all allowed session statuses.
var ValidStatuses = map[string]bool{
	StatusPlanning:  true,
	StatusActive:    true,
	StatusWaiting:   true,
	StatusBlocked:   true,
	StatusPaused:    true,
	StatusDone:      true,
	StatusAbandoned: true,
}

// Decision log entry kinds (§19.6).
const (
	LogDecision      = "decision"
	LogGoalChanged   = "goal_changed"
	LogScopeCut      = "scope_cut"
	LogRuleException = "rule_exception"
	LogHandover      = "handover"
	LogStatusChange  = "status_change"
)

// AgentLogKinds lists log kinds an agent may record directly via session_log_add.
var AgentLogKinds = map[string]bool{
	LogDecision:      true,
	LogGoalChanged:   true,
	LogScopeCut:      true,
	LogRuleException: true,
}

// Promotion states for session log entries flagged for workspace D-NN.
const (
	PromotionNone     = ""
	PromotionPending  = "pending"
	PromotionApproved = "approved"
	PromotionRejected = "rejected"
)

// Limits (§19.3, §19.4, §19.6).
const (
	MaxNameLen         = 60
	MaxGoalLen         = 200
	MaxProgressItems   = 7
	MaxProgressItemLen = 200
	MaxBlockerLen      = 300
	MaxNextItems       = 3
	MaxNextItemLen     = 200
	MaxLinks           = 20
	MaxNotesLen        = 1000
	MaxLegacyNoteLen   = 2000
	MaxLogDecisionLen  = 200
	MaxLogRationaleLen = 500
	MaxLogAltLen       = 500
	MaxPromptBlockLen  = 6000 // ~1500 tokens (§19.7)
)

// Session is the summary record of an agent's work in a thread.
type Session struct {
	ID                ids.ID
	WorkspaceID       ids.ID
	ThreadRootID      ids.ID
	OwnerAgentID      ids.ID
	Name              string
	Unnamed           bool
	PlanID            *ids.ID
	WorkItemID        *ids.ID
	ProjectID         *ids.ID
	Status            string
	PreviousStatus    string
	BlockerWaitingFor string
	BlockerRef        string
	Goal              string
	CurrentVersion    int
	Stale             bool
	HandoverFromID    *ids.ID
	HandoverToID      *ids.ID
	HandoverPending   bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// IsClosed reports whether the session is in a terminal state.
func (s Session) IsClosed() bool {
	return s.Status == StatusDone || s.Status == StatusAbandoned
}

// Blocker explains what a waiting or blocked session is waiting on.
type Blocker struct {
	Text       string `json:"text"`
	WaitingFor string `json:"waiting_for,omitempty"`
	Ref        string `json:"ref,omitempty"`
}

// Link connects a session to a related object (work item, PR, question, run).
type Link struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

// StateVersion is one immutable snapshot of a session's structured state (§19.4).
type StateVersion struct {
	ID              ids.ID
	WorkspaceID     ids.ID
	SessionID       ids.ID
	Version         int
	Goal            string
	Status          string
	Progress        []string
	Blocker         *Blocker
	Next            []string
	Links           []Link
	Notes           string
	RunID           string
	UpdatedByID     ids.ID
	UpdatedByHandle string
	CreatedAt       time.Time
}

// LogEntry is one append-only decision or status log item (§19.6).
type LogEntry struct {
	ID                 ids.ID
	WorkspaceID        ids.ID
	SessionID          ids.ID
	Seq                int
	Kind               string
	Decision           string
	Rationale          string
	Alternatives       string
	Refs               []string
	ByActorID          *ids.ID
	ByLabel            string
	Promote            bool
	PromotionState     string
	PromotedDecisionID *ids.ID
	CreatedAt          time.Time
}

// NameHistory records one rename of a session (append-only).
type NameHistory struct {
	ID          ids.ID
	WorkspaceID ids.ID
	SessionID   ids.ID
	OldName     string
	NewName     string
	ChangedByID ids.ID
	CreatedAt   time.Time
}

// StateInput carries the partial or full fields for session_state_set.
type StateInput struct {
	Goal            *string
	Status          *string
	Progress        *[]string
	Blocker         *Blocker
	ClearBlocker    bool
	Next            *[]string
	Links           *[]Link
	Notes           *string
	RunID           string
	ExpectedVersion *int
}

// LogInput carries fields for session_log_add.
type LogInput struct {
	Kind         string
	Decision     string
	Rationale    string
	Alternatives string
	Refs         []string
	Promote      bool
}

// ListFilter filters session listings.
type ListFilter struct {
	Status       string
	AgentID      *ids.ID
	ProjectID    *ids.ID
	PlanID       *ids.ID
	Query        string
	IncludeClose bool
	Limit        int
}

// SessionDetail bundles a session with its latest state, all versions, log, and name history.
type SessionDetail struct {
	Session     Session
	LatestState *StateVersion
	Versions    []StateVersion
	Log         []LogEntry
	NameHistory []NameHistory
}

// GuardContext is returned to the guard at run start to build <colonyhall_session>.
type GuardContext struct {
	Session     Session
	LatestState *StateVersion
	RecentLog   []LogEntry
	TotalLog    int
	Since       []string
	PromptBlock string
	ReadOnlyMD  string
}

// TakeoverBundle provides the paused session plus copyable text for a human taking over (§19.9).
type TakeoverBundle struct {
	Session  Session
	Markdown string
}

// Domain errors (mapped to HTTP problem types and MCP errors).
var (
	ErrNotFound           = errors.New("session not found")
	ErrForbidden          = errors.New("forbidden")
	ErrThreadNotFound     = errors.New("thread message not found")
	ErrInvalidName        = errors.New("invalid session name")
	ErrNameTaken          = errors.New("session name is already used by an open session")
	ErrInvalidTransition  = errors.New("invalid session state transition")
	ErrMissingField       = errors.New("missing required session state field")
	ErrInvalidField       = errors.New("invalid session state field")
	ErrSecretDetected     = errors.New("secret detected in session data")
	ErrVersionConflict    = errors.New("session state version conflict")
	ErrStatusOwnedByWork  = errors.New("session status is owned by the linked work item")
	ErrGoalChangeNeedsLog = errors.New("changing goal requires a goal_changed log entry")
	ErrInvalidLog         = errors.New("invalid session log entry")
	ErrPromotionHandled   = errors.New("session log promotion already resolved")
	ErrSessionClosed      = errors.New("session is closed")
	ErrAgentNotFound      = errors.New("target agent not found")
)

// ValidationError carries a machine-readable error code and suggestions (e.g. invalid_name, name_taken).
type ValidationError struct {
	Code        string   `json:"code"`
	Err         error    `json:"-"`
	Message     string   `json:"message"`
	Suggestions []string `json:"suggestions,omitempty"`
}

func (e *ValidationError) Error() string { return e.Message }
func (e *ValidationError) Unwrap() error { return e.Err }

// ProblemDetail exposes machine-readable error code and suggestions in RFC 9457 responses.
func (e *ValidationError) ProblemDetail() (string, map[string]any) {
	ext := map[string]any{"code": e.Code}
	if len(e.Suggestions) > 0 {
		ext["suggestions"] = e.Suggestions
	}
	return e.Message, ext
}
