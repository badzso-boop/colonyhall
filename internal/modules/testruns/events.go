// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package testruns

// Event types emitted by the testruns module. The live test view follows
// them on the event stream; a guard wakes on testrun.requested.
const (
	EventRequested = "testrun.requested"
	EventStarted   = "testrun.started"
	EventCases     = "testrun.cases"
	EventFinished  = "testrun.finished"
)

// RunEvent is the payload of testrun.requested, testrun.started and
// testrun.finished.
type RunEvent struct {
	RunID      string `json:"run_id"`
	ProjectID  string `json:"project_id,omitempty"`
	PlanID     string `json:"plan_id,omitempty"`
	WorkItemID string `json:"work_item_id,omitempty"`
	HostID     string `json:"host_id,omitempty"`
	Source     string `json:"source"`
	Level      string `json:"level"`
	Ref        string `json:"ref,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Status     string `json:"status"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	Total      int    `json:"total"`
	Passed     int    `json:"passed"`
	Failed     int    `json:"failed"`
	Skipped    int    `json:"skipped"`
	Flaky      int    `json:"flaky"`
}

// CasesEvent is the payload of testrun.cases: a batch of finished cases.
// Messages are left out (the view loads them on demand); a batch has at
// most MaxCasesPerBatch cases.
type CasesEvent struct {
	RunID string      `json:"run_id"`
	Cases []CaseBrief `json:"cases"`
}

// CaseBrief is one case in a testrun.cases event.
type CaseBrief struct {
	Seq        int    `json:"seq"`
	File       string `json:"file"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Location   string `json:"location,omitempty"`
}
