// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package plans

// Event types emitted by the plans module. They carry the plan's channel,
// so the web app's live feed reaches the people who see the plan's thread.
const (
	EventCreated           = "plan.created"
	EventRevisionSubmitted = "plan.revision_submitted"
	EventReadyProposed     = "plan.ready_proposed"
	// EventReady: a human said "Mehet"; the orchestrator (part 5) starts
	// the breakdown from here.
	EventReady           = "plan.ready"
	EventStateChanged    = "plan.state_changed"
	EventDeleteRequested = "plan.delete_requested"
	EventDeleteDecided   = "plan.delete_decided"
	// EventProjectSet: a human set the plan's project (SetProject).
	EventProjectSet = "plan.project_set"
)

// Changed is the payload of the plan.* events.
type Changed struct {
	PlanID string `json:"plan_id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
	// Revision and Valid: the submitted revision (plan.revision_submitted).
	Revision int   `json:"revision,omitempty"`
	Valid    *bool `json:"valid,omitempty"`
	Problems int   `json:"problems,omitempty"`
	// RequestID and Decision: the delete request (plan.delete_*).
	RequestID string `json:"request_id,omitempty"`
	Decision  string `json:"decision,omitempty"`
	// ProjectID: the plan's new project (plan.project_set).
	ProjectID string `json:"project_id,omitempty"`
}
