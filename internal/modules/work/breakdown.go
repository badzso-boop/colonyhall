// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"colonyhall/internal/eventlog"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/ids"
)

// Problem codes of the breakdown check (7.1).
const (
	CodeRequirementUncovered = "requirement_uncovered"
	CodeAcceptanceUncovered  = "acceptance_uncovered"
	CodeNoAcceptance         = "no_acceptance"
	CodeSize                 = "size"
	CodeDependency           = "dependency"
	CodeCycle                = "cycle"
	CodeAreaOverlap          = "area_overlap"
	CodeRef                  = "ref"
	CodeEmpty                = "empty"
	CodeDocsUncovered        = "docs_uncovered"
	CodeDocsNoDocumenter     = "docs_no_documenter"
)

// Problem is one failed check of a breakdown; Item is the item's number
// (0 for the plan as a whole).
type Problem struct {
	Item int    `json:"item,omitempty"`
	Code string `json:"code"`
	Text string `json:"text"`
}

var (
	reqRef = regexp.MustCompile(`^K\d+$`)
	accRef = regexp.MustCompile(`^E\d+$`)
	// The requirement line of an acceptance block: "- requirement: K3".
	accRequirement = regexp.MustCompile(`(?mi)^\s*[-*]?\s*(?:requirement|követelmény)\s*:\s*(K\d+(?:\s*,\s*K\d+)*)`)
)

// Waves numbers the items by their dependencies: an item with no open
// dependency is in wave 1, the others one after their latest dependency.
// Cancelled items are left out. It reports the items of a cycle.
func Waves(items []Item) (map[ids.ID]int, []int) {
	byID := map[ids.ID]Item{}
	for _, it := range items {
		if it.State != StateCancelled {
			byID[it.ID] = it
		}
	}
	wave := map[ids.ID]int{}
	state := map[ids.ID]int{} // 1: visiting, 2: done
	var cycle []int
	var visit func(id ids.ID) int
	visit = func(id ids.ID) int {
		switch state[id] {
		case 1:
			if !slices.Contains(cycle, byID[id].Number) {
				cycle = append(cycle, byID[id].Number)
			}
			return 1
		case 2:
			return wave[id]
		}
		state[id] = 1
		w := 1
		for _, d := range byID[id].DependsOn {
			if _, ok := byID[d]; !ok {
				continue
			}
			if dw := visit(d) + 1; dw > w {
				w = dw
			}
		}
		state[id], wave[id] = 2, w
		return w
	}
	keys := make([]ids.ID, 0, len(byID))
	for id := range byID {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return byID[keys[i]].Number < byID[keys[j]].Number })
	for _, id := range keys {
		visit(id)
	}
	sort.Ints(cycle)
	return wave, cycle
}

// CheckBreakdown runs the machine checks of 7.1 on a plan's live items
// before a human sees the breakdown:
//  1. every requirement (K) has an item and every acceptance (E) belongs to one;
//  2. every item has at least one E;
//  3. no L item (only S and M);
//  4. no dependency cycle, every dependency an item of the plan;
//  5. no overlapping areas within a wave;
//  6. every cited §, K and E exists and is live.
func CheckBreakdown(doc planfile.Doc, items []Item) []Problem {
	var probs []Problem
	live := make([]Item, 0, len(items))
	for _, it := range items {
		if it.State != StateCancelled {
			live = append(live, it)
		}
	}
	if len(live) == 0 {
		return []Problem{{Code: CodeEmpty, Text: "the breakdown has no work items"}}
	}
	byID := map[ids.ID]Item{}
	for _, it := range live {
		byID[it.ID] = it
	}
	// The plan's live requirements and acceptance criteria, and the
	// requirements each acceptance criterion names.
	var reqs, accs []string
	accReqs := map[string][]string{}
	for _, b := range doc.Blocks {
		if !b.Live() || b.Ref == "" {
			continue
		}
		switch {
		case b.Kind == planfile.KindRequirement && reqRef.MatchString(b.Ref):
			reqs = append(reqs, b.Ref)
		case b.Kind == planfile.KindAcceptance && accRef.MatchString(b.Ref):
			accs = append(accs, b.Ref)
			for _, m := range accRequirement.FindAllStringSubmatch(b.Text, -1) {
				for _, k := range strings.Split(m[1], ",") {
					accReqs[b.Ref] = append(accReqs[b.Ref], strings.TrimSpace(k))
				}
			}
		}
	}
	coveredK, coveredE := map[string]bool{}, map[string]bool{}
	for _, it := range live {
		hasE := false
		for _, r := range it.Refs {
			b, ok := doc.Find(r)
			if !ok || !b.Live() {
				probs = append(probs, Problem{Item: it.Number, Code: CodeRef, Text: fmt.Sprintf("%s is not a live block, K or E of the plan", r)})
				continue
			}
			if b.Kind == planfile.KindRequirement && b.Ref != "" {
				coveredK[b.Ref] = true
			}
			if b.Kind == planfile.KindAcceptance && b.Ref != "" {
				hasE, coveredE[b.Ref] = true, true
				for _, k := range accReqs[b.Ref] {
					coveredK[k] = true
				}
			}
		}
		if !hasE && it.Kind != ItemDocs { // a documentation item documents code items, not an E
			probs = append(probs, Problem{Item: it.Number, Code: CodeNoAcceptance, Text: "the item cites no acceptance criterion (E)"})
		}
		if !ValidSize(it.Size) {
			probs = append(probs, Problem{Item: it.Number, Code: CodeSize, Text: "the size must be S or M; split larger items"})
		}
		for _, d := range it.DependsOn {
			if _, ok := byID[d]; !ok {
				probs = append(probs, Problem{Item: it.Number, Code: CodeDependency, Text: "a dependency is not a live item of the plan"})
			}
		}
	}
	for _, k := range reqs {
		if !coveredK[k] {
			probs = append(probs, Problem{Code: CodeRequirementUncovered, Text: k + " has no work item (cite it, or an E of it)"})
		}
	}
	for _, e := range accs {
		if !coveredE[e] {
			probs = append(probs, Problem{Code: CodeAcceptanceUncovered, Text: e + " belongs to no work item"})
		}
	}
	waves, cycle := Waves(live)
	for _, n := range cycle {
		probs = append(probs, Problem{Item: n, Code: CodeCycle, Text: "the item is in a dependency cycle"})
	}
	sort.Slice(live, func(i, j int) bool { return live[i].Number < live[j].Number })
	for i, a := range live {
		for _, b := range live[i+1:] {
			if waves[a.ID] == waves[b.ID] && AreasOverlap(a.Areas, b.Areas) {
				probs = append(probs, Problem{Item: b.Number, Code: CodeAreaOverlap,
					Text: fmt.Sprintf("its areas overlap item %d's in wave %d: make one depend on the other", a.Number, waves[a.ID])})
			}
		}
	}
	return probs
}

