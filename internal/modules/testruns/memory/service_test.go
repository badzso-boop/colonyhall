// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package memory

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	evmem "colonyhall/internal/eventlog/memory"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

type harness struct {
	svc    *testruns.Service
	events *evmem.Store
	clk    *clock.Manual
	ws     ids.ID
	human  identity.Actor
	admin  identity.Actor
	agent  identity.Actor
	other  identity.Actor
	host   ids.ID
}

func newHarness(t *testing.T) harness {
	t.Helper()
	ws := ids.V7{}.New()
	h := harness{
		events: evmem.New(),
		clk:    clock.NewManual(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)),
		ws:     ws,
		human:  identity.Actor{ID: ids.V7{}.New(), WorkspaceID: ws, Kind: identity.KindHuman, Role: identity.RoleMember},
		admin:  identity.Actor{ID: ids.V7{}.New(), WorkspaceID: ws, Kind: identity.KindHuman, Role: identity.RoleOwner},
		agent:  identity.Actor{ID: ids.V7{}.New(), WorkspaceID: ws, Kind: identity.KindAgent, Role: identity.RoleMember},
		other:  identity.Actor{ID: ids.V7{}.New(), WorkspaceID: ws, Kind: identity.KindAgent, Role: identity.RoleMember},
		host:   ids.V7{}.New(),
	}
	h.svc = testruns.NewService(New(), h.events, nil, &db.Memory{}, h.clk, ids.V7{})
	return h
}

