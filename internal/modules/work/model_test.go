// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"slices"
	"testing"

	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/ids"
)

func TestAreasOverlap(t *testing.T) {
	for _, c := range []struct {
		a, b []string
		want bool
	}{
		{[]string{"backend/src/quiz/**"}, []string{"backend/src/quiz/result.go"}, true},
		{[]string{"backend/src/quiz/**"}, []string{"backend/src/quizzes/**"}, false},
		{[]string{"migrations/"}, []string{"migrations/00083_work.sql"}, true},
		{[]string{"web/src/*.ts"}, []string{"web/src/app/App.tsx"}, true},
		{[]string{"web/src/features/plans/**"}, []string{"web/src/features/work/**"}, false},
		{[]string{"**/*.go"}, []string{"docs/x.md"}, true}, // a leading wildcard takes everything
		{nil, []string{"anything/**"}, false},
	} {
		if got := AreasOverlap(c.a, c.b); got != c.want {
			t.Errorf("AreasOverlap(%v, %v) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
	if _, ok := NormalizePattern("../etc/passwd"); ok {
		t.Error("a pattern with .. must be refused")
	}
	if p, ok := NormalizePattern("./backend\\src/"); !ok || p != "backend/src/" {
		t.Errorf("normalize: %q %v", p, ok)
	}
}

func TestCanMove(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{StateNew, StateAssigned, true},
		{StateAssigned, StateInProgress, true},
		{StateInProgress, StateReview, true},
		{StateReview, StateFix, true},
		{StateFix, StateInProgress, true},
		{StateReview, StateIntegration, true},
		{StateIntegration, StateIntegrated, true},
		{StateNew, StateReview, false},
		{StateIntegrated, StateNew, false},
		{StateCancelled, StateNew, false},
		{StateReview, StateIntegrated, false},
	} {
		if got := CanMove(c.from, c.to); got != c.want {
			t.Errorf("CanMove(%s, %s) = %v", c.from, c.to, got)
		}
	}
}

func TestTaskBranch(t *testing.T) {
	if b := TaskBranch("lab-coder-1", 12, 3, "Quiz result: API endpoint & DTO!"); b != "colony/lab-coder-1/p12-3-quiz-result-api-endpoint-dto" {
		t.Fatalf("branch: %s", b)
	}
	if b := TaskBranch("w", 1, 1, "???"); b != "colony/w/p1-1" {
		t.Fatalf("branch without a slug: %s", b)
	}
}

// doc is a plan with K1, K2 and E1 (of K1), E2 (of K2) and block 4.2.
func doc() planfile.Doc {
	return planfile.Doc{Blocks: []planfile.Block{
		{ID: "k1", Kind: planfile.KindRequirement, Ref: "K1", Number: "3.1", Text: "**K1.** Save the result."},
		{ID: "k2", Kind: planfile.KindRequirement, Ref: "K2", Number: "3.2", Text: "**K2.** List the results."},
		{ID: "p42", Kind: planfile.KindParagraph, Number: "4.2", Text: "A results table."},
		{ID: "old", Kind: planfile.KindParagraph, Number: "4.3", Text: "Old.", SupersededBy: "p42"},
		{ID: "e1", Kind: planfile.KindAcceptance, Ref: "E1", Number: "6.1", Text: "- requirement: K1\n- expected: saved"},
		{ID: "e2", Kind: planfile.KindAcceptance, Ref: "E2", Number: "6.2", Text: "- requirement: K2\n- expected: listed"},
	}}
}

func item(n int, refs []string, areas []string, deps ...ids.ID) Item {
	return Item{ID: ids.V7{}.New(), Number: n, State: StateNew, Size: SizeS, Refs: refs, Areas: areas, DependsOn: deps}
}

func codes(ps []Problem) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Code)
	}
	return out
}

func TestCheckBreakdown(t *testing.T) {
	d := doc()
	mig := item(1, []string{"E1", "§4.2"}, []string{"migrations/"})
	api := item(2, []string{"E1"}, []string{"backend/src/quiz/**"}, mig.ID)
	list := item(3, []string{"K2", "E2"}, []string{"backend/src/quiz/list.go"}, mig.ID)
	// Items 2 and 3 are both in wave 2 and their areas overlap.
	probs := CheckBreakdown(d, []Item{mig, api, list})
	if !slices.Equal(codes(probs), []string{CodeAreaOverlap}) || probs[0].Item != 3 {
		t.Fatalf("overlap within a wave: %+v", probs)
	}
	list.DependsOn = append(list.DependsOn, api.ID)
	if probs := CheckBreakdown(d, []Item{mig, api, list}); len(probs) != 0 {
		t.Fatalf("a good breakdown: %+v", probs)
	}
	waves, cycle := Waves([]Item{mig, api, list})
	if waves[mig.ID] != 1 || waves[api.ID] != 2 || waves[list.ID] != 3 || len(cycle) != 0 {
		t.Fatalf("waves: %v %v", waves, cycle)
	}

	// Every failure of 7.1 at once.
	bad := item(4, []string{"K9", "§4.3"}, nil)
	bad.Size = "L"
	loop := item(5, []string{"E1"}, nil)
	loop2 := item(6, []string{"E1"}, nil, loop.ID)
	loop.DependsOn = []ids.ID{loop2.ID, ids.V7{}.New()}
	probs = CheckBreakdown(d, []Item{bad, loop, loop2})
	got := codes(probs)
	for _, want := range []string{CodeRef, CodeNoAcceptance, CodeSize, CodeDependency, CodeCycle, CodeRequirementUncovered, CodeAcceptanceUncovered} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	// A cancelled item counts for nothing; an empty breakdown is refused.
	mig.State = StateCancelled
	if probs := CheckBreakdown(d, []Item{mig}); !slices.Equal(codes(probs), []string{CodeEmpty}) {
		t.Fatalf("empty: %+v", probs)
	}
}
