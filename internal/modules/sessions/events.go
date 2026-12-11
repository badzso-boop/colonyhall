// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package sessions

// Event types emitted by the sessions module (§19.12).
const (
	EventNamed        = "session.named"
	EventStateChanged = "session.state_changed"
	EventLogAdded     = "session.log_added"
	EventStale        = "session.stale"
	EventHandover     = "session.handover"
)

// NamedEvent is emitted when a session is named or renamed.
type NamedEvent struct {
	SessionID    string `json:"session_id"`
	ThreadRootID string `json:"thread_root_id"`
	OwnerAgentID string `json:"owner_agent_id"`
	OldName      string `json:"old_name,omitempty"`
	NewName      string `json:"new_name"`
	Unnamed      bool   `json:"unnamed"`
}

// StateChangedEvent is emitted when a session's state version advances or is paused/resumed.
type StateChangedEvent struct {
	SessionID    string `json:"session_id"`
	ThreadRootID string `json:"thread_root_id"`
	OwnerAgentID string `json:"owner_agent_id"`
	Name         string `json:"name"`
	OldStatus    string `json:"old_status,omitempty"`
	NewStatus    string `json:"new_status"`
	Version      int    `json:"version"`
	WaitingFor   string `json:"waiting_for,omitempty"`
	BlockerRef   string `json:"blocker_ref,omitempty"`
	UpdatedBy    string `json:"updated_by"`
}

// LogAddedEvent is emitted when a decision or status log entry is appended.
type LogAddedEvent struct {
	SessionID    string `json:"session_id"`
	ThreadRootID string `json:"thread_root_id"`
	EntryID      string `json:"entry_id"`
	Seq          int    `json:"seq"`
	Kind         string `json:"kind"`
	Decision     string `json:"decision"`
	By           string `json:"by"`
	Promote      bool   `json:"promote,omitempty"`
}

// StaleEvent is emitted when a session is marked stale after a run fails to update state.
type StaleEvent struct {
	SessionID    string `json:"session_id"`
	ThreadRootID string `json:"thread_root_id"`
	OwnerAgentID string `json:"owner_agent_id"`
	Name         string `json:"name"`
	Stale        bool   `json:"stale"`
}

// HandoverEvent is emitted when a session is handed over to another agent.
type HandoverEvent struct {
	OldSessionID string `json:"old_session_id"`
	NewSessionID string `json:"new_session_id"`
	ThreadRootID string `json:"thread_root_id"`
	FromAgentID  string `json:"from_agent_id"`
	ToAgentID    string `json:"to_agent_id"`
	Name         string `json:"name"`
	Note         string `json:"note"`
}