// CheckDocs is the documentation check of a breakdown (9.5): with a
// documenter every live code item is documented by a documentation item
// that depends on it, directly or through other items (one per wave, or
// one final item); without one there is no documentation item.
func CheckDocs(items []Item, hasDocumenter bool) []Problem {
	byID := map[ids.ID]Item{}
	var docs, code []Item
	for _, it := range items {
		if it.State == StateCancelled {
			continue
		}
		byID[it.ID] = it
		if it.Kind == ItemDocs {
			docs = append(docs, it)
		} else {
			code = append(code, it)
		}
	}
	if !hasDocumenter {
		var probs []Problem
		for _, d := range docs {
			probs = append(probs, Problem{Item: d.Number, Code: CodeDocsNoDocumenter, Text: "a documentation item needs the plan's documenter"})
		}
		return probs
	}
	covered := map[ids.ID]bool{}
	var walk func(id ids.ID, seen map[ids.ID]bool)
	walk = func(id ids.ID, seen map[ids.ID]bool) {
		for _, d := range byID[id].DependsOn {
			if _, ok := byID[d]; ok && !seen[d] {
				seen[d], covered[d] = true, true
				walk(d, seen)
			}
		}
	}
	for _, d := range docs {
		walk(d.ID, map[ids.ID]bool{d.ID: true})
	}
	var probs []Problem
	for _, c := range code {
		if !covered[c.ID] {
			probs = append(probs, Problem{Item: c.Number, Code: CodeDocsUncovered,
				Text: "no documentation item depends on it: add one (kind docs) for its wave, or a final one"})
		}
	}
	sort.Slice(probs, func(i, j int) bool { return probs[i].Item < probs[j].Item })
	return probs
}

// BreakdownError carries the problems of a breakdown the checks refused.
type BreakdownError struct{ Problems []Problem }

func (e *BreakdownError) Error() string {
	parts := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		if p.Item > 0 {
			parts = append(parts, fmt.Sprintf("item %d: %s", p.Item, p.Text))
		} else {
			parts = append(parts, p.Text)
		}
	}
	return ErrBreakdownProblems.Error() + ": " + strings.Join(parts, "; ")
}
func (e *BreakdownError) Unwrap() error { return ErrBreakdownProblems }

// Breakdown is a plan's items in waves, for the approval card.
type Breakdown struct {
	Run   Run
	Items []Item
	Waves int
}

