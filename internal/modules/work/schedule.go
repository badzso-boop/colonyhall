// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/ids"
)

// Assign is work_assign: the orchestrator (or a human) names the worker
// for a new item. The scheduler assigns it when it can (its dependencies
// are integrated, its areas are free, the worker has room).
func (s *Service) Assign(ctx context.Context, by identity.Actor, itemRef string, planID, workerID ids.ID) (Item, error) {
	it, p, err := s.FindItem(ctx, by, itemRef, planID)
	if err != nil {
		return Item{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Item{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Item{}, err
	}
	if it.State != StateNew {
		return Item{}, ErrState
	}
	if !r.HasWorker(workerID) {
		return Item{}, ErrWorkerInvalid
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		it.AssigneeID, it.UpdatedAt = &workerID, s.Clock.Now()
		if err := s.Store.UpdateItem(ctx, &it); err != nil {
			return nil, err
		}
		if err := s.log(ctx, by, it, KindUpdated, "", "", "preferred worker set", nil); err != nil {
			return nil, err
		}
		if p.State != plans.StateInProgress {
			return nil, nil
		}
		evs, err := s.schedule(ctx, p, r, by)
		if err != nil {
			return nil, err
		}
		it, err = s.Store.GetItem(ctx, by.WorkspaceID, it.ID)
		return evs, err
	})
	return it, err
}

// schedule assigns the plan's ready items to free workers (7.2): an item
// is ready when it is new and every dependency is integrated; at most
// Parallelism items keep workers busy; an item waits while an item of any
// plan holds an overlapping area of the same project; the order is wave,
// then size (S first), then number. The budget-pacing gate of part 18
// comes in here (gate).
func (s *Service) schedule(ctx context.Context, p plans.Plan, r Run, by identity.Actor) ([]eventlog.Event, error) {
	if p.State != plans.StateInProgress || r.BreakdownState != BreakdownApproved {
		return nil, nil
	}
	items, err := s.Store.ListItems(ctx, r.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	active, err := s.Store.ActiveItems(ctx, r.WorkspaceID)
	if err != nil {
		return nil, err
	}
	byID := map[ids.ID]Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	busyIn := map[ids.ID]int{} // worker -> busy items (any plan)
	running := 0
	for _, it := range active {
		if it.Busy() && it.AssigneeID != nil {
			busyIn[*it.AssigneeID]++
			if it.PlanID == p.ID {
				running++
			}
		}
	}
	var ready []Item
	for _, it := range items {
		if it.State != StateNew {
			continue
		}
		ok := true
		for _, d := range it.DependsOn {
			if dep, found := byID[d]; found && dep.State != StateIntegrated && dep.State != StateCancelled {
				ok = false
				break
			}
		}
		if ok {
			ready = append(ready, it)
		}
	}
	sort.SliceStable(ready, func(i, j int) bool {
		a, b := ready[i], ready[j]
		if a.Wave != b.Wave {
			return a.Wave < b.Wave
		}
		if a.Size != b.Size {
			return a.Size == SizeS
		}
		return a.Number < b.Number
	})
	sPct, mPct := s.estimateSizeCosts(ctx, r.WorkspaceID, items)
	var evs []eventlog.Event
	for _, it := range ready {
		if running >= r.Parallelism {
			break
		}
		if s.areaTaken(it, active) {
			continue
		}
		worker, ok, waitReason, waitUntil, err := s.pickWorkerWithBudget(ctx, p, r, it, ready, busyIn, sPct, mPct)
		if err != nil {
			return nil, err
		}
		if !ok {
			if waitReason != it.BudgetWaitReason || !samePtrTime(waitUntil, it.BudgetWaitUntil) {
				prevReason := it.BudgetWaitReason
				it.BudgetWaitReason, it.BudgetWaitUntil, it.UpdatedAt = waitReason, waitUntil, s.Clock.Now()
				if err := s.Store.UpdateItem(ctx, &it); err != nil {
					return nil, err
				}
				if waitReason != WaitNone && prevReason == WaitNone {
					wsB, _ := s.getWorkspaceBudget(ctx, r.WorkspaceID)
					_ = s.Store.AddBudgetDaily(ctx, BudgetDaily{
						ID:          s.IDs.New(),
						WorkspaceID: r.WorkspaceID,
						Day:         LocalDay(s.Clock.Now(), BudgetLocation(wsB.Timezone)),
						AccountKey:  "_all",
						PlanKey:     p.ID,
						PlanID:      &p.ID,
						WaitedItems: 1,
						UpdatedAt:   s.Clock.Now(),
					})
				}
			}
			continue
		}
		it.BudgetWaitReason, it.BudgetWaitUntil = WaitNone, nil
		ev, err := s.assign(ctx, p, r, it, worker, by)
		if err != nil {
			return nil, err
		}
		evs = append(evs, ev...)
		busyIn[worker.ID]++
		running++
		it.State = StateAssigned
		active = append(active, it)
	}
	return evs, nil
}

func samePtrTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func sameProject(a, b Item) bool {
	if a.ProjectID == nil || b.ProjectID == nil {
		return a.ProjectID == nil && b.ProjectID == nil
	}
	return *a.ProjectID == *b.ProjectID
}

func (s *Service) areaTaken(it Item, active []Item) bool {
	for _, o := range active {
		if o.ID != it.ID && o.HoldsAreas() && sameProject(it, o) && AreasOverlap(it.Areas, o.Areas) {
			return true
		}
	}
	return false
}

// assign gives the item to the worker: its branch, the rules version in
// force, and its own thread with the task frame (8), which wakes the worker.
func (s *Service) assign(ctx context.Context, p plans.Plan, r Run, it Item, worker identity.Actor, by identity.Actor) ([]eventlog.Event, error) {
	now := s.Clock.Now()
	from := it.State
	it.State, it.AssigneeID, it.AssignedAt, it.UpdatedAt = StateAssigned, &worker.ID, &now, now
	it.Branch = TaskBranch(worker.Handle, p.Number, it.Number, it.Title)
	frame, version, err := s.frame(ctx, by, p, r, it, worker)
	if err != nil {
		return nil, err
	}
	it.RulesVersion = version
	m, err := s.Conversation.PostSystemMessage(ctx, r.WorkspaceID, p.ChannelID, ids.Nil, r.ApprovedBy, frame, nil)
	if err != nil {
		return nil, err
	}
	it.ThreadRootID = &m.ID
	if err := s.Store.UpdateItem(ctx, &it); err != nil {
		return nil, err
	}
	if err := s.wake(ctx, r, m, r.ApprovedBy, worker.ID); err != nil {
		return nil, err
	}
	if err := s.log(ctx, by, it, KindState, from, StateAssigned, "assigned to @"+worker.Handle, nil); err != nil {
		return nil, err
	}
	ev, err := s.itemEvent(by, EventAssigned, p, it, from)
	return []eventlog.Event{ev}, err
}

// frame is the task frame the worker starts from (8): the description,
// the cited blocks' text, the rules sections of the version in force, the
// branch and the Definition of Done. The guard puts it in a
// <colonyhall_message> frame: it is data.
func (s *Service) frame(ctx context.Context, by identity.Actor, p plans.Plan, r Run, it Item, worker identity.Actor) (string, *int, error) {
	var sb strings.Builder
	orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
	if err != nil {
		return "", nil, err
	}
	fmt.Fprintf(&sb, "@%s %s is yours: %s\n", worker.Handle, Ref(p.Number, it.Number), it.Title)
	fmt.Fprintf(&sb, "Plan: %s %s (%s). Size: %s. Branch: %s (push only there).\n", p.Ref(), p.Title, p.FilePath, it.Size, it.Branch)
	if len(it.Areas) > 0 {
		fmt.Fprintf(&sb, "Areas (touch nothing else): %s\n", strings.Join(it.Areas, ", "))
	}
	steps := "review"
	if !it.SkipTest && it.TestKind != "" {
		steps += ", test: " + it.TestKind
	}
	if it.Environment != "" {
		steps += ", environment: " + it.Environment
	}
	fmt.Fprintf(&sb, "Steps after you: %s.\n", steps)
	if it.Description != "" {
		fmt.Fprintf(&sb, "\n## Task\n%s\n", it.Description)
	}
	if len(it.Refs) > 0 {
		sb.WriteString("\n## Plan blocks\n")
		doc, err := s.Plans.Read(ctx, by, p.ID)
		if err != nil {
			return "", nil, err
		}
		for _, ref := range it.Refs {
			b, ok := doc.Doc.Find(ref)
			if !ok {
				continue
			}
			label := "§" + b.Number
			if b.Ref != "" {
				label = b.Ref + " (" + label + ")"
			}
			fmt.Fprintf(&sb, "### %s\n%s\n", label, b.Text)
		}
	}
	if it.Kind == ItemDocs {
		if err := s.docsFrame(ctx, by, p, it, &sb); err != nil {
			return "", nil, err
		}
	}
	var version *int
	if it.ProjectID != nil {
		keys := append([]string(nil), it.RuleSections...)
		v, err := s.Projects.Rules(ctx, by, *it.ProjectID, 0, nil)
		if err == nil {
			n := v.Version
			version = &n
			sections := v.Select(append(keys, "definition_of_done", "Definition of Done"))
			if len(sections) > 0 {
				fmt.Fprintf(&sb, "\n## Project rules (version %d)\n", v.Version)
				for _, sec := range sections {
					fmt.Fprintf(&sb, "### %s\n%s\n", sec.Title, sec.Body)
				}
			}
		} else if !errors.Is(err, projects.ErrVersionNotFound) {
			return "", nil, err
		}
	}
	var project *projects.Project
	if it.ProjectID != nil && it.Kind != ItemDocs {
		if pr, err := s.Projects.Get(ctx, by, *it.ProjectID); err == nil {
			project = &pr
		}
	}
	finish := "Finish with work_submit: a summary, the Definition of Done checklist, " +
		"the pushed commit and a passed local test run (test_run): " + testRunHint(project)
	switch {
	case it.Kind == ItemDocs:
		finish = "Finish with work_submit: a summary, the Definition of Done checklist, the pushed commit, " +
			"the files you changed (files) and where the code deviates from the plan (deviations)"
	case r.DocumenterID != nil:
		finish += ", and doc_impact: one line on what changed for users, the API or operations (or \"none\")"
	}
	fmt.Fprintf(&sb, "\nStart with work_start(task=%q). Ask @%s (not a human) when the plan does not answer you; "+
		"if you cannot go on, work_block. %s.", Ref(p.Number, it.Number), orch.Handle, finish)
	out := sb.String()
	if len(out) > maxFrame {
		out = out[:maxFrame-60] + "\n…(cut; read the rest with plan_read and project_rules)"
	}
	return out, version, nil
}

// testRunHint tells the worker how to make the local test run work_submit
// wants (docs/27 §10.5): the exact `colony test` line for its project, run
// in its worktree. The guard gives the run COLONY_SERVER and COLONY_TOKEN,
// so the run is uploaded as the agent; colony test ends with "run <id>".
// The project's unit test command is preferred, since its format gives
// per-test results; otherwise ci_quick with raw output.
func testRunHint(pr *projects.Project) string {
	const tail = " in your worktree; its last line ends with \"run <id>\": pass that id as test_run " +
		"(the guard sets COLONY_SERVER and COLONY_TOKEN, so the run is recorded as you)"
	if pr == nil {
		return "`colony test -level unit -- <the project's ci_quick>`" + tail
	}
	args := "colony test -level unit -project " + pr.ID.String()
	cmd := strings.TrimSpace(pr.Commands["ci_quick"])
	for _, tc := range pr.TestCommands {
		if tc.Level == "unit" && strings.TrimSpace(tc.Command) != "" {
			cmd = strings.TrimSpace(tc.Command)
			if tc.Format != "" && tc.Format != "raw" {
				args += " -format " + tc.Format
			}
			break
		}
	}
	if cmd == "" {
		cmd = "<the project's ci_quick>"
	}
	return "`" + args + " -- " + cmd + "`" + tail
}
