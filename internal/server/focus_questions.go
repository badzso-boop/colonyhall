// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"
	"errors"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
)

// questionPlans routes a worker's question to its plan's orchestrator and
// checks the quotes of an answer from the plan (docs/27 7.4): the question
// module's Plans port on the work module.
type questionPlans struct{ work *work.Service }

var _ question.Plans = questionPlans{}

func (p questionPlans) RouteQuestion(ctx context.Context, asker identity.Actor, _, threadRootID ids.ID) (question.Route, bool, error) {
	r, ok, err := p.work.RouteQuestion(ctx, asker, threadRootID)
	if err != nil || !ok {
		return question.Route{}, ok, err
	}
	return question.Route{
		PlanID: r.PlanID, PlanRef: r.PlanRef, WorkItemID: r.WorkItemID, WorkItemRef: r.WorkItemRef, OrchestratorID: r.OrchestratorID,
	}, true, nil
}

func (p questionPlans) QuoteBlock(ctx context.Context, by identity.Actor, planID ids.ID, block, quote string) (string, string, error) {
	id, number, err := p.work.QuoteBlock(ctx, by, planID, block, quote)
	if errors.Is(err, work.ErrBlockNotFound) || errors.Is(err, work.ErrBlockNotLive) ||
		errors.Is(err, work.ErrQuoteShort) || errors.Is(err, work.ErrQuoteMismatch) {
		err = badQuote{err}
	}
	return id, number, err
}

// badQuote keeps the work module's message of a failed quote check and is
// question.ErrBadQuote for the caller (a 400 over REST, not a 500).
type badQuote struct{ err error }

func (e badQuote) Error() string        { return e.err.Error() }
func (e badQuote) Unwrap() error        { return e.err }
func (e badQuote) Is(target error) bool { return target == question.ErrBadQuote }
