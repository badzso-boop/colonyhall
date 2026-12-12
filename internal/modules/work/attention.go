// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"fmt"
	"time"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/ptr"
)

// Attention kinds: the work module's cards in "Needs your attention"
// (12.4). The REST kinds use the same strings.
const (
	AttentionBreakdown   = "breakdown_proposed"
	AttentionPaused      = "plan_paused"
	AttentionFinalPR     = "work_final_pr"
	AttentionRounds      = "work_rounds"
	AttentionReview      = "work_review"
	AttentionTest        = "work_test"
	AttentionIntegration = "work_integration"
	AttentionBlocked     = "work_blocked"
	AttentionBudget      = "work_budget_exhausted"
	AttentionAcceptance  = "plan_acceptance"
)

// Attention is one card: a plan's (Item is nil) or one of its items'.
type Attention struct {
	Key       string // stable card id
	Kind      string
	Priority  int // 1 first
	Plan      plans.Plan
	Item      *Item
	Reason    *string // nil: the card has none
	Budget    *BudgetExhaustedAttention
	CreatedAt time.Time
}

// Attention lists the cards a person must act on in ps (12.4). It reads
// the workspace's runs and items once, not a few times per plan.
func (s *Service) Attention(ctx context.Context, by identity.Actor, ps []plans.Plan) ([]Attention, error) {
	runs, err := s.Store.ListRuns(ctx, by.WorkspaceID)
	if err != nil {
		return nil, err
	}
	all, err := s.Store.ListWorkspaceItems(ctx, by.WorkspaceID)
	if err != nil {
		return nil, err
	}
	runOf := make(map[ids.ID]Run, len(runs))
	for _, r := range runs {
		runOf[r.PlanID] = r
	}
	itemsOf := map[ids.ID][]Item{}
	for _, it := range all {
		itemsOf[it.PlanID] = append(itemsOf[it.PlanID], it)
	}
	var out []Attention
	for _, p := range ps {
		r, ok := runOf[p.ID]
		if !ok {
			continue // no "Mehet" yet: nothing of the work module's
		}
		if out, err = s.planAttention(ctx, by, p, r, itemsOf[p.ID], out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) planAttention(ctx context.Context, by identity.Actor, p plans.Plan, r Run, items []Item, out []Attention) ([]Attention, error) {
	card := func(key, kind string, prio int, at time.Time) Attention {
		return Attention{Key: key + ":" + p.ID.String(), Kind: kind, Priority: prio, Plan: p, CreatedAt: at}
	}
	if p.State == plans.StateBreakdown && r.BreakdownState == BreakdownProposed && r.BreakdownProposedAt != nil {
		out = append(out, card("breakdown", AttentionBreakdown, 2, *r.BreakdownProposedAt))
	}
	if p.State == plans.StatePaused {
		// The plan is paused (11): by the server, the supervisor or a human;
		// only a human resumes it. The reason is the last pause signal.
		c := card("paused", AttentionPaused, 1, p.UpdatedAt)
		sigs, err := s.Store.ListSignals(ctx, by.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		for i := len(sigs) - 1; i >= 0; i-- {
			if sigs[i].Pauses() {
				c.Reason = ptr.To(sigs[i].Note)
				break
			}
		}
		out = append(out, c)
	}
	if p.State == plans.StateAcceptance && r.AcceptedAt == nil {
		// The plan waits for a human's acceptance (10.4); the reason is the
		// final pull request, merged after the acceptance.
		c := card("acceptance", AttentionAcceptance, 5, p.UpdatedAt)
		if r.FinalPRURL != "" {
			c.Reason = ptr.To(r.FinalPRURL)
		}
		out = append(out, c)
	}
	if r.FinalPRURL != "" && (p.State == plans.StateInProgress || p.State == plans.StateAcceptance && r.AcceptedAt != nil) {
		// The final pull request waits for a human merge (9.2, D-27); an
		// accepted plan closes once it is merged (10.4).
		// One card per repository the plan changed (17/5).
		finals := r.FinalPRs
		if len(finals) == 0 {
			finals = []FinalPR{{URL: r.FinalPRURL, Number: r.FinalPRNumber}}
		}
		for i, f := range finals {
			if f.Merged || f.URL == "" {
				continue // merged (its card goes), or not open yet
			}
			key := "final_pr"
			if i > 0 {
				key = fmt.Sprintf("final_pr_%d", f.Number)
			}
			c := card(key, AttentionFinalPR, 7, r.UpdatedAt)
			c.Reason = ptr.To(f.URL)
			out = append(out, c)
		}
	}
	for _, it := range items {
		kind, prio := "", 4
		switch {
		case it.Rounds >= HumanFixRounds && !it.Done():
			kind, prio = AttentionRounds, 1
		case it.State == StateReview && it.ReviewerID != nil:
			continue // the plan's reviewer has it (9.1); no human card
		case it.State == StateReview:
			kind = AttentionReview
		case it.State == StateTest && it.TesterID != nil:
			continue // the plan's tester has it (10.1); no human card
		case it.State == StateTest:
			kind = AttentionTest
		case it.State == StateIntegration && it.PRNumber > 0:
			continue // the server integrates it (9.2): its pull request is open
		case it.State == StateIntegration:
			kind = AttentionIntegration
		case it.State == StateBlocked:
			kind, prio = AttentionBlocked, 5
		default:
			continue
		}
		c := Attention{Key: kind + ":" + it.ID.String(), Kind: kind, Priority: prio, Plan: p, Item: &it, CreatedAt: it.UpdatedAt}
		if it.State == StateBlocked {
			c.Reason = ptr.To(it.BlockedReason)
		}
		out = append(out, c)
	}
	if p.State == plans.StateInProgress {
		// Best effort: a failing budget read must not hide the other cards.
		if b, err := s.planBudgetAttention(ctx, by, p, items); err == nil && b != nil {
			c := card("budget", AttentionBudget, 8, b.LatestAt)
			c.Reason = ptr.To(fmt.Sprintf("%.0f/%.0f%% · %d", b.UsedPct, b.AllowancePct, b.WaitingCount))
			c.Budget = b
			out = append(out, c)
		}
	}
	return out, nil
}
