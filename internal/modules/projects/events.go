// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package projects

// Event types emitted by the projects module. They carry no channel, so
// the web app's live feed delivers them to admins (who edit projects).
const (
	EventCreated    = "project.created"
	EventUpdated    = "project.updated"
	EventArchived   = "project.archived"
	EventRulesSaved = "project.rules_saved"
	// EventRulesProposed: a new rules proposal waits for a human (part 15).
	EventRulesProposed = "project.rules_proposed"
	// EventRulesProposalDecided: a proposal was rejected (an accepted one
	// is a project.rules_saved with the proposal as ObjectID).
	EventRulesProposalDecided = "project.rules_proposal_decided"
	EventEnvironmentSaved     = "project.environment_saved"
	EventEnvironmentDeleted   = "project.environment_deleted"
	EventTestSuiteSaved       = "project.test_suite_saved"
	EventTestSuiteDeleted     = "project.test_suite_deleted"
	// EventLocationsChanged: a guard reported a different set of
	// checkouts of the project on its machine.
	EventLocationsChanged = "project.locations_changed"
)

// Changed is the payload of the project.* events: which project, and the
// object inside it that changed (a rules version, an environment, a suite).
type Changed struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	// Version is the new rules version (project.rules_saved).
	Version int `json:"version,omitempty"`
	// Section is the rules section a proposal changes.
	Section string `json:"section,omitempty"`
	// ObjectID is the environment or test suite (project.environment_*,
	// project.test_suite_*), the machine (project.locations_changed), or
	// the rules proposal (project.rules_proposed, project.rules_proposal_decided,
	// and project.rules_saved when a proposal was accepted).
	ObjectID string `json:"object_id,omitempty"`
}
