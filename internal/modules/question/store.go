// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package question

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
)

// Store persists questions. Implementations: postgres, memory. Lookups
// return db.ErrNotFound when nothing matches.
type Store interface {
	Insert(ctx context.Context, q Question) error
	NextNumber(ctx context.Context, workspaceID ids.ID) (int, error)
	CountOpenByThreadAsker(ctx context.Context, threadRootID, askedBy ids.ID) (int, error)
	GetByID(ctx context.Context, id ids.ID) (Question, error)
	GetByNumber(ctx context.Context, workspaceID ids.ID, number int) (Question, error)
	List(ctx context.Context, workspaceID ids.ID, state *string) ([]Question, error)
	// ListByPlan lists the questions of a Focus plan, newest first.
	ListByPlan(ctx context.Context, workspaceID, planID ids.ID) ([]Question, error)
	// ListPlanAnswersSince lists the workspace's questions answered from a
	// plan (from_plan, not flagged) at or after since, newest answer first:
	// the daily digest of every plan in one read (docs/27 7.4/8).
	ListPlanAnswersSince(ctx context.Context, workspaceID ids.ID, since time.Time) ([]Question, error)
	// Answer moves an open/escalated question to answered. Returns (updated, true, nil) or (Question{}, false, nil) if not in open/escalated.
	Answer(ctx context.Context, id ids.ID, answer string, answeredBy *ids.ID, answeredAt time.Time) (Question, bool, error)
	// Withdraw moves an open/escalated question to withdrawn. Returns (updated, true, nil) or (Question{}, false, nil) if not in open/escalated.
	Withdraw(ctx context.Context, id ids.ID, withdrawnAt time.Time) (Question, bool, error)
	// Escalate moves an open question to escalated. Returns (updated, true, nil) or (Question{}, false, nil) if not open.
	Escalate(ctx context.Context, id ids.ID, escalatedAt time.Time) (Question, bool, error)
	// Expire moves an open question to expired. Returns (updated, true, nil) or (Question{}, false, nil) if not open.
	Expire(ctx context.Context, id ids.ID, expiredAt time.Time) (Question, bool, error)
	// Reopen sets an answered question back to open with nil answer fields.
	Reopen(ctx context.Context, id ids.ID) error
	// Due lists open questions to agents that are due for escalation
	// (created_at <= escalateBefore, or planEscalateBefore for a question
	// in a plan) or deadline (deadline <= deadlineBefore).
	Due(ctx context.Context, escalateBefore, planEscalateBefore, deadlineBefore time.Time, limit int) ([]Question, error)
	// SetRefs records the plan references of an answer (docs/27 7.4/2).
	SetRefs(ctx context.Context, id ids.ID, refs []Ref, fromPlan bool) error
	// EscalateToHumans moves an open question to escalated and to humans,
	// with the note and the choices of the escalation. Returns
	// (Question{}, false, nil) if it is not open.
	EscalateToHumans(ctx context.Context, id ids.ID, note string, options []string, defaultOption *string, at time.Time) (Question, bool, error)
	// Merge ties an open or escalated question to an earlier one (state
	// merged). Returns (Question{}, false, nil) if it is closed.
	Merge(ctx context.Context, id, into ids.ID, at time.Time) (Question, bool, error)
	// MergedInto lists the questions merged into id, oldest first.
	MergedInto(ctx context.Context, id ids.ID) ([]Question, error)
	// Flag marks an answer from the plan wrong (7.4/8). Returns
	// (Question{}, false, nil) unless the question is answered from the
	// plan and not flagged yet.
	Flag(ctx context.Context, id, by ids.ID, note string, at time.Time) (Question, bool, error)
}
