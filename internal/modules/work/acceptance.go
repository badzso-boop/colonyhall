// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

// The acceptance (docs/27 10.4, 4.1): once the plan branch passed its
// integration test (or the plan has no tester), a human goes through the
// plan's E points and accepts the plan or sends it back. A send-back moves
// the plan back to in progress, and the orchestrator breaks the failed
// points into fix items; an accepted plan closes once its final pull
// request is merged, or at once when there is none to watch.

// Limits of an acceptance.
const (
	MaxAcceptancePoints = 100
	MaxPointRef         = 20
	MaxPointNote        = 2000
	// AcceptedBatch is how many accepted plans one loop round looks at.
	AcceptedBatch = 100
)

// Events of the acceptance.
const (
	EventPlanAccepted = "work.plan_accepted"
	EventPlanSentBack = "work.plan_sent_back"
	EventPlanClosed   = "work.plan_closed"
)

// AcceptanceInput is a human's decision: Accept, or send back with the
// points that failed (OK false) and their notes.
type AcceptanceInput struct {
	Accept bool
	Note   string
	Points []AcceptancePoint
}

// cleanAcceptance trims and bounds the decision; an acceptance has no
// failed point, and a send-back needs a failed point or a note.
func cleanAcceptance(in *AcceptanceInput) bool {
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > MaxNote || len(in.Points) > MaxAcceptancePoints {
		return false
	}
	seen := map[string]bool{}
	failed := 0
	for i := range in.Points {
		pt := &in.Points[i]
		pt.Ref, pt.Note = strings.TrimSpace(pt.Ref), strings.TrimSpace(pt.Note)
		if pt.Ref == "" || utf8.RuneCountInString(pt.Ref) > MaxPointRef || utf8.RuneCountInString(pt.Note) > MaxPointNote || seen[pt.Ref] {
			return false
		}
		seen[pt.Ref] = true
		if !pt.OK {
			failed++
		}
	}
	if in.Accept {
		return failed == 0
	}
	return failed > 0 || in.Note != ""
}

// Accept records a human's acceptance decision on a plan waiting for it.
func (s *Service) Accept(ctx context.Context, by identity.Actor, planID ids.ID, in AcceptanceInput) (Acceptance, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return Acceptance{}, err
	}
	if !cleanAcceptance(&in) {
		return Acceptance{}, ErrInvalid
	}
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return Acceptance{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Acceptance{}, err
	}
	if p.State != plans.StateAcceptance || r.AcceptedAt != nil {
		return Acceptance{}, ErrPlanState
	}
	// Outside the transaction: the provider call. A merged (or unwatched)
	// final pull request closes the plan with the acceptance.
	merged, _ := s.finalMerged(ctx, by, p, r)
	closeNow := in.Accept && merged
	var out Acceptance
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		r, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		if r.AcceptedAt != nil {
			return nil, ErrPlanState
		}
		now := s.Clock.Now()
		out = Acceptance{ID: s.IDs.New(), WorkspaceID: p.WorkspaceID, PlanID: p.ID, DecidedBy: by.ID, Accept: in.Accept,
			Note: in.Note, Points: in.Points, CreatedAt: now}
		if out.Points == nil {
			out.Points = []AcceptancePoint{}
		}
		if err := s.Store.InsertAcceptance(ctx, out); err != nil {
			return nil, err
		}
		if !in.Accept {
			return s.sendBackPlan(ctx, by, p, r, out)
		}
		r.AcceptedAt, r.AcceptedBy, r.UpdatedAt = &now, &by.ID, now
		body := fmt.Sprintf("%s is accepted by @%s; it closes once the final pull request is merged: %s", p.Ref(), by.Handle, finalURLs(r))
		if len(r.FinalPRs) > 1 {
			body = fmt.Sprintf("%s is accepted by @%s; it closes once every final pull request is merged: %s", p.Ref(), by.Handle, finalURLs(r))
		}
		if closeNow {
			r.ClosedAt = &now
			body = fmt.Sprintf("%s is accepted by @%s and closed.", p.Ref(), by.Handle)
		}
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventPlanAccepted, p, r, in.Note)
		if err != nil || !closeNow {
			return []eventlog.Event{ev}, err
		}
		closed, err := s.closePlan(ctx, by, p, r)
		return append([]eventlog.Event{ev}, closed...), err
	})
	return out, err
}

