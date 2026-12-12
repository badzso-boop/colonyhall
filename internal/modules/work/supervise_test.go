// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"testing"
	"time"

	"colonyhall/internal/platform/ids"
)

func TestMissingStep(t *testing.T) {
	move := func(from, to string) Event { return Event{Kind: KindState, FromState: from, ToState: to} }
	reviewed := []Event{move(StateNew, StateAssigned), move(StateInProgress, StateReview), move(StateReview, StateIntegration)}
	tested := append(append([]Event{}, reviewed[:2]...), move(StateReview, StateTest), move(StateTest, StateIntegration))
	for _, c := range []struct {
		name string
		it   Item
		evs  []Event
		want string
	}{
		{"reviewed, no test due", Item{}, reviewed, ""},
		{"reviewed, test skipped", Item{SkipTest: true, TestKind: "web"}, reviewed, ""},
		{"reviewed and tested", Item{TestKind: "web"}, tested, ""},
		{"test due, but straight from review", Item{TestKind: "web"}, reviewed, "its test (web)"},
		{"never in integration", Item{}, reviewed[:2], "its review"},
		{"from in progress", Item{}, []Event{move(StateInProgress, StateIntegration)}, "its review"},
		// A failed integration went back through fix and review: the last move counts.
		{"the last move counts", Item{}, append([]Event{move(StateFix, StateIntegration), move(StateIntegration, StateFix)}, reviewed[1:]...), ""},
		{"notes are no moves", Item{}, append(append([]Event{}, reviewed...), Event{Kind: KindIntervention, ToState: StateIntegration}), ""},
	} {
		if got := MissingStep(c.it, c.evs); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestChatterWindow(t *testing.T) {
	var c chatter
	var gen ids.Sequential
	thread, other := gen.New(), gen.New()
	t0 := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var n int
	var first time.Time
	for i := range ChatterLimit + 1 {
		n, first = c.add(thread, t0.Add(time.Duration(i)*time.Second), ChatterWindow, ChatterLimit)
	}
	if n != ChatterLimit+1 || !first.Equal(t0) {
		t.Fatalf("within the window: %d from %v", n, first)
	}
	if n, _ := c.add(other, t0, ChatterWindow, ChatterLimit); n != 1 {
		t.Fatalf("another thread: %d", n)
	}
	// After the window only the recent messages count.
	if n, first = c.add(thread, t0.Add(ChatterWindow+5*time.Second), ChatterWindow, ChatterLimit); n != ChatterLimit-4 || !first.Equal(t0.Add(6*time.Second)) {
		t.Fatalf("after the window: %d from %v", n, first)
	}
}

func TestSignalPauses(t *testing.T) {
	for _, c := range []struct {
		sg   Signal
		want bool
	}{
		{Signal{Kind: SignalPaused}, true},
		{Signal{Kind: SignalMissingStep}, true},
		{Signal{Kind: SignalBudget, DedupeKey: "budget:100:5"}, true},
		{Signal{Kind: SignalBudget, DedupeKey: "budget:80"}, false},
		{Signal{Kind: SignalStall}, false},
		{Signal{Kind: SignalFlag}, false},
	} {
		if got := c.sg.Pauses(); got != c.want {
			t.Errorf("%+v: %v", c.sg, got)
		}
	}
}
