// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package plans keeps the Focus plans (docs/27-fokusz-agent-hierarchia-terv.md
// 4.1 and 5, first step F1a): the plan is a file in the project's repository
// (docs/plans/pNN-<slug>.md, read by internal/planfile); the server keeps
// its metadata and state, every version of the file it was given with the
// result of the append-only check, and the delete requests a human decides
// on. The orchestrator and the UI read the last valid version.
package plans

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/ids"
)

// Plan states (4.1). Breakdown, in progress, the integration test and
// acceptance are driven by the work module (parts 5 and 12); closed is the
// human's acceptance of the plan.
const (
	StateDraft           = "draft"
	StateReady           = "ready"
	StateBreakdown       = "breakdown"
	StateInProgress      = "in_progress"
	StateIntegrationTest = "integration_test"
	StateAcceptance      = "acceptance"
	StateClosed          = "closed"
	StatePaused          = "paused"
	StateCancelled       = "cancelled"
)

// Delete request states (5.4).
const (
	RequestPending  = "pending"
	RequestApproved = "approved"
	RequestRejected = "rejected"
)

// Errors.
var (
	ErrNotFound         = errors.New("plan not found")
	ErrForbidden        = errors.New("not allowed")
	ErrTitleInvalid     = errors.New("the plan title must be 1-200 characters")
	ErrChannelNotFound  = errors.New("channel not found")
	ErrThreadInvalid    = errors.New("the thread must be a top-level message of the plan's channel")
	ErrProjectNotFound  = errors.New("project not found")
	ErrArchitectInvalid = errors.New("the architect must be an active agent of the workspace")
	ErrContentInvalid   = errors.New("the plan file must be 1 byte to 4 MB, and the commit a hex git hash")
	ErrRevisionNotFound = errors.New("plan revision not found")
	ErrNoValidRevision  = errors.New("the plan has no valid revision yet")
	ErrState            = errors.New("the plan is not in a state that allows this")
	ErrNotReady         = errors.New("the plan cannot be Ready yet")
	ErrDeleteInvalid    = errors.New("a delete request needs 1-100 blocks of the plan's last valid revision and a reason of at most 1000 characters")
	ErrDeleteMessage    = errors.New("a delete request must cite a human's message in the plan's thread that asks for it")
	ErrRequestNotFound  = errors.New("delete request not found")
	ErrDecided          = errors.New("the delete request was already decided")
	ErrDecision         = errors.New("the decision must be approve or reject")
)

// Limits.
const (
	MaxTitle      = 200
	MaxContent    = 4_000_000
	MaxReason     = 1000
	MaxDelete     = 100
	MaxSlug       = 50
	ListLimit     = 200
	RevisionLimit = 100
)

// Plan is a plan's metadata.
type Plan struct {
	ID              ids.ID
	WorkspaceID     ids.ID
	Number          int
	Title           string
	Slug            string
	State           string
	PausedFrom      string // the state a paused plan returns to
	ProjectID       *ids.ID
	ArchitectID     *ids.ID
	ChannelID       ids.ID
	ThreadRootID    ids.ID
	FilePath        string
	PlanBranch      string
	CreatedBy       ids.ID
	CreatedAt       time.Time
	UpdatedAt       time.Time
	ReadyProposedAt *time.Time
	ReadyAt         *time.Time
	ReadyBy         *ids.ID
}

// Ref is the plan's display number: P-12.
func (p Plan) Ref() string { return "P-" + strconv.Itoa(p.Number) }

// Frozen: chapters 1-8 take no new blocks (5.5): from Ready on.
func (p Plan) Frozen() bool {
	st := p.State
	if st == StatePaused {
		st = p.PausedFrom
	}
	return st != StateDraft && st != StateCancelled
}

// Running: the plan's work may go on (no pause, no cancel): its items, and
// the tester's integration test of the plan branch.
func (p Plan) Running() bool {
	return p.State == StateBreakdown || p.State == StateInProgress || p.State == StateIntegrationTest
}

// FilePathFor and BranchFor name a plan's file and plan branch (5.1).
func FilePathFor(number int, slug string) string {
	return fmt.Sprintf("docs/plans/p%d-%s.md", number, slug)
}

// BranchFor is the branch the architect writes the plan on until Ready.
func BranchFor(number int, slug string) string {
	return fmt.Sprintf("docs/plan-p%d-%s", number, slug)
}

// GatherBranchFor is the plan branch (gyűjtőág) created at "Mehet" from the
// project's default branch; worker task branches branch off it (5.1, 8).
func GatherBranchFor(number int, slug string) string {
	return fmt.Sprintf("plan/p%d-%s", number, slug)
}

// Revision is one version of the plan file the server was given.
type Revision struct {
	ID          ids.ID
	WorkspaceID ids.ID
	PlanID      ids.ID
	Revision    int
	CommitSHA   string
	Content     string
	Valid       bool
	Problems    []planfile.Problem
	SubmittedBy ids.ID
	CreatedAt   time.Time
}

// DeleteRequest asks a human to delete blocks (5.4).
type DeleteRequest struct {
	ID               ids.ID
	WorkspaceID      ids.ID
	PlanID           ids.ID
	BlockIDs         []string
	Reason           string
	RequestMessageID ids.ID
	RequestedBy      ids.ID
	State            string
	DecidedBy        *ids.ID
	DecidedAt        *time.Time
	CreatedAt        time.Time
}

// Change is one block that changed between two revisions.
type Change struct {
	Kind   string // added, appended, superseded, deleted
	Block  planfile.Block
	Before string // the earlier text of an appended block
}

// Change kinds.
const (
	ChangeAdded      = "added"
	ChangeAppended   = "appended"
	ChangeSuperseded = "superseded"
	ChangeDeleted    = "deleted"
)

// Changes lists what changed from prev to next, in next's order.
func Changes(prev, next planfile.Doc) []Change {
	old := map[string]planfile.Block{}
	for _, b := range prev.Blocks {
		old[b.ID] = b
	}
	out := []Change{}
	for _, b := range next.Blocks {
		p, had := old[b.ID]
		switch {
		case !had:
			out = append(out, Change{Kind: ChangeAdded, Block: b})
		case p.Deleted == "" && b.Deleted != "":
			out = append(out, Change{Kind: ChangeDeleted, Block: b})
		case p.SupersededBy == "" && b.SupersededBy != "":
			out = append(out, Change{Kind: ChangeSuperseded, Block: b})
		case p.Text != b.Text:
			out = append(out, Change{Kind: ChangeAppended, Block: b, Before: p.Text})
		}
	}
	return out
}