// sendBackPlan moves the plan back to in progress and gives the orchestrator the
// failed points to break into fix items (10.4).
func (s *Service) sendBackPlan(ctx context.Context, by identity.Actor, p plans.Plan, r Run, a Acceptance) ([]eventlog.Event, error) {
	if _, err := s.Plans.Advance(ctx, by, p.ID, plans.StateAcceptance, plans.StateInProgress); err != nil {
		return nil, planState(err)
	}
	orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
	if err != nil {
		return nil, err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "@%s @%s sent %s back from the acceptance:\n", orch.Handle, by.Handle, p.Ref())
	for _, pt := range a.Points {
		if !pt.OK {
			fmt.Fprintf(&sb, "- [%s] %s\n", pt.Ref, orDash(pt.Note))
		}
	}
	if a.Note != "" {
		sb.WriteString(a.Note + "\n")
	}
	sb.WriteString("Create fix items with work_create (refs: the E points above); once they are integrated, the plan branch is tested again.")
	if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, orch.ID, sb.String()); err != nil {
		return nil, err
	}
	ev, err := s.runEvent(by, EventPlanSentBack, p, r, a.Note)
	return []eventlog.Event{ev}, err
}

// closePlan moves an accepted plan to closed; the plan's grants end with it
// (a closed plan is not running).
func (s *Service) closePlan(ctx context.Context, by identity.Actor, p plans.Plan, r Run) ([]eventlog.Event, error) {
	if _, err := s.Plans.Advance(ctx, by, p.ID, plans.StateAcceptance, plans.StateClosed); err != nil {
		return nil, planState(err)
	}
	ev, err := s.runEvent(by, EventPlanClosed, p, r, "")
	return []eventlog.Event{ev}, err
}

func planState(err error) error {
	if errors.Is(err, plans.ErrState) {
		return ErrPlanState
	}
	return err
}

// finalMerged reports whether every final pull request of the plan is
// merged (17/5), or there is none the server can watch (no provider, or no
// final pull request opened by the server): then the human merges by hand,
// and the acceptance closes the plan. One not opened yet (number 0) is not
// merged. It also returns the final pull requests with the merged ones
// marked, for the cards.
func (s *Service) finalMerged(ctx context.Context, by identity.Actor, p plans.Plan, r Run) (bool, []FinalPR) {
	if s.Git == nil {
		return true, r.FinalPRs
	}
	if len(r.FinalPRs) == 0 {
		if r.FinalPRNumber == 0 {
			return true, nil
		}
		// A run from before 17/5: its one final pull request is in the
		// plan's project, else the last integrated item's.
		url, ok := s.legacyFinalRepo(ctx, by, p)
		if !ok {
			return true, nil
		}
		g, ok := s.Git.Repo(ctx, p.WorkspaceID, url)
		if !ok {
			return true, nil
		}
		pr, err := g.Pull(ctx, r.FinalPRNumber)
		return err == nil && pr.Merged, nil
	}
	finals := slices.Clone(r.FinalPRs)
	all := true
	for i, f := range finals {
		if f.Merged {
			continue
		}
		if f.Number == 0 {
			all = false
			continue
		}
		g, ok := s.Git.Repo(ctx, p.WorkspaceID, f.RepoURL)
		if !ok {
			continue // no longer reachable with the token: merged by hand
		}
		pr, err := g.Pull(ctx, f.Number)
		if err != nil || !pr.Merged {
			all = false
			continue
		}
		finals[i].Merged = true
	}
	return all, finals
}

