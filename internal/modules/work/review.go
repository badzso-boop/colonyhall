// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/ids"
)

// The code reviewer (docs/27 9.1, part 8): a submitted item goes to one of
// the plan's reviewers, who reads it with work_diff and answers with
// review_pass or review_fail, bound to the commit it looked at.

// maxBrief bounds the review brief (the server's text, not an agent's).
const maxBrief = 30000

// reviewSection is the project rules section the reviewer ticks off (6.2).
const reviewSection = "review_checklist"

// pickReviewer chooses the plan's reviewer for an item: the one that
// reviewed it before (a re-review looks only at the earlier findings and
// the new diff, 9.1), else the one with the fewest items waiting for
// review, in the "Mehet" order. false: the plan has no usable reviewer and
// a human reviews.
func (s *Service) pickReviewer(ctx context.Context, r Run, it Item) (identity.Actor, bool, error) {
	return s.pickAgent(ctx, r, r.ReviewerIDs, it.ReviewerID, it.AssigneeID, func(x Item) *ids.ID {
		if x.State == StateReview && x.ID != it.ID {
			return x.ReviewerID
		}
		return nil
	})
}

// pickAgent chooses one of candidates (the plan's reviewers or testers):
// prev when it is still one of them and usable, else the usable one with the
// fewest active items busy counts for it, in the "Mehet" order. An agent is
// usable when it is not archived or halted and is not exclude (nobody
// checks their own work, 3.3).
func (s *Service) pickAgent(ctx context.Context, r Run, candidates []ids.ID, prev, exclude *ids.ID,
	busy func(Item) *ids.ID) (identity.Actor, bool, error) {
	if len(candidates) == 0 {
		return identity.Actor{}, false, nil
	}
	usable := func(id ids.ID) (identity.Actor, bool, error) {
		a, err := s.Actors.ActorByID(ctx, id)
		if err != nil {
			return identity.Actor{}, false, err
		}
		ok := a.Kind == identity.KindAgent && a.ArchivedAt == nil && !a.Halted && (exclude == nil || *exclude != a.ID)
		return a, ok, nil
	}
	if prev != nil && slices.Contains(candidates, *prev) {
		a, ok, err := usable(*prev)
		if err != nil || ok {
			return a, ok, err
		}
	}
	active, err := s.Store.ActiveItems(ctx, r.WorkspaceID)
	if err != nil {
		return identity.Actor{}, false, err
	}
	load := map[ids.ID]int{}
	for _, x := range active {
		if id := busy(x); id != nil {
			load[*id]++
		}
	}
	var best identity.Actor
	found := false
	for _, id := range candidates {
		a, ok, err := usable(id)
		if err != nil {
			return identity.Actor{}, false, err
		}
		if ok && (!found || load[id] < load[best.ID]) {
			best, found = a, true
		}
	}
	return best, found, nil
}

// requestReview asks the reviewer in the item's thread and wakes it: the
// worker's submit reaches it through the plan's grant (14).
func (s *Service) requestReview(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, reviewer identity.Actor) error {
	ref := Ref(p.Number, it.Number)
	kind := "review"
	if it.ReviewCommit != "" {
		kind = fmt.Sprintf("re-review (review %d: check the earlier findings and the new diff only)", it.Rounds+1)
	}
	body := fmt.Sprintf("@%s %s is waiting for your %s: %s, commit %s on %s.\n"+
		"Read it with work_diff(task=%q), then answer with review_pass or review_fail and the commit you reviewed.",
		reviewer.Handle, ref, kind, it.Title, short(it.CommitSHA), it.Branch, ref)
	return s.post(ctx, r, p, s.thread(p, it), by.ID, reviewer.ID, body)
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// rerouteReviews moves the items waiting for an archived reviewer to
// another reviewer of their plan, or to a human when none is left.
func (s *Service) rerouteReviews(ctx context.Context, by identity.Actor, reviewerID ids.ID) error {
	active, err := s.Store.ActiveItems(ctx, by.WorkspaceID)
	if err != nil {
		return err
	}
	for _, it := range active {
		if it.State != StateReview || it.ReviewerID == nil || *it.ReviewerID != reviewerID {
			continue
		}
		p, err := s.Plans.Get(ctx, by, it.PlanID)
		if err != nil {
			return err
		}
		r, err := s.Store.GetRun(ctx, by.WorkspaceID, it.PlanID)
		if err != nil {
			return err
		}
		it.ReviewerID = nil
		next, ok, err := s.pickReviewer(ctx, r, it)
		if err != nil {
			return err
		}
		note := "the reviewer was deleted: a human reviews"
		if ok {
			it.ReviewerID = &next.ID
			note = "the reviewer was deleted: @" + next.Handle + " reviews"
		}
		it.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, &it); err != nil {
			return err
		}
		if err := s.log(ctx, by, it, KindUpdated, "", "", note, nil); err != nil {
			return err
		}
		if ok {
			if err := s.requestReview(ctx, by, p, r, it, next); err != nil {
				return err
			}
		}
	}
	return nil
}

