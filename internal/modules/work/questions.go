// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// Question routing (docs/27 7.4): the question module asks these through a
// port wired in internal/server, so it does not depend on work.

// QuestionRoute is the plan a worker's question belongs to.
type QuestionRoute struct {
	PlanID         ids.ID
	PlanRef        string
	WorkItemID     *ids.ID
	WorkItemRef    string
	OrchestratorID ids.ID
}

// MinQuote is the shortest quote an answer from the plan may cite: a word
// or two proves nothing about the block.
const MinQuote = 10

// Errors of the quote check.
var (
	ErrBlockNotFound = errors.New("no such block in the plan's last valid revision")
	ErrBlockNotLive  = errors.New("the block is superseded or deleted: quote its current version")
	ErrQuoteShort    = fmt.Errorf("a quote is at least %d characters", MinQuote)
	ErrQuoteMismatch = errors.New("the quote is not verbatim in the block's current text")
)

// RouteQuestion finds the running plan a worker asks in: the work item
// whose thread it is, or the plan's own thread; without a thread, the
// worker's only open item. ok is false outside a plan, for a plan that is
// not running, and for an asker who is not one of the plan's workers.
func (s *Service) RouteQuestion(ctx context.Context, asker identity.Actor, threadRootID ids.ID) (QuestionRoute, bool, error) {
	var it *Item
	var planID ids.ID
	if threadRootID != ids.Nil {
		got, err := s.Store.GetItemByThread(ctx, asker.WorkspaceID, threadRootID)
		switch {
		case err == nil:
			it, planID = &got, got.PlanID
		case !errors.Is(err, db.ErrNotFound):
			return QuestionRoute{}, false, err
		}
	}
	if it == nil {
		items, err := s.Store.ItemsOf(ctx, asker.WorkspaceID, asker.ID)
		if err != nil {
			return QuestionRoute{}, false, err
		}
		if threadRootID == ids.Nil && len(items) == 1 {
			it, planID = &items[0], items[0].PlanID
		} else {
			// The plan's own thread: one of the asker's plans.
			for i := range items {
				p, err := s.Plans.Get(ctx, asker, items[i].PlanID)
				if err == nil && threadRootID != ids.Nil && p.ThreadRootID == threadRootID {
					planID = p.ID
					break
				}
			}
		}
	}
	if planID == ids.Nil {
		return QuestionRoute{}, false, nil
	}
	r, err := s.Store.GetRun(ctx, asker.WorkspaceID, planID)
	if errors.Is(err, db.ErrNotFound) {
		return QuestionRoute{}, false, nil
	}
	if err != nil {
		return QuestionRoute{}, false, err
	}
	if !r.HasWorker(asker.ID) || r.OrchestratorID == asker.ID {
		return QuestionRoute{}, false, nil
	}
	p, err := s.Plans.Get(ctx, asker, planID)
	if err != nil {
		return QuestionRoute{}, false, err
	}
	if !p.Running() {
		return QuestionRoute{}, false, nil
	}
	out := QuestionRoute{PlanID: p.ID, PlanRef: p.Ref(), OrchestratorID: r.OrchestratorID}
	if it != nil {
		id := it.ID
		out.WorkItemID, out.WorkItemRef = &id, Ref(p.Number, it.Number)
	}
	return out, true, nil
}

// QuoteBlock checks an answer's reference: block is a block id, a K/E ref
// or a display number (4.2, §4.2) of the plan's last valid revision; the
// block must be live and contain quote verbatim (whitespace runs count as
// one space). It returns the block's id and display number.
func (s *Service) QuoteBlock(ctx context.Context, by identity.Actor, planID ids.ID, block, quote string) (string, string, error) {
	if utf8.RuneCountInString(strings.TrimSpace(quote)) < MinQuote {
		return "", "", ErrQuoteShort
	}
	d, err := s.Plans.Read(ctx, by, planID)
	if err != nil {
		return "", "", err
	}
	b, ok := findBlock(d.Doc, block)
	if !ok {
		return "", "", fmt.Errorf("%w: %s", ErrBlockNotFound, block)
	}
	if !b.Live() {
		return "", "", fmt.Errorf("%w (§%s)", ErrBlockNotLive, b.Number)
	}
	if !strings.Contains(squash(b.Text), squash(quote)) {
		return "", "", fmt.Errorf("%w (§%s)", ErrQuoteMismatch, b.Number)
	}
	return b.ID, b.Number, nil
}

func findBlock(d planfile.Doc, ref string) (planfile.Block, bool) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "§")
	for _, b := range d.Blocks {
		if strings.EqualFold(b.ID, ref) {
			return b, true
		}
	}
	// A ref or number may repeat for superseded blocks: prefer the live one.
	var found *planfile.Block
	for i, b := range d.Blocks {
		if (b.Ref != "" && strings.EqualFold(b.Ref, ref)) || b.Number == ref {
			if b.Live() {
				return b, true
			}
			if found == nil {
				found = &d.Blocks[i]
			}
		}
	}
	if found != nil {
		return *found, true
	}
	return planfile.Block{}, false
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// Question event types and fields the work module reacts to; the question
// module's own constants are not imported to keep work free of it.
const (
	questionAsked     = "question.asked"
	questionAnswered  = "question.answered"
	questionWithdrawn = "question.withdrawn"
	questionExpired   = "question.expired"
)

type questionEvent struct {
	WorkItemID string `json:"work_item_id"`
	MergedInto string `json:"merged_into"`
}

// onQuestion keeps an item's open_questions current (7.4/7): a question
// asked from the item's thread opens one, its answer, withdrawal or
// expiry closes it.
func (s *Service) onQuestion(ctx context.Context, ev eventlog.Event) error {
	var p questionEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.WorkItemID == "" {
		return nil
	}
	id, err := ids.Parse(p.WorkItemID)
	if err != nil {
		return nil
	}
	delta := -1
	if ev.Type == questionAsked {
		delta = 1
	}
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		it, err := s.Store.GetItem(ctx, ev.WorkspaceID, id)
		if errors.Is(err, db.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		it.OpenQuestions = max(0, it.OpenQuestions+delta)
		it.UpdatedAt = s.Clock.Now()
		return nil, s.Store.UpdateItem(ctx, &it)
	})
}