// markMerged stores the final pull requests the loop saw merged, so their
// cards go while the others still wait.
func (s *Service) markMerged(ctx context.Context, p plans.Plan, finals []FinalPR) error {
	return s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		cur, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
		if err != nil {
			return nil, err
		}
		changed := false
		for i, f := range cur.FinalPRs {
			for _, m := range finals {
				if m.Merged && !f.Merged && m.RepoURL == f.RepoURL && m.Number == f.Number {
					cur.FinalPRs[i].Merged, changed = true, true
				}
			}
		}
		if !changed {
			return nil, nil
		}
		cur.UpdatedAt = s.Clock.Now()
		return nil, s.Store.UpdateRun(ctx, &cur)
	})
}

func (s *Service) legacyFinalRepo(ctx context.Context, by identity.Actor, p plans.Plan) (string, bool) {
	items, err := s.Store.ListItems(ctx, p.WorkspaceID, p.ID)
	if err != nil {
		return "", false
	}
	var last Item
	for _, it := range items {
		if it.State == StateIntegrated && it.Number > last.Number {
			last = it
		}
	}
	url, _, blocked := s.repoFor(ctx, by, p, last)
	return url, blocked == ""
}

// finalURLs are the plan's open final pull requests, for messages.
func finalURLs(r Run) string {
	if len(r.FinalPRs) == 0 {
		return r.FinalPRURL
	}
	var urls []string
	for _, f := range openFinals(r.FinalPRs) {
		urls = append(urls, f.URL)
	}
	return strings.Join(urls, ", ")
}

// Acceptances lists a plan's acceptance decisions, oldest first. Everyone in
// the workspace reads the plans.
func (s *Service) Acceptances(ctx context.Context, by identity.Actor, planID ids.ID) ([]Acceptance, error) {
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return nil, err
	}
	return s.Store.ListAcceptances(ctx, by.WorkspaceID, p.ID)
}

// CloseDue closes every accepted plan whose final pull request got merged,
// and stops watching a run whose plan left the acceptance (cancelled, or
// back to draft). It returns how many plans closed; ctx must be in system
// mode, as IntegrateDue.
func (s *Service) CloseDue(ctx context.Context, logf func(msg string, args ...any)) (int, error) {
	runs, err := s.Store.AcceptedRuns(ctx, AcceptedBatch)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range runs {
		closed, err := s.closeOne(db.WithWorkspace(ctx, r.WorkspaceID), r)
		if err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			logf("work: closing an accepted plan failed", "plan_id", r.PlanID.String(), "err", err)
			continue
		}
		if closed {
			n++
		}
	}
	return n, nil
}

// closeOne takes an accepted run's next step, as the human who accepted.
func (s *Service) closeOne(ctx context.Context, r Run) (bool, error) {
	by, err := s.Actors.ActorByID(ctx, *r.AcceptedBy)
	if err != nil {
		return false, err
	}
	p, err := s.Plans.Get(ctx, by, r.PlanID)
	if err != nil {
		return false, err
	}
	switch p.State {
	case plans.StatePaused:
		return false, nil // resumes where it was
	case plans.StateAcceptance:
		if all, finals := s.finalMerged(ctx, by, p, r); !all {
			return false, s.markMerged(ctx, p, finals)
		}
	default:
		// The plan left the acceptance another way: no longer watched; a
		// later acceptance starts over.
		return false, s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
			r, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
			if err != nil || r.AcceptedAt == nil || r.ClosedAt != nil {
				return nil, err
			}
			r.AcceptedAt, r.AcceptedBy, r.UpdatedAt = nil, nil, s.Clock.Now()
			return nil, s.Store.UpdateRun(ctx, &r)
		})
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		r, err := s.Store.GetRun(ctx, p.WorkspaceID, p.ID)
		if err != nil || r.AcceptedAt == nil || r.ClosedAt != nil {
			return nil, err
		}
		now := s.Clock.Now()
		r.ClosedAt, r.UpdatedAt = &now, now
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		body := fmt.Sprintf("%s: the final pull request is merged; the plan is closed.", p.Ref())
		if len(r.FinalPRs) > 1 {
			body = fmt.Sprintf("%s: every final pull request is merged; the plan is closed.", p.Ref())
		}
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body); err != nil {
			return nil, err
		}
		return s.closePlan(ctx, by, p, r)
	})
	return err == nil, err
}