// Brief is work_diff: what the reviewer reads (9.1). The task, the plan
// blocks it cites, the project's review checklist and the rules sections of
// the item, the worker's summary and checklist, the local test run, the
// earlier findings on a re-review, and how to get the diff: the server
// holds no checkout, so the reviewer runs git in the project's checkout on
// its own machine (the branch is pushed, 9.3). The guard frames it as data.
func (s *Service) Brief(ctx context.Context, by identity.Actor, ref string) (string, error) {
	if err := by.CanWrite(); err != nil {
		return "", err
	}
	it, p, err := s.FindItem(ctx, by, ref, ids.Nil)
	if err != nil {
		return "", err
	}
	if it.CommitSHA == "" {
		return "", ErrState // nothing was submitted yet
	}
	var sb strings.Builder
	iref := Ref(p.Number, it.Number)
	fmt.Fprintf(&sb, "%s %s [%s]\nPlan: %s %s (%s).\n", iref, it.Title, it.State, p.Ref(), p.Title, p.FilePath)
	if it.AssigneeID != nil {
		if w, err := s.Actors.ActorByID(ctx, *it.AssigneeID); err == nil {
			fmt.Fprintf(&sb, "Worker: @%s. ", w.Handle)
		}
	}
	fmt.Fprintf(&sb, "Branch: %s. Commit: %s.\n", it.Branch, it.CommitSHA)
	if len(it.Areas) > 0 {
		fmt.Fprintf(&sb, "Areas (the diff must stay inside): %s\n", strings.Join(it.Areas, ", "))
	}

	base := "main"
	var rules *projects.RulesVersion
	if it.ProjectID != nil {
		if pr, err := s.Projects.Resolve(ctx, by, it.ProjectID.String()); err == nil {
			if len(pr.Repos) > 0 && pr.Repos[0].DefaultBranch != "" {
				base = pr.Repos[0].DefaultBranch
			}
		} else if !errors.Is(err, projects.ErrNotFound) {
			return "", err
		}
		v, err := s.Projects.Rules(ctx, by, *it.ProjectID, 0, nil)
		if err == nil {
			rules = &v
		} else if !errors.Is(err, projects.ErrVersionNotFound) {
			return "", err
		}
	}

	sb.WriteString("\n## Diff\nIn the project's checkout on your machine (read only, do not check out or commit):\n")
	fmt.Fprintf(&sb, "    git fetch origin %s\n", it.Branch)
	if it.ReviewCommit != "" && it.ReviewCommit != it.CommitSHA {
		fmt.Fprintf(&sb, "This is a re-review (review %d): look at the earlier findings and this diff only:\n", it.Rounds+1)
		fmt.Fprintf(&sb, "    git diff %s %s\n", it.ReviewCommit, it.CommitSHA)
		fmt.Fprintf(&sb, "The whole change, if you need it: git diff origin/%s...%s\n", base, it.CommitSHA)
	} else {
		fmt.Fprintf(&sb, "    git diff origin/%s...%s\n", base, it.CommitSHA)
	}

	if it.Description != "" {
		fmt.Fprintf(&sb, "\n## Task\n%s\n", it.Description)
	}
	if len(it.Refs) > 0 {
		doc, err := s.Plans.Read(ctx, by, p.ID)
		if err != nil {
			return "", err
		}
		sb.WriteString("\n## Plan blocks (check every cited K and E)\n")
		for _, r := range it.Refs {
			b, ok := doc.Doc.Find(r)
			if !ok {
				fmt.Fprintf(&sb, "### %s\n(not found in the plan)\n", r)
				continue
			}
			label := "§" + b.Number
			if b.Ref != "" {
				label = b.Ref + " (" + label + ")"
			}
			fmt.Fprintf(&sb, "### %s\n%s\n", label, b.Text)
		}
	}
	if rules != nil {
		secs := rules.Select(append([]string{reviewSection, "Review checklist"}, it.RuleSections...))
		if len(secs) > 0 {
			fmt.Fprintf(&sb, "\n## Project rules (version %d)\n", rules.Version)
			for _, sec := range secs {
				fmt.Fprintf(&sb, "### %s\n%s\n", sec.Title, sec.Body)
			}
		}
	}
	if it.Summary != "" {
		fmt.Fprintf(&sb, "\n## The worker's summary\n%s\n", it.Summary)
	}
	if len(it.Checklist) > 0 {
		sb.WriteString("\n## Definition of Done (the worker's checklist)\n")
		for _, c := range it.Checklist {
			fmt.Fprintf(&sb, "- [%s] %s", c.Status, c.Item)
			if c.Note != "" {
				fmt.Fprintf(&sb, " (%s)", c.Note)
			}
			sb.WriteByte('\n')
		}
	}
	if it.TestRunID != nil {
		if tr, err := s.TestRuns.Get(ctx, by, *it.TestRunID); err == nil {
			fmt.Fprintf(&sb, "\n## Local test run %s\n%s, level %s, commit %s: %d passed, %d failed, %d skipped, %d flaky of %d. Command: %s\n",
				tr.ID, tr.Status, tr.Level, short(tr.Commit), tr.Counts.Passed, tr.Counts.Failed, tr.Counts.Skipped,
				tr.Counts.Flaky, tr.Counts.Total, tr.Command)
		}
	}
	if it.ReviewCommit != "" && len(it.Findings) > 0 {
		fmt.Fprintf(&sb, "\n## Findings of the review of %s\n", short(it.ReviewCommit))
		for _, f := range it.Findings {
			loc := f.File
			if f.Line > 0 {
				loc += ":" + strconv.Itoa(f.Line)
			}
			fmt.Fprintf(&sb, "- [%s] %s %s", f.Severity, loc, f.Reason)
			if f.Ref != "" {
				fmt.Fprintf(&sb, " (%s)", f.Ref)
			}
			sb.WriteByte('\n')
		}
	}
	fmt.Fprintf(&sb, "\n## Check (9.1)\n"+
		"1. Scope: the diff stays inside the item's areas.\n"+
		"2. Every cited K and E is done.\n"+
		"3. The project rules above.\n"+
		"4. New behaviour has a test.\n"+
		"5. No secret, no hard-coded user-facing text, no obvious security hole.\n"+
		"A test that failed once and passed on a re-run of the same commit is flaky: note it, it is not a failure (10.5).\n"+
		"Answer with review_pass(task=%q, commit=%q, notes) or review_fail(task=%q, commit=%q, findings): "+
		"a finding is file, line, severity blocking or suggested, reason and a reference (a rule or a § of the plan). "+
		"Only blocking findings send the item back; suggestions go into the pull request description.",
		iref, short(it.CommitSHA), iref, short(it.CommitSHA))
	out := sb.String()
	if len(out) > maxBrief {
		out = out[:maxBrief-60] + "\n…(cut; read the rest with plan_read and project_rules)"
	}
	return out, nil
}
