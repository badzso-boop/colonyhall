// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package question

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"colonyhall/internal/platform/ids"
)

// States of a question.
const (
	StateOpen      = "open"
	StateAnswered  = "answered"
	StateEscalated = "escalated"
	StateWithdrawn = "withdrawn"
	StateExpired   = "expired"
	// StateMerged: the orchestrator tied the question to an earlier one
	// (docs/27 7.4/5); the answer of that one reaches this asker too.
	StateMerged = "merged"
)

// Ref is a plan block an answer cites (docs/27 7.4/2): the server checks
// that Quote is verbatim in the block's current text.
type Ref struct {
	Block  string `json:"block"`            // the block id (uuid)
	Number string `json:"number,omitempty"` // display number, e.g. "4.2", filled by the server
	Quote  string `json:"quote"`
}

// Route is the plan a question belongs to (docs/27 7.4/1).
type Route struct {
	PlanID         ids.ID
	PlanRef        string // P-12
	WorkItemID     *ids.ID
	WorkItemRef    string // P-12/3
	OrchestratorID ids.ID
}

// Question is a question asked by an agent or human.
type Question struct {
	ID            ids.ID
	Number        int
	WorkspaceID   ids.ID
	AskedBy       ids.ID
	ToActorID     *ids.ID
	ToHuman       bool
	AllowExpire   bool
	ChannelID     ids.ID
	ThreadRootID  ids.ID
	Text          string
	Options       []string
	DefaultOption *string
	Deadline      *time.Time
	State         string
	Answer        *string
	AnsweredBy    *ids.ID
	CreatedAt     time.Time
	AnsweredAt    *time.Time
	EscalatedAt   *time.Time
	WithdrawnAt   *time.Time
	ExpiredAt     *time.Time

	// Focus plan (docs/27 7.4); all empty outside a plan.
	PlanID         *ids.ID
	WorkItemID     *ids.ID
	Routed         bool // the asker addressed humans, the server sent it to the orchestrator
	Refs           []Ref
	FromPlan       bool // answered from the plan with checked quotes
	EscalationNote string
	MergedInto     *ids.ID
	MergedAt       *time.Time
	// A human marked the answer from the plan wrong (7.4/8).
	FlaggedBy *ids.ID
	FlaggedAt *time.Time
	FlagNote  string
}

// Closed reports whether the question no longer waits for an answer.
func (q Question) Closed() bool { return q.State != StateOpen && q.State != StateEscalated }

// FormattedNumber returns "Q-12".
func (q Question) FormattedNumber() string {
	return FormatNumber(q.Number)
}

// FormatNumber returns "Q-12".
func FormatNumber(n int) string {
	return fmt.Sprintf("Q-%d", n)
}

// ParseReference parses a question identifier which can be either "Q-12", "q-12",
// an integer "12", or a UUID string. It returns (id, number, isNumber, err).
func ParseReference(ref string) (id ids.ID, number int, isNumber bool, err error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ids.Nil, 0, false, errors.New("empty question identifier")
	}
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "q-") {
		numStr := strings.TrimPrefix(lower, "q-")
		n, err := strconv.Atoi(numStr)
		if err != nil || n <= 0 {
			return ids.Nil, 0, false, fmt.Errorf("invalid question number: %s", ref)
		}
		return ids.Nil, n, true, nil
	}
	if n, err := strconv.Atoi(ref); err == nil && n > 0 {
		return ids.Nil, n, true, nil
	}
	parsedID, err := ids.Parse(ref)
	if err != nil {
		return ids.Nil, 0, false, fmt.Errorf("invalid question reference (expected Q-<n> or UUID): %s", ref)
	}
	return parsedID, 0, false, nil
}

// Errors.
var (
	ErrNotFound  = errors.New("question not found")
	ErrForbidden = errors.New("not allowed")
	// ErrNotApprover refuses the answer to an agent's request to give a
	// full-access agent a task.
	ErrNotApprover         = errors.New("only an admin or the agent's owner can approve or deny this")
	ErrQuestionNotOpen     = errors.New("question is not open")
	ErrQuestionAlreadyOpen = errors.New("thread already has an open question from you, withdraw it first")
	ErrEmptyText           = errors.New("question text cannot be empty")
	ErrEmptyAnswer         = errors.New("answer cannot be empty")
	ErrInvalidOption       = errors.New("default option must be one of the choices")
	ErrBadDeadline         = errors.New("deadline must be in the future")
	ErrNoPlanRef           = errors.New("an answer from the plan needs refs: the block id and a verbatim quote of it; if the plan does not answer the question, call question_escalate")
	ErrBadQuote            = errors.New("the quote is not in the current text of the block")
	ErrNotPlanQuestion     = errors.New("the question does not belong to a plan")
	ErrMergeMismatch       = errors.New("both questions must be open and belong to the same plan")
	ErrNotFlaggable        = errors.New("only an answer from the plan can be marked wrong, and only once")
)

// MaxDeadline is the longest a question may wait for its deadline.
const MaxDeadline = 30 * 24 * time.Hour

// EscalateAfter is how long an agent's question waits before it goes to
// humans; OrchestratorAnswerTimeout is the same for a question routed to a
// plan's orchestrator (docs/27 4.3 orchestrator_answer_timeout), unless the
// workspace sets its own (Service.PlanTimeout, 13.15), at least
// MinOrchestratorAnswerTimeout.
const (
	EscalateAfter                = 30 * time.Minute
	OrchestratorAnswerTimeout    = 15 * time.Minute
	MinOrchestratorAnswerTimeout = 5 * time.Minute
)

// MaxRefs bounds the refs of one answer; MaxQuote one quote.
const (
	MaxRefs  = 10
	MaxQuote = 2000
	// MaxFlagNote bounds the note of a "wrong" mark.
	MaxFlagNote = 2000
)
