// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package deploy

import "time"

// Outbox event types written transactionally with deploy state changes.
// Audit subscribes to the eventlog automatically (§10.3: every deploy is audited).
const (
	EventRequested = "deploy.requested"
	EventApproved  = "deploy.approved"
	EventRejected  = "deploy.rejected"
	EventStarted   = "deploy.started"
	EventFinished  = "deploy.finished"
	EventStopped   = "deploy.stopped"
)

// ChangedPayload is the structured payload stored on deploy outbox events.
type ChangedPayload struct {
	DeployID        string    `json:"deploy_id"`
	ProjectID       string    `json:"project_id"`
	EnvironmentID   string    `json:"environment_id"`
	EnvironmentName string    `json:"environment_name"`
	Kind            string    `json:"kind"`
	Production      bool      `json:"production"`
	GitRef          string    `json:"git_ref"`
	State           string    `json:"state"`
	Reason          string    `json:"reason,omitempty"`
	ExitCode        *int      `json:"exit_code,omitempty"`
	At              time.Time `json:"at"`
}
