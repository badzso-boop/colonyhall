// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

// Event types of the work module (13.1). The Tasks tab follows them on the
// event stream; later parts react to them (work.review_passed -> tester or integration).
const (
	EventGo                = "work.go"
	EventTestersSet        = "work.testers_set"
	EventBreakdownProposed = "work.breakdown_proposed"
	EventBreakdownDecided  = "work.breakdown_decided"
	EventCreated           = "work.created"
	EventUpdated           = "work.updated"
	EventAssigned          = "work.assigned"
	EventStateChanged      = "work.state_changed"
	EventSubmitted         = "work.submitted"
	EventReviewPassed      = "work.review_passed"
	EventReviewFailed      = "work.review_failed"
	EventTestPassed        = "work.test_passed"
	EventTestFailed        = "work.test_failed"
	EventPlanTestPassed    = "work.plan_test_passed"
	EventPlanTestFailed    = "work.plan_test_failed"
	EventBudget            = "work.budget"
	EventBranchSync        = "work.branch_sync"
	EventSupervisor        = "work.supervisor"
	EventBudgetOverride    = "work.budget_override"
	EventBudgetSettings    = "work.budget_settings"
	EventBudgetSignal      = "work.budget_signal"
	EventMetricsBaseline   = "work.ab_baseline_created"
)

// Changed is the payload of the work item events.
type Changed struct {
	ItemID     string `json:"item_id"`
	PlanID     string `json:"plan_id"`
	Ref        string `json:"ref"`
	Title      string `json:"title"`
	State      string `json:"state"`
	FromState  string `json:"from_state,omitempty"`
	AssigneeID string `json:"assignee_id,omitempty"`
	Rounds     int    `json:"rounds,omitempty"`
}

// RunChanged is the payload of the plan-level events (Mehet, breakdown, budget).
type RunChanged struct {
	PlanID         string `json:"plan_id"`
	BreakdownState string `json:"breakdown_state"`
	RunsUsed       int    `json:"runs_used"`
	BudgetRuns     int    `json:"budget_runs,omitempty"`
	Note           string `json:"note,omitempty"`
}

// BudgetEvent is the payload of budget pacing audit/realtime events (7.7).
type BudgetEvent struct {
	PlanID     string `json:"plan_id,omitempty"`
	AccountKey string `json:"account_key,omitempty"`
	Kind       string `json:"kind"`
	Note       string `json:"note,omitempty"`
}