// SubmitBreakdown is the orchestrator's "the breakdown is done": the
// machine checks of 7.1 run; a failing breakdown goes back with the list,
// a passing one waits for a human (or is approved at once when the "Mehet"
// said no approval is needed).
func (s *Service) SubmitBreakdown(ctx context.Context, by identity.Actor, planRef string) (Breakdown, error) {
	p, err := s.Plans.Find(ctx, by, planRef)
	if err != nil {
		return Breakdown{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Breakdown{}, err
	}
	if err := orchestrates(by, r); err != nil {
		return Breakdown{}, err
	}
	if p.State != plans.StateBreakdown || r.BreakdownState != BreakdownOpen {
		return Breakdown{}, ErrBreakdownState
	}
	doc, err := s.Plans.Read(ctx, by, p.ID)
	if err != nil {
		return Breakdown{}, err
	}
	items, err := s.Store.ListItems(ctx, by.WorkspaceID, p.ID)
	if err != nil {
		return Breakdown{}, err
	}
	if probs := append(CheckBreakdown(doc.Doc, items), CheckDocs(items, r.DocumenterID != nil)...); len(probs) > 0 {
		return Breakdown{}, &BreakdownError{Problems: probs}
	}
	waves, _ := Waves(items)
	maxWave := 0
	var out Breakdown
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		for i := range items {
			if w := waves[items[i].ID]; w > 0 && w != items[i].Wave {
				items[i].Wave = w
				if err := s.Store.UpdateItem(ctx, &items[i]); err != nil {
					return nil, err
				}
			}
			if items[i].State != StateCancelled && items[i].Wave > maxWave {
				maxWave = items[i].Wave
			}
		}
		now := s.Clock.Now()
		r.BreakdownState, r.BreakdownProposedAt, r.BreakdownNote, r.UpdatedAt = BreakdownProposed, &now, "", now
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventBreakdownProposed, p, r, "")
		if err != nil {
			return nil, err
		}
		evs := []eventlog.Event{ev}
		live := 0
		for _, it := range items {
			if it.State != StateCancelled {
				live++
			}
		}
		body := fmt.Sprintf("Breakdown %s: %d work items, %d waves.", p.Ref(), live, maxWave)
		sup := fmt.Sprintf("The breakdown of %s was submitted (%d work items): check the items against the plan's goals and its "+
			"\"Non-goals\" section (work_list %s, plan_read %s). Does an item reach outside the plan?", p.Ref(), live, p.Ref(), p.Ref())
		if err := s.wakeSupervisor(ctx, r, p, p.ThreadRootID, sup); err != nil {
			return nil, err
		}
		if r.ApproveBreakdown {
			body += " Waiting for a human's approval."
			if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body); err != nil {
				return nil, err
			}
			return evs, nil
		}
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, ids.Nil, body); err != nil {
			return nil, err
		}
		more, err := s.approve(ctx, by, &p, &r)
		return append(evs, more...), err
	})
	out.Run, out.Items, out.Waves = r, items, maxWave
	return out, err
}

func (s *Service) approve(ctx context.Context, by identity.Actor, p *plans.Plan, r *Run) ([]eventlog.Event, error) {
	now := s.Clock.Now()
	r.BreakdownState, r.BreakdownApprovedBy, r.BreakdownApprovedAt, r.UpdatedAt = BreakdownApproved, &by.ID, &now, now
	if err := s.Store.UpdateRun(ctx, r); err != nil {
		return nil, err
	}
	np, err := s.Plans.Advance(ctx, by, p.ID, plans.StateBreakdown, plans.StateInProgress)
	if err != nil {
		return nil, err
	}
	*p = np
	ev, err := s.runEvent(by, EventBreakdownDecided, *p, *r, "")
	if err != nil {
		return nil, err
	}
	more, err := s.schedule(ctx, *p, *r, by)
	return append([]eventlog.Event{ev}, more...), err
}

// DecideBreakdown is the human's answer to the breakdown card: approve
// starts the assignment; a change request goes back to the orchestrator.
func (s *Service) DecideBreakdown(ctx context.Context, by identity.Actor, planID ids.ID, approve bool, note string) (Run, error) {
	if err := by.CanWriteAsHuman(); err != nil {
		return Run{}, err
	}
	note = strings.TrimSpace(note)
	if len(note) > MaxNote || (!approve && note == "") {
		return Run{}, ErrInvalid
	}
	p, err := s.Plans.Get(ctx, by, planID)
	if err != nil {
		return Run{}, err
	}
	r, err := s.GetRun(ctx, by, p.ID)
	if err != nil {
		return Run{}, err
	}
	if p.State != plans.StateBreakdown || r.BreakdownState != BreakdownProposed {
		return Run{}, ErrBreakdownState
	}
	err = s.inTx(ctx, func(ctx context.Context) ([]eventlog.Event, error) {
		if approve {
			return s.approve(ctx, by, &p, &r)
		}
		now := s.Clock.Now()
		r.BreakdownState, r.BreakdownProposedAt, r.BreakdownNote, r.UpdatedAt = BreakdownOpen, nil, note, now
		if err := s.Store.UpdateRun(ctx, &r); err != nil {
			return nil, err
		}
		orch, err := s.Actors.ActorByID(ctx, r.OrchestratorID)
		if err != nil {
			return nil, err
		}
		body := fmt.Sprintf("@%s @%s asks for changes to the breakdown of %s:\n%s\n"+
			"Change the items (work_update, work_create, work_cancel), then call work_breakdown_submit again.",
			orch.Handle, by.Handle, p.Ref(), note)
		if err := s.post(ctx, r, p, p.ThreadRootID, by.ID, orch.ID, body); err != nil {
			return nil, err
		}
		ev, err := s.runEvent(by, EventBreakdownDecided, p, r, note)
		return []eventlog.Event{ev}, err
	})
	return r, err
}