func (h harness) eventTypes(t *testing.T) []string {
	t.Helper()
	evs, err := h.events.Since(context.Background(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Type
	}
	return out
}

func TestRunLifecycle(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	project := ids.V7{}.New()
	run, err := h.svc.Start(ctx, h.agent, testruns.RunInput{ProjectID: project, HostID: h.host, Commit: "abc", Level: testruns.LevelUnit,
		Command: "go test -json ./...", Format: "go-json"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != testruns.StatusRunning || run.RunnerID != h.agent.ID || run.StartedAt == nil {
		t.Fatalf("started run = %+v", run)
	}
	got, err := h.svc.ReportCases(ctx, h.agent, run.ID, []testruns.CaseInput{
		{File: "p", Name: "TestA", Status: testruns.CasePassed, DurationMS: 3},
		{File: "p", Name: "TestB", Status: testruns.CaseFailed, Message: "boom"},
	})
	if err != nil || len(got) != 2 || got[1].Seq != 2 {
		t.Fatalf("report = %+v, %v", got, err)
	}
	more, err := h.svc.ReportCases(ctx, h.agent, run.ID, []testruns.CaseInput{{File: "p", Name: "TestC", Status: testruns.CaseSkipped}})
	if err != nil || more[0].Seq != 3 {
		t.Fatalf("second batch = %+v, %v", more, err)
	}
	if _, err := h.svc.ReportCases(ctx, h.agent, run.ID, []testruns.CaseInput{{File: "p", Name: "TestA", Status: testruns.CasePassed}}); !errors.Is(err, testruns.ErrDuplicateCase) {
		t.Fatalf("duplicate case: %v", err)
	}
	if _, err := h.svc.ReportCases(ctx, h.other, run.ID, []testruns.CaseInput{{Name: "x", Status: testruns.CasePassed}}); !errors.Is(err, testruns.ErrForbidden) {
		t.Fatalf("another agent reporting: %v", err)
	}

	h.clk.Advance(90 * time.Second)
	zero := 0
	// The runner says passed, but a case failed: the run failed.
	done, err := h.svc.Finish(ctx, h.agent, run.ID, testruns.FinishInput{Status: testruns.StatusPassed, ExitCode: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != testruns.StatusFailed || done.DurationMS != 90000 || done.FinishedAt == nil ||
		done.Counts != (testruns.Counts{Total: 3, Passed: 1, Failed: 1, Skipped: 1}) {
		t.Fatalf("finished run = %+v", done)
	}
	if _, err := h.svc.Finish(ctx, h.agent, run.ID, testruns.FinishInput{}); !errors.Is(err, testruns.ErrFinished) {
		t.Fatalf("finish twice: %v", err)
	}
	if _, err := h.svc.ReportCases(ctx, h.agent, run.ID, []testruns.CaseInput{{Name: "late", Status: testruns.CasePassed}}); !errors.Is(err, testruns.ErrFinished) {
		t.Fatalf("report after finish: %v", err)
	}

	// A rerun on the same commit where TestB passes: TestB is flaky.
	rerun, err := h.svc.Start(ctx, h.agent, testruns.RunInput{ProjectID: project, Commit: "abc", Level: testruns.LevelUnit})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ReportCases(ctx, h.agent, rerun.ID, []testruns.CaseInput{{File: "p", Name: "TestB", Status: testruns.CasePassed}}); err != nil {
		t.Fatal(err)
	}
	rerun, err = h.svc.Finish(ctx, h.agent, rerun.ID, testruns.FinishInput{})
	if err != nil || rerun.Status != testruns.StatusPassed || rerun.Counts.Flaky != 1 {
		t.Fatalf("rerun = %+v, %v", rerun, err)
	}
	flaky, err := h.svc.Flaky(ctx, h.human, run.ID)
	if err != nil || len(flaky) != 1 || flaky[0].Name != "TestB" {
		t.Fatalf("flaky = %+v, %v", flaky, err)
	}

	want := []string{testruns.EventStarted, testruns.EventCases, testruns.EventCases, testruns.EventFinished,
		testruns.EventStarted, testruns.EventCases, testruns.EventFinished}
	if got := h.eventTypes(t); !equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}

	cases, err := h.svc.Cases(ctx, h.human, run.ID)
	if err != nil || len(cases) != 3 || cases[1].Message != "boom" {
		t.Fatalf("cases = %+v, %v", cases, err)
	}
	list, err := h.svc.List(ctx, h.human, testruns.ListFilter{ProjectID: project})
	if err != nil || len(list) != 2 || list[0].ID != rerun.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

func TestRequestAndClaim(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := testruns.RunInput{HostID: h.host, Ref: "main", Level: testruns.LevelE2E}
	if _, err := h.svc.Request(ctx, h.agent, in); !errors.Is(err, testruns.ErrForbidden) {
		t.Fatalf("agent request: %v", err)
	}
	if _, err := h.svc.Request(ctx, h.human, testruns.RunInput{Level: testruns.LevelE2E}); !errors.Is(err, testruns.ErrHostRequired) {
		t.Fatalf("request without host: %v", err)
	}
	run, err := h.svc.Request(ctx, h.human, in)
	if err != nil || run.Status != testruns.StatusQueued || run.Source != testruns.SourceHuman || run.RunnerID != ids.Nil {
		t.Fatalf("request = %+v, %v", run, err)
	}
	if _, err := h.svc.ReportCases(ctx, h.agent, run.ID, nil); !errors.Is(err, testruns.ErrNotStarted) {
		t.Fatalf("report on queued: %v", err)
	}
	queued, err := h.svc.QueuedFor(ctx, h.agent, h.host)
	if err != nil || len(queued) != 1 {
		t.Fatalf("queued = %+v, %v", queued, err)
	}
	claimed, err := h.svc.Claim(ctx, h.agent, run.ID)
	if err != nil || claimed.Status != testruns.StatusRunning || claimed.RunnerID != h.agent.ID {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}
	if _, err := h.svc.Claim(ctx, h.other, run.ID); !errors.Is(err, testruns.ErrFinished) {
		t.Fatalf("second claim: %v", err)
	}
	// An admin may stop someone else's run.
	stopped, err := h.svc.Finish(ctx, h.admin, run.ID, testruns.FinishInput{Status: testruns.StatusCancelled})
	if err != nil || stopped.Status != testruns.StatusCancelled {
		t.Fatalf("admin cancel = %+v, %v", stopped, err)
	}
	evs, err := h.events.Since(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var p testruns.RunEvent
	if err := json.Unmarshal(evs[0].Payload, &p); err != nil || evs[0].Type != testruns.EventRequested || p.HostID != h.host.String() {
		t.Fatalf("requested event = %+v / %+v, %v", evs[0], p, err)
	}
}

func TestValidation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for name, in := range map[string]testruns.RunInput{
		"level":  {Level: "smoke"},
		"format": {Level: testruns.LevelUnit, Format: "tap"},
	} {
		if _, err := h.svc.Start(ctx, h.agent, in); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	halted := h.agent
	halted.Halted = true
	if _, err := h.svc.Start(ctx, halted, testruns.RunInput{Level: testruns.LevelUnit}); !errors.Is(err, identity.ErrHalted) {
		t.Fatalf("halted: %v", err)
	}
	run, err := h.svc.Start(ctx, h.agent, testruns.RunInput{Level: testruns.LevelUnit})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ReportCases(ctx, h.agent, run.ID, []testruns.CaseInput{{Name: "", Status: testruns.CasePassed}}); !errors.Is(err, testruns.ErrInvalidCase) {
		t.Fatalf("empty name: %v", err)
	}
	if _, err := h.svc.ReportCases(ctx, h.agent, run.ID, make([]testruns.CaseInput, testruns.MaxCasesPerBatch+1)); !errors.Is(err, testruns.ErrTooManyCases) {
		t.Fatalf("too many: %v", err)
	}
	if _, err := h.svc.Finish(ctx, h.agent, run.ID, testruns.FinishInput{Status: testruns.StatusRunning}); !errors.Is(err, testruns.ErrInvalidStatus) {
		t.Fatalf("non-final status: %v", err)
	}
	if _, err := h.svc.Get(ctx, h.human, ids.V7{}.New()); !errors.Is(err, testruns.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A run may not name another workspace's machine (the host foreign key
// alone would accept it): it is refused as unknown.
func TestRunRefusesForeignHost(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	foreign := ids.V7{}.New()
	h.svc.Hosts = testruns.HostLookupFunc(func(_ context.Context, id ids.ID) (ids.ID, error) {
		switch id {
		case h.host:
			return h.ws, nil
		case foreign:
			return ids.V7{}.New(), nil
		}
		return ids.Nil, db.ErrNotFound
	})
	for _, host := range []ids.ID{foreign, ids.V7{}.New()} {
		if _, err := h.svc.Start(ctx, h.agent, testruns.RunInput{HostID: host, Level: testruns.LevelUnit}); !errors.Is(err, testruns.ErrUnknownHost) {
			t.Fatalf("start on %v: %v, want ErrUnknownHost", host, err)
		}
		if _, err := h.svc.Request(ctx, h.human, testruns.RunInput{HostID: host, Level: testruns.LevelUnit}); !errors.Is(err, testruns.ErrUnknownHost) {
			t.Fatalf("request on %v: %v, want ErrUnknownHost", host, err)
		}
	}
	if _, err := h.svc.Request(ctx, h.human, testruns.RunInput{HostID: h.host, Level: testruns.LevelUnit}); err != nil {
		t.Fatalf("request on own machine: %v", err)
	}
}
