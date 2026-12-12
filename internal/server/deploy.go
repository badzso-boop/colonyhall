// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"
	"errors"

	"colonyhall/internal/gateway"
	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/lease"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/ids"
)

type deployProjects struct{ svc *projects.Service }

func (p deployProjects) ResolveEnv(ctx context.Context, by identity.Actor, projectID ids.ID, envID *ids.ID, envName string) (deploy.ProjectEnv, error) {
	proj, err := p.svc.Get(ctx, by, projectID)
	if err != nil {
		if errors.Is(err, projects.ErrNotFound) {
			return deploy.ProjectEnv{}, deploy.ErrProjectNotFound
		}
		return deploy.ProjectEnv{}, err
	}
	envs, err := p.svc.Environments(ctx, by, proj.ID)
	if err != nil {
		return deploy.ProjectEnv{}, err
	}
	return pickProjectEnv(proj, envs, envID, envName)
}

func (p deployProjects) ResolveEnvByNames(ctx context.Context, by identity.Actor, projectRef, envName string) (deploy.ProjectEnv, error) {
	proj, err := p.svc.Resolve(ctx, by, projectRef)
	if err != nil {
		if errors.Is(err, projects.ErrNotFound) {
			return deploy.ProjectEnv{}, deploy.ErrProjectNotFound
		}
		return deploy.ProjectEnv{}, err
	}
	envs, err := p.svc.Environments(ctx, by, proj.ID)
	if err != nil {
		return deploy.ProjectEnv{}, err
	}
	var envIDPtr *ids.ID
	if parsed, perr := ids.Parse(envName); perr == nil {
		envIDPtr = &parsed
	}
	return pickProjectEnv(proj, envs, envIDPtr, envName)
}

func pickProjectEnv(proj projects.Project, envs []projects.Environment, envID *ids.ID, envName string) (deploy.ProjectEnv, error) {
	var found *projects.Environment
	for i := range envs {
		e := &envs[i]
		if envID != nil && e.ID == *envID {
			found = e
			break
		}
		if envName != "" && e.Name == envName {
			found = e
			break
		}
	}
	if found == nil {
		return deploy.ProjectEnv{}, deploy.ErrEnvironmentNotFound
	}
	defBranch := ""
	if len(proj.Repos) > 0 {
		defBranch = proj.Repos[0].DefaultBranch
	}
	return deploy.ProjectEnv{
		ProjectID:     proj.ID,
		ProjectName:   proj.Name,
		DefaultBranch: defBranch,
		EnvironmentID: found.ID,
		Name:          found.Name,
		Kind:          found.Kind,
		Production:    found.Production,
		HostID:        found.HostID,
		CommandPath:   found.Ref,
		URL:           found.URL,
		Approval:      found.Approval,
		Lease:         found.Lease,
		TTLMinutes:    found.TTLMinutes,
		SecretNames:   found.SecretNames,
	}, nil
}

type deployLeases struct {
	svc *lease.Service
	ids *identity.Service
}

func (l deployLeases) Acquire(ctx context.Context, holder identity.Actor, resource string, ttlMinutes int, note string) (deploy.LeaseResult, error) {
	res, err := l.svc.Acquire(ctx, holder, resource, ttlMinutes, note)
	if err != nil {
		return deploy.LeaseResult{}, err
	}
	return deploy.LeaseResult{
		Taken:   res.Taken,
		LeaseID: res.Lease.ID,
		Message: res.Message,
	}, nil
}

func (l deployLeases) Release(ctx context.Context, by identity.Actor, holderID ids.ID, leaseID *ids.ID, resource string) error {
	releaserID := by.ID
	if releaserID == ids.Nil {
		releaserID = holderID
	}
	if leaseID != nil && *leaseID != ids.Nil {
		_, err := l.svc.ReleaseByID(ctx, identity.Actor{WorkspaceID: by.WorkspaceID, ID: releaserID, Kind: identity.KindHuman, Role: identity.RoleAdmin}, *leaseID)
		if err == nil {
			return nil
		}
	}
	if resource == "" {
		return nil
	}
	if holder, err := l.ids.ActorByID(ctx, holderID); err == nil {
		_, err = l.svc.ReleaseByResource(ctx, holder, resource)
		return err
	}
	return nil
}

type deployHosts struct{ svc *hosts.Service }

func (h deployHosts) HostWorkspace(ctx context.Context, hostID ids.ID) (ids.ID, error) {
	host, err := h.svc.HostByID(ctx, hostID)
	return host.WorkspaceID, err
}

type deployWaker struct{ gw *gateway.HostGateway }

func (w deployWaker) WakeDeploy(hostID, deployID ids.ID) {
	if w.gw != nil {
		go w.gw.PushHostDeploy(hostID, deployID.String())
	}
}

type deployPlans struct {
	svc      *plans.Service
	projects *projects.Service
}

func (p deployPlans) ResolvePlan(ctx context.Context, by identity.Actor, ref string) (ids.ID, *ids.ID, string, string, string, error) {
	pl, err := p.svc.Find(ctx, by, ref)
	if err != nil {
		return ids.Nil, nil, "", "", "", err
	}
	defBranch := pl.PlanBranch
	if p.projects != nil && pl.ProjectID != nil && *pl.ProjectID != ids.Nil {
		if proj, err := p.projects.Get(ctx, by, *pl.ProjectID); err == nil && len(proj.Repos) > 0 && defBranch == "" {
			defBranch = proj.Repos[0].DefaultBranch
		}
	}
	return pl.ID, pl.ProjectID, pl.Ref(), pl.Title, defBranch, nil
}
