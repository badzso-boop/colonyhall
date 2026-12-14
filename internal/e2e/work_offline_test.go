// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/apispec"
	"colonyhall/internal/server"
)

// The Focus plan, 4.3 worker_offline_reassign and 7.2 (deferred item):
// when a worker's machine has been offline for the workspace's setting,
// its item that has not been started goes to another worker (the old
// thread tells the old worker so), and the scheduler does not pick the
// offline worker again; a started item stays and the orchestrator hears
// about it once. 0 turns it off.
func TestWorkOfflineReassign(t *testing.T) {
	e := focusEnv(t)
	owner := server.DevAdminToken
	ctx := context.Background()
	planID, _ := readyPlan(t, e)
	orch := e.newRoleAgent(t, "orch", "orchestrator")
	hostA, tokA := e.enroll("lab-a")
	hostB, tokB := e.enroll("lab-b")
	worker := func(handle, host string) roleAgent {
		t.Helper()
		id, tok := e.newAgent(handle, handle, map[string]any{"host_id": host, "client": "claude-code", "allow_work": true,
			"root_dir": "/app"}, map[string]any{"agent_role": "worker"})
		return roleAgent{id: id, handle: handle, token: tok}
	}
	wA, wB := worker("coder-a", hostA), worker("coder-b", hostB)
	byID := map[string]roleAgent{wA.id: wA, wB.id: wB}
	hostTok := map[string]string{wA.id: tokA, wB.id: tokB}
	supervise := func() int {
		t.Helper()
		n, err := e.app.Work.SuperviseDue(ctx, t.Logf)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.app.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		return n
	}
	threadHas := func(root, text string) int {
		t.Helper()
		var th apispec.Thread
		e.do("GET", "/api/v1/messages/"+root+"/thread", owner, nil, &th)
		n := 0
		for _, m := range th.Replies {
			if strings.Contains(m.Body, text) {
				n++
			}
		}
		return n
	}
	settings := func(min int) (int, apispec.FocusBudgetSettings) {
		t.Helper()
		var set apispec.FocusBudgetSettings
		st := e.do("PATCH", "/api/v1/focus/budget/settings", owner, map[string]any{"supervisor": map[string]any{
			"worker_offline_reassign_min": min}}, &set)
		return st, set
	}

	// The setting: 10 minutes by default, 0 (never) or 5 minutes to a day.
	var cur struct {
		Settings apispec.FocusBudgetSettings `json:"settings"`
	}
	if e.do("GET", "/api/v1/focus/budget", owner, nil, &cur); cur.Settings.Supervisor.WorkerOfflineReassignMin != 10 {
		t.Fatalf("the default: %+v", cur.Settings.Supervisor)
	}
	for _, bad := range []int{3, 1441, -1} {
		if st, _ := settings(bad); st != http.StatusBadRequest {
			t.Fatalf("%d minutes: %d, want 400", bad, st)
		}
	}
	if st, set := settings(0); st != http.StatusOK || set.Supervisor.WorkerOfflineReassignMin != 0 {
		t.Fatalf("off: %d %+v", st, set.Supervisor)
	}

	if st := e.do("POST", "/api/v1/plans/"+planID+"/go", owner, map[string]any{"orchestrator_id": orch.id,
		"worker_ids": []string{wA.id, wB.id}, "approve_breakdown": false}, nil); st != http.StatusCreated {
		t.Fatalf("Mehet: %d", st)
	}
	if text, isErr := e.mcpCall(orch.token, "work_create", map[string]any{"plan": "P-1", "title": "Save the result", "size": "S",
		"refs": []string{"K1", "E1", "K2", "E2"}, "areas": []string{"backend/quiz/"}}); isErr {
		t.Fatalf("work_create: %s", text)
	}
	if text, isErr := e.mcpCall(orch.token, "work_breakdown_submit", map[string]any{"plan": "P-1"}); isErr {
		t.Fatalf("breakdown: %s", text)
	}
	item := e.items(t, planID)[1]
	if item.State != "assigned" || item.AssigneeId == nil {
		t.Fatalf("assigned: %+v", item)
	}
	first := byID[item.AssigneeId.String()]
	var other roleAgent
	for id, w := range byID {
		if id != first.id {
			other = w
		}
	}
	oldThread := item.ThreadRootId.String()

	// Off: the first worker's machine is silent for an hour; nothing moves.
	e.clock.Advance(time.Hour)
	e.reportReady(hostTok[other.id])
	if n := supervise(); n != 0 || e.items(t, planID)[1].AssigneeId.String() != first.id {
		t.Fatalf("off: %d signal(s), %+v", n, e.items(t, planID)[1])
	}

	// 30 minutes: the unstarted item goes to the other worker.
	if st, _ := settings(30); st != http.StatusOK {
		t.Fatalf("30 minutes: %d", st)
	}
	e.reportReady(hostTok[first.id])
	e.clock.Advance(29 * time.Minute)
	e.reportReady(hostTok[other.id])
	if n := supervise(); n != 0 {
		t.Fatalf("before 30 minutes: %d", n)
	}
	e.clock.Advance(2 * time.Minute)
	e.reportReady(hostTok[other.id])
	if n := supervise(); n != 1 {
		t.Fatalf("after 30 minutes: %d", n)
	}
	item = e.items(t, planID)[1]
	if item.State != "assigned" || item.AssigneeId == nil || item.AssigneeId.String() != other.id ||
		item.ThreadRootId.String() == oldThread || !strings.Contains(item.Branch, other.handle) {
		t.Fatalf("reassigned: %+v", item)
	}
	if threadHas(oldThread, "@"+first.handle+" P-1/1 went to another worker: the machine of @"+first.handle+" was offline for 31m") != 1 {
		t.Fatal("the old worker is not told in its thread")
	}

	// A started item stays; the orchestrator hears about it once.
	if text, isErr := e.mcpCall(other.token, "work_start", map[string]any{"task": "P-1/1"}); isErr {
		t.Fatalf("work_start: %s", text)
	}
	newThread := item.ThreadRootId.String()
	e.clock.Advance(31 * time.Minute)
	if n := supervise(); n != 1 || threadHas(newThread, "The machine of @"+other.handle+" has been offline for 31m") != 1 {
		t.Fatalf("the started item's signal: %d", n)
	}
	if n := supervise(); n != 0 {
		t.Fatalf("the same outage again: %d", n)
	}
	if it := e.items(t, planID)[1]; it.State != "in_progress" || it.AssigneeId.String() != other.id {
		t.Fatalf("the started item moved: %+v", it)
	}
}
