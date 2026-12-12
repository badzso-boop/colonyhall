// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package mcptools exposes the Focus deploy_request tool for tester (and general) agents.
package mcptools

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/mcpx"
	"colonyhall/internal/modules/deploy"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/platform/ids"
)

// CurrentActor returns the calling actor with up-to-date state.
type CurrentActor func(ctx context.Context) (identity.Actor, error)

// RequestDeployInput is the input of deploy_request (§10.3, §13.4).
type RequestDeployInput struct {
	Project string `json:"project" jsonschema:"project name or id"`
	Env     string `json:"env" jsonschema:"environment name or id (never production / human_only)"`
	Ref     string `json:"ref,omitempty" jsonschema:"optional git branch, tag, or commit ref to deploy"`
	Commit  string `json:"commit,omitempty" jsonschema:"optional commit SHA"`
	Plan    string `json:"plan,omitempty" jsonschema:"optional plan (P-12, 12 or id) for per-plan first-time approval"`
}

// DeployStatusInput is the input of deploy_status.
type DeployStatusInput struct {
	DeployID string `json:"deploy_id" jsonschema:"the deploy request UUID"`
}

// Register adds deploy MCP tools for tester and general agents when COLONY_FEATURE_FOCUS is on.
func Register(s *mcp.Server, svc *deploy.Service, current CurrentActor) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "deploy_request",
		Description: "Tester: request a deployment to a project's configured non-production environment. " +
			"The guard on the target host executes the repository's configured command; production environments are human-only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in RequestDeployInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		if svc.Projects == nil {
			return nil, nil, deploy.ErrProjectNotFound
		}
		env, err := svc.Projects.ResolveEnvByNames(ctx, by, strings.TrimSpace(in.Project), strings.TrimSpace(in.Env))
		if err != nil {
			return nil, nil, err
		}
		var planPtr *ids.ID
		var defaultPlanBranch string
		if rawPlan := strings.TrimSpace(in.Plan); rawPlan != "" && svc.Plans != nil {
			pid, _, _, _, br, perr := svc.Plans.ResolvePlan(ctx, by, rawPlan)
			if perr != nil {
				return nil, nil, perr
			}
			planPtr = &pid
			defaultPlanBranch = br
		}
		gitRef := strings.TrimSpace(in.Ref)
		if gitRef == "" {
			gitRef = defaultPlanBranch
		}
		req, err := svc.Request(ctx, by, deploy.RequestInput{
			ProjectID:     env.ProjectID,
			EnvironmentID: &env.EnvironmentID,
			GitRef:        gitRef,
			CommitSHA:     strings.TrimSpace(in.Commit),
			PlanID:        planPtr,
		})
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("Deploy %s for %s (%s) state: %s.", req.ID, req.EnvironmentName, req.GitRef, req.State)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "deploy_status",
		Description: "Check the state and recent log tail of a deploy request.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in DeployStatusInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		id, err := ids.Parse(strings.TrimSpace(in.DeployID))
		if err != nil {
			return nil, nil, deploy.ErrInvalidInput
		}
		req, err := svc.Get(ctx, by, id)
		if err != nil {
			return nil, nil, err
		}
		logs, err := svc.Logs(ctx, by, id)
		if err != nil {
			return nil, nil, err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Deploy %s: env=%s ref=%s state=%s", req.ID, req.EnvironmentName, req.GitRef, req.State)
		if req.URL != "" {
			fmt.Fprintf(&b, " url=%s", req.URL)
		}
		if req.ErrorMessage != "" {
			fmt.Fprintf(&b, " error=%s", req.ErrorMessage)
		}
		start := 0
		if len(logs) > 20 {
			start = len(logs) - 20
		}
		for _, l := range logs[start:] {
			fmt.Fprintf(&b, "\n[%s] %s", l.Stream, l.Line)
		}
		return mcpx.Text(b.String()), nil, nil
	})
}
