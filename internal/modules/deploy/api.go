// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package deploy

import (
	"context"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

// ProjectEnv describes a project and target environment resolved from projects.
type ProjectEnv struct {
	ProjectID     ids.ID
	ProjectName   string
	DefaultBranch string
	EnvironmentID ids.ID
	Name          string
	Kind          string
	Production    bool
	HostID        *ids.ID
	CommandPath   string
	URL           string
	Approval      string
	Lease         string
	TTLMinutes    int
	SecretNames   []string
}

// ProjectLookup resolves a project and one of its environments.
type ProjectLookup interface {
	ResolveEnv(ctx context.Context, by identity.Actor, projectID ids.ID, envID *ids.ID, envName string) (ProjectEnv, error)
	ResolveEnvByNames(ctx context.Context, by identity.Actor, projectRef, envName string) (ProjectEnv, error)
}

// LeaseResult reports the outcome of acquiring a deploy lease.
type LeaseResult struct {
	Taken   bool
	LeaseID ids.ID
	Message string
}

// LeaseManager acquires and releases mandatory shared-resource leases (§10.3).
type LeaseManager interface {
	Acquire(ctx context.Context, holder identity.Actor, resource string, ttlMinutes int, note string) (LeaseResult, error)
	Release(ctx context.Context, by identity.Actor, holderID ids.ID, leaseID *ids.ID, resource string) error
}

// HostLookup checks that a host belongs to the caller's workspace.
type HostLookup interface {
	HostWorkspace(ctx context.Context, hostID ids.ID) (ids.ID, error)
}

// HostWaker pushes a wake notification to the target host's guard (/ws/host).
type HostWaker interface {
	WakeDeploy(hostID, deployID ids.ID)
}

// PlanLookup resolves plan references (e.g. P-12) for MCP tools.
type PlanLookup interface {
	ResolvePlan(ctx context.Context, by identity.Actor, ref string) (id ids.ID, projectID *ids.ID, refOut string, title string, defaultBranch string, err error)
}

// HostRef identifies a guard authenticated with its host token.
type HostRef struct {
	ID          ids.ID
	WorkspaceID ids.ID
}
