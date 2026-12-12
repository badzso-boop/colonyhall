// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"
	"errors"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/decision"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

type sessionDecisionPromoter struct {
	decisions *decision.Service
}

func (p sessionDecisionPromoter) Promote(ctx context.Context, by identity.Actor, text, rationale string, threadMsgID ids.ID) (ids.ID, error) {
	d, err := p.decisions.AddDecision(ctx, by, decision.AddDecisionInput{
		Text:        text,
		Rationale:   rationale,
		ThreadMsgID: &threadMsgID,
	})
	if err != nil {
		return ids.Nil, err
	}
	return d.ID, nil
}

type sessionLinkChecker struct {
	conv      *conversation.Service
	questions *question.Service
}

func (c sessionLinkChecker) Exists(ctx context.Context, by identity.Actor, kind, ref string) (bool, error) {
	switch kind {
	case "question":
		_, err := c.questions.Get(ctx, by, ref)
		if errors.Is(err, question.ErrNotFound) || errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	case "message", "thread":
		id, err := ids.Parse(ref)
		if err != nil {
			return false, nil
		}
		msg, err := c.conv.MessageByID(ctx, id)
		if errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return c.conv.CanRead(ctx, by, msg.ChannelID)
	default:
		// Future Focus object types (work, pr, test_run, plan) are validated once their modules land.
		return true, nil
	}
}
