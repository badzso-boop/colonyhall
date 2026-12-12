// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package testruns keeps test runs and their per-test results (Focus plan,
// docs/27 §10.5, §13.1–13.2): runs from a guard (an agent's or a person's
// `colony test`), from CI (status and link only) or requested by a person
// ("run again"). Results are append-only; a run's status, counts and end
// time are the only fields that change.
package testruns

import (
	"errors"
	"slices"
	"time"

	"colonyhall/internal/platform/ids"
)

// Validation and domain errors.
var (
	ErrNotFound      = errors.New("test run not found")
	ErrForbidden     = errors.New("forbidden")
	ErrInvalidLevel  = errors.New("level must be unit, integration or e2e")
	ErrInvalidFormat = errors.New("unknown output format")
	ErrInvalidStatus = errors.New("invalid status")
	ErrFinished      = errors.New("test run already finished")
	ErrNotStarted    = errors.New("test run has not started")
	ErrTooManyCases  = errors.New("too many test cases in one batch")
	ErrInvalidCase   = errors.New("a test case needs a name and a status of passed, failed or skipped")
	ErrDuplicateCase = errors.New("test case already reported for this run")
	ErrFieldTooLong  = errors.New("field too long")
	ErrHostRequired  = errors.New("a requested run needs a machine")
	ErrUnknownHost   = errors.New("unknown machine")
	// A requested run takes its command from the project (docs/27 §10.5):
	// the guard never runs a command typed on the web.
	ErrProjectRequired    = errors.New("a requested run needs a project")
	ErrUnknownProject     = errors.New("unknown project")
	ErrCommandFromProject = errors.New("a requested run takes its command from the project; leave command and format empty")
	ErrNoTestCommand      = errors.New("the project has no test command for this level")
	ErrProjectNotOnHost   = errors.New("the project has no checkout on this machine")
	// Attachments (Q-59 option A): a case may only point at files uploaded
	// for its run.
	ErrUnknownAttachment  = errors.New("an attachment must be a file uploaded to this run")
	ErrTooManyAttachments = errors.New("the run has too many attachments")
	ErrNoAttachmentStore  = errors.New("test-run attachments are not available")
)

// Source is where a run comes from.
type Source string

// Run sources (docs/27 §10.5, "Honnan").
const (
	SourceGuard Source = "guard" // a guard ran it: an agent's run or `colony test`
	SourceCI    Source = "ci"    // a CI webhook: status and link only
	SourceHuman Source = "human" // a person asked for it ("run again"); a guard runs it
)

// Level is the test level a project command belongs to.
type Level string

// Test levels.
const (
	LevelUnit        Level = "unit"
	LevelIntegration Level = "integration"
	LevelE2E         Level = "e2e"
)

// Status is a run's state.
type Status string

// Run states. Queued → running → passed | failed | error | cancelled.
const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusPassed    Status = "passed"
	StatusFailed    Status = "failed"
	StatusError     Status = "error"     // the command could not run (no tool, compose failed)
	StatusCancelled Status = "cancelled" // stopped before the end
)

// Final reports whether s ends a run.
func (s Status) Final() bool {
	return s == StatusPassed || s == StatusFailed || s == StatusError || s == StatusCancelled
}

// CaseStatus is the outcome of one test case.
type CaseStatus string

// Case outcomes (a running case is only an event, never stored).
const (
	CasePassed  CaseStatus = "passed"
	CaseFailed  CaseStatus = "failed"
	CaseSkipped CaseStatus = "skipped"
)

// Formats lists the output formats a run may declare; they match the
// guard's parsers (internal/testreport).
var Formats = []string{"go-json", "junit", "jest-json", "playwright-json", "bruno-json", "raw"}

// Limits.
const (
	MaxCasesPerBatch = 500
	MaxCommandRunes  = 1000
	MaxRefRunes      = 255
	MaxURLRunes      = 2000
	MaxNameRunes     = 500
	MaxMessageRunes  = 8000
	MaxAttachments   = 10
	// MaxRunAttachments bounds the files one run may upload.
	MaxRunAttachments = 200
	MaxListLimit      = 100
	DefaultListLimit  = 30
)

// Counts summarises a run's cases.
type Counts struct {
	Total, Passed, Failed, Skipped, Flaky int
}

// Run is one test run.
type Run struct {
	ID          ids.ID
	WorkspaceID ids.ID
	// ProjectID, PlanID and WorkItemID tie the run to the Focus objects;
	// ids.Nil when not known (a plain `colony test` outside a plan).
	ProjectID  ids.ID
	PlanID     ids.ID
	WorkItemID ids.ID
	Source     Source
	// HostID is the machine that runs (or is asked to run) the tests.
	HostID      ids.ID
	RequestedBy ids.ID // the actor that started or requested the run
	// RunnerID is the actor that runs it and reports its results (the
	// guard's agent or person); ids.Nil while a requested run is queued.
	RunnerID ids.ID
	Ref      string // branch or tag
	Commit   string
	Level    Level
	Command  string
	Format   string
	Status   Status
	ExitCode *int
	// URL is the CI run's page (CI runs only).
	URL        string
	Counts     Counts
	DurationMS int64
	CreatedAt  time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time
}

// Attachment is a file a failed case produced (screenshot, video, trace),
// stored in the file store.
type Attachment struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	FileID      ids.ID `json:"file_id"`
}

// RunAttachment links a file uploaded for a run to the run.
type RunAttachment struct {
	WorkspaceID ids.ID
	RunID       ids.ID
	FileID      ids.ID
	CreatedAt   time.Time
}

// StoredArtifact is an attachment's file as the file store keeps it.
type StoredArtifact struct {
	FileID      ids.ID
	Name        string
	ContentType string
	Size        int64
	CreatedAt   time.Time
}

// CaseResult is the result of one test case in a run.
type CaseResult struct {
	ID          ids.ID
	WorkspaceID ids.ID
	RunID       ids.ID
	// Seq orders the cases of a run as they were reported.
	Seq         int
	File        string
	Name        string
	Status      CaseStatus
	DurationMS  int64
	Message     string
	Location    string
	Retried     bool // the tool retried it and it passed later (Playwright "flaky")
	Attachments []Attachment
	CreatedAt   time.Time
}

// CaseKey identifies a test across runs.
type CaseKey struct {
	File, Name string
}

// ListFilter narrows a run list; zero fields do not filter.
type ListFilter struct {
	ProjectID  ids.ID
	PlanID     ids.ID
	WorkItemID ids.ID
	HostID     ids.ID
	Commit     string
	Status     Status
	Limit      int
}

func validLevel(l Level) bool {
	return l == LevelUnit || l == LevelIntegration || l == LevelE2E
}

func validCaseStatus(s CaseStatus) bool {
	return s == CasePassed || s == CaseFailed || s == CaseSkipped
}

func validFormat(f string) bool { return f == "" || slices.Contains(Formats, f) }
