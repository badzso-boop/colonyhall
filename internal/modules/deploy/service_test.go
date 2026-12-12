// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package deploy_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/ids"
)

type stubStore struct {
	reqs map[ids.ID]deploy.Request
	logs map[ids.ID][]deploy.LogEntry
}

func newStubStore() *stubStore {
	return &stubStore{reqs: map[ids.ID]deploy.Request{}, logs: map[ids.ID][]deploy.LogEntry{}}
}

func (s *stubStore) Insert(_ context.Context, r deploy.Request) error {
	s.reqs[r.ID] = r
	return nil
}

func (s *stubStore) Update(_ context.Context, r deploy.Request) error {
	if _, ok := s.reqs[r.ID]; !ok {
		return db.ErrNotFound
	}
	s.reqs[r.ID] = r
	return nil
}

func (s *stubStore) Get(_ context.Context, wsID, id ids.ID) (deploy.Request, error) {
	r, ok := s.reqs[id]
	if !ok || r.WorkspaceID != wsID {
		return deploy.Request{}, db.ErrNotFound
	}
	return r, nil
}

func (s *stubStore) GetForUpdate(ctx context.Context, wsID, id ids.ID) (deploy.Request, error) {
	return s.Get(ctx, wsID, id)
}

func (s *stubStore) List(_ context.Context, wsID ids.ID, _ deploy.ListFilter) ([]deploy.Request, error) {
	var out []deploy.Request
	for _, r := range s.reqs {
		if r.WorkspaceID == wsID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *stubStore) ExistsApprovedPlanEnv(_ context.Context, wsID, envID ids.ID, planID *ids.ID) (bool, error) {
	for _, r := range s.reqs {
		if r.WorkspaceID == wsID && r.EnvironmentID == envID && r.ApprovedAt != nil {
			if (planID == nil && r.PlanID == nil) || (planID != nil && r.PlanID != nil && *planID == *r.PlanID) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (s *stubStore) ExistsActiveForEnv(_ context.Context, wsID, envID ids.ID) (bool, error) {
	for _, r := range s.reqs {
		if r.WorkspaceID == wsID && r.EnvironmentID == envID && (r.State == deploy.StateQueued || r.State == deploy.StateRunning) {
			return true, nil
		}
	}
	return false, nil
}

func (s *stubStore) QueuedForHost(_ context.Context, wsID, hostID ids.ID) ([]deploy.Request, error) {
	var out []deploy.Request
	for _, r := range s.reqs {
		if r.WorkspaceID == wsID && r.HostID != nil && *r.HostID == hostID && (r.State == deploy.StateQueued || r.TeardownPending) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *stubStore) DueExpire(_ context.Context, now time.Time) ([]deploy.Request, error) {
	var out []deploy.Request
	for _, r := range s.reqs {
		if r.ExpiresAt != nil && !r.ExpiresAt.After(now) && (r.State == deploy.StateRunning || r.State == deploy.StateSucceeded) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *stubStore) ListAwaitingApproval(_ context.Context, wsID ids.ID) ([]deploy.Request, error) {
	var out []deploy.Request
	for _, r := range s.reqs {
		if r.WorkspaceID == wsID && r.State == deploy.StateAwaitingApproval {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *stubStore) InsertLog(_ context.Context, e deploy.LogEntry) error {
	s.logs[e.DeployID] = append(s.logs[e.DeployID], e)
	return nil
}

func (s *stubStore) NextLogSeq(_ context.Context, _, deployID ids.ID) (int, error) {
	return len(s.logs[deployID]) + 1, nil
}

func (s *stubStore) ListLogs(_ context.Context, _, deployID ids.ID) ([]deploy.LogEntry, error) {
	return s.logs[deployID], nil
}

type fakeProjects struct {
	env deploy.ProjectEnv
}

func (f fakeProjects) ResolveEnv(_ context.Context, _ identity.Actor, _ ids.ID, _ *ids.ID, _ string) (deploy.ProjectEnv, error) {
	return f.env, nil
}

func (f fakeProjects) ResolveEnvByNames(_ context.Context, _ identity.Actor, _, _ string) (deploy.ProjectEnv, error) {
	return f.env, nil
}

type fakeLeases struct {
	taken    bool
	acquired int
	released int
}

func (f *fakeLeases) Acquire(_ context.Context, _ identity.Actor, _ string, _ int, _ string) (deploy.LeaseResult, error) {
	if f.taken {
		return deploy.LeaseResult{Taken: true, Message: "held by @other"}, nil
	}
	f.acquired++
	id := ids.V7{}.New()
	return deploy.LeaseResult{LeaseID: id}, nil
}

func (f *fakeLeases) Release(_ context.Context, _ identity.Actor, _ ids.ID, _ *ids.ID, _ string) error {
	f.released++
	return nil
}

func TestDeployApprovalLeaseProdAndExpiry(t *testing.T) {
	ctx := context.Background()
	var gen ids.Sequential
	ws := gen.New()
	hostID := gen.New()
	projID := gen.New()
	envID := gen.New()
	planID := gen.New()

	t0 := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	clk := clock.NewManual(t0)

	human := identity.Actor{ID: gen.New(), WorkspaceID: ws, Kind: identity.KindHuman, Role: identity.RoleAdmin, State: identity.StateActive}
	tester := identity.Actor{ID: gen.New(), WorkspaceID: ws, Kind: identity.KindAgent, AgentRole: "tester", Role: identity.RoleMember, State: identity.StateActive}
	worker := identity.Actor{ID: gen.New(), WorkspaceID: ws, Kind: identity.KindAgent, AgentRole: "worker", Role: identity.RoleMember, State: identity.StateActive}

	leases := &fakeLeases{}
	fp := &fakeProjects{
		env: deploy.ProjectEnv{
			ProjectID: projID, ProjectName: "quiz", DefaultBranch: "main",
			EnvironmentID: envID, Name: "staging", Kind: deploy.KindComposeRemote,
			HostID: &hostID, CommandPath: "deploy/compose.yaml", Approval: deploy.ApprovalFirst,
			Lease: "staging-lock", TTLMinutes: 60, SecretNames: []string{"DB_URL"},
		},
	}
	svc := &deploy.Service{
		Store:    newStubStore(),
		Projects: fp,
		Leases:   leases,
		IDs:      &gen,
		Clock:    clk,
	}

	// Worker cannot request deploys.
	if _, err := svc.Request(ctx, worker, deploy.RequestInput{ProjectID: projID, EnvironmentID: &envID}); !errors.Is(err, deploy.ErrForbidden) {
		t.Fatalf("worker Request err = %v, want ErrForbidden", err)
	}

	// Production blocks agents, allows humans.
	fp.env.Production = true
	fp.env.Approval = deploy.ApprovalHumanOnly
	if _, err := svc.Request(ctx, tester, deploy.RequestInput{ProjectID: projID, EnvironmentID: &envID}); !errors.Is(err, deploy.ErrProductionHumanOnly) {
		t.Fatalf("tester prod Request err = %v, want ErrProductionHumanOnly", err)
	}
	prodReq, err := svc.Request(ctx, human, deploy.RequestInput{ProjectID: projID, EnvironmentID: &envID, GitRef: "main"})
	if err != nil || prodReq.State != deploy.StateQueued || leases.acquired != 1 {
		t.Fatalf("human prod deploy = %+v %v acquired=%d", prodReq, err, leases.acquired)
	}
	if _, err := svc.Stop(ctx, human, prodReq.ID, "cancel"); err != nil {
		t.Fatalf("stop prod: %v", err)
	}

	// Switch back to staging with approval=first: 1st request for planID awaits approval.
	fp.env.Production = false
	fp.env.Approval = deploy.ApprovalFirst
	req1, err := svc.Request(ctx, tester, deploy.RequestInput{ProjectID: projID, EnvironmentID: &envID, PlanID: &planID, GitRef: "plan/p1-x"})
	if err != nil || req1.State != deploy.StateAwaitingApproval {
		t.Fatalf("1st staging request = %+v %v", req1, err)
	}

	// Lease conflict blocks approval.
	leases.taken = true
	if _, err := svc.Approve(ctx, human, req1.ID, "go"); !errors.Is(err, deploy.ErrLeaseTaken) {
		t.Fatalf("Approve while lease taken err = %v, want ErrLeaseTaken", err)
	}
	leases.taken = false

	// Approval queues the deploy and acquires lease.
	req1, err = svc.Approve(ctx, human, req1.ID, "looks good")
	if err != nil || req1.State != deploy.StateQueued || req1.LeaseID == nil {
		t.Fatalf("Approve = %+v %v", req1, err)
	}

	// Host claims and finishes -> releases lease, sets TTL expiry.
	href := deploy.HostRef{ID: hostID, WorkspaceID: ws}
	if _, err := svc.HostClaim(ctx, href, req1.ID); err != nil {
		t.Fatalf("HostClaim: %v", err)
	}
	exit0 := 0
	finished, err := svc.HostFinish(ctx, href, req1.ID, deploy.FinishInput{Status: deploy.StateSucceeded, ExitCode: &exit0})
	if err != nil || finished.State != deploy.StateSucceeded || finished.ExpiresAt == nil {
		t.Fatalf("HostFinish = %+v %v", finished, err)
	}

	// Second tester request on the SAME planID skips approval because first was approved.
	req2, err := svc.Request(ctx, tester, deploy.RequestInput{ProjectID: projID, EnvironmentID: &envID, PlanID: &planID, GitRef: "plan/p1-x"})
	if err != nil || req2.State != deploy.StateQueued {
		t.Fatalf("2nd staging request should skip approval, got state=%q err=%v", req2.State, err)
	}

	// Advancing clock past 60m expires req1 and flags compose teardown.
	clk.Advance(61 * time.Minute)
	expired, err := svc.ExpireDue(ctx)
	if err != nil || expired != 1 {
		t.Fatalf("ExpireDue = %d err=%v", expired, err)
	}
	after, _ := svc.Get(ctx, human, req1.ID)
	if after.State != deploy.StateStopped || !after.TeardownPending {
		t.Fatalf("after expire = %+v, want stopped + teardown_pending", after)
	}
}
