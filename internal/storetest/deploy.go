// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

func testDeploy(t *testing.T, b Backend) {
	ctx := context.Background()
	f := setup(t, b)
	ctx = db.WithWorkspace(ctx, f.ws.ID)
	st := b.Deploy
	var gen ids.Sequential
	t0 := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	host := hosts.Host{ID: gen.New(), WorkspaceID: f.ws.ID, Name: "deploy-box", Color: "green", TokenHash: hosts.Hash("colh_dp"),
		State: hosts.StateApproved, CreatedBy: f.human.ID, CreatedAt: t0,
		Report: hosts.Report{Roots: []string{}, Clients: []hosts.Client{}, Rejected: []hosts.Rejected{}}}
	must(t, b.Hosts.CreateHost(ctx, host))

	p := projects.Project{
		ID:          gen.New(),
		WorkspaceID: f.ws.ID,
		Name:        "deploy-app",
		Types:       []string{"web"},
		CreatedBy:   f.human.ID,
		CreatedAt:   t0,
		UpdatedAt:   t0,
	}
	must(t, b.Projects.Insert(ctx, p))
	envID := gen.New()
	hostID := host.ID

	r1 := deploy.Request{
		ID:              gen.New(),
		WorkspaceID:     f.ws.ID,
		ProjectID:       p.ID,
		EnvironmentID:   envID,
		EnvironmentName: "staging",
		Kind:            deploy.KindScript,
		HostID:          &hostID,
		CommandPath:     "scripts/deploy-staging.sh",
		URL:             "https://staging.example.com",
		LeaseName:       "deploy-staging",
		TTLMinutes:      60,
		SecretNames:     []string{"STAGING_KEY"},
		GitRef:          "main",
		RequestedBy:     f.agent.ID,
		State:           deploy.StateAwaitingApproval,
		ApprovalMode:    deploy.ApprovalAlways,
		CreatedAt:       t0,
		UpdatedAt:       t0,
	}
	must(t, st.Insert(ctx, r1))

	got, err := st.Get(ctx, f.ws.ID, r1.ID)
	if err != nil || got.EnvironmentName != "staging" || len(got.SecretNames) != 1 || got.SecretNames[0] != "STAGING_KEY" {
		t.Fatalf("get deploy: %+v %v", got, err)
	}
	if _, err := st.Get(ctx, gen.New(), r1.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("wrong workspace get: %v", err)
	}
	if pending, err := st.ListAwaitingApproval(ctx, f.ws.ID); err != nil || len(pending) != 1 {
		t.Fatalf("awaiting approval: %v %v", pending, err)
	}

	approver := f.human.ID
	approvedAt := t0.Add(time.Minute)
	r1.State = deploy.StateQueued
	r1.ApprovedBy = &approver
	r1.ApprovedAt = &approvedAt
	r1.UpdatedAt = approvedAt
	must(t, st.Update(ctx, r1))

	if approved, err := st.ExistsApprovedPlanEnv(ctx, f.ws.ID, envID, nil); err != nil || !approved {
		t.Fatalf("approved check: %v %v", approved, err)
	}
	if active, err := st.ExistsActiveForEnv(ctx, f.ws.ID, envID); err != nil || !active {
		t.Fatalf("active check: %v %v", active, err)
	}
	if queued, err := st.QueuedForHost(ctx, f.ws.ID, hostID); err != nil || len(queued) != 1 {
		t.Fatalf("queued for host: %v %v", queued, err)
	}

	seq, err := st.NextLogSeq(ctx, f.ws.ID, r1.ID)
	if err != nil || seq != 1 {
		t.Fatalf("next seq: %d %v", seq, err)
	}
	must(t, st.InsertLog(ctx, deploy.LogEntry{
		ID: gen.New(), WorkspaceID: f.ws.ID, DeployID: r1.ID, Seq: seq, Stream: deploy.StreamStdout, Line: "deploying...", CreatedAt: approvedAt,
	}))
	if err := st.InsertLog(ctx, deploy.LogEntry{
		ID: gen.New(), WorkspaceID: f.ws.ID, DeployID: r1.ID, Seq: seq, Stream: deploy.StreamStdout, Line: "dup", CreatedAt: approvedAt,
	}); !errors.Is(err, db.ErrConflict) {
		t.Fatalf("duplicate seq: %v", err)
	}
	logs, err := st.ListLogs(ctx, f.ws.ID, r1.ID)
	if err != nil || len(logs) != 1 || logs[0].Line != "deploying..." {
		t.Fatalf("list logs: %+v %v", logs, err)
	}

	exp := t0.Add(2 * time.Minute)
	r1.State = deploy.StateSucceeded
	r1.ExpiresAt = &exp
	r1.UpdatedAt = exp
	must(t, st.Update(ctx, r1))

	sys := b.System(ctx)
	if due, err := st.DueExpire(sys, exp); err != nil || len(due) != 1 {
		t.Fatalf("due expire: %+v %v", due, err)
	}
}
