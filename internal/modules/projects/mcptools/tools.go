// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package mcptools gives every agent the project tools of the Focus plan
// (docs/27 6.3, 13.4): project_list and project_rules.
package mcptools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/mcpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/projects"
)

// CurrentActor returns the calling actor with its up-to-date state.
type CurrentActor func(ctx context.Context) (identity.Actor, error)

// ProjectListInput is the input of project_list.
type ProjectListInput struct {
	Archived bool `json:"archived,omitempty" jsonschema:"also list archived projects"`
}

// ProjectRulesInput is the input of project_rules.
type ProjectRulesInput struct {
	Project  string   `json:"project" jsonschema:"the project's name (e.g. quiz-app) or id"`
	Sections []string `json:"sections,omitempty" jsonschema:"only these sections, by key or title (e.g. migrations, testing, definition_of_done); all when empty"`
	Version  int      `json:"version,omitempty" jsonschema:"a saved version number; the latest when 0 or left out"`
}

// Register adds project_list and project_rules to the MCP server.
func Register(s *mcp.Server, svc *projects.Service, current CurrentActor) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "project_list",
		Description: "List the workspace's projects: name, description, types, repositories, commands and channel. " +
			"Use it to find which project a task is about; ask when it is not clear.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectListInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		list, err := svc.List(ctx, actor, in.Archived)
		if err != nil {
			return nil, nil, err
		}
		if len(list) == 0 {
			return mcpx.Text("No projects yet."), nil, nil
		}
		var b strings.Builder
		for _, p := range list {
			writeProject(&b, p)
		}
		return mcpx.Text(strings.TrimRight(b.String(), "\n")), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "project_rules",
		Description: "Read a project's rules (architecture, testing, migrations, definition of done, review checklist, ...): " +
			"the latest version, or the version your task names. Ask only for the sections you need.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectRulesInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		p, err := svc.Resolve(ctx, actor, in.Project)
		if err != nil {
			return nil, nil, err
		}
		v, err := svc.Rules(ctx, actor, p.ID, max(in.Version, 0), in.Sections)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(formatRules(p, v, in.Sections)), nil, nil
	})
}

func writeProject(b *strings.Builder, p projects.Project) {
	fmt.Fprintf(b, "%s", p.Name)
	if p.ArchivedAt != nil {
		b.WriteString(" (archived)")
	}
	if p.Description != "" {
		fmt.Fprintf(b, " — %s", p.Description)
	}
	b.WriteString("\n")
	if len(p.Types) > 0 {
		fmt.Fprintf(b, "  types: %s\n", strings.Join(p.Types, ", "))
	}
	for _, r := range p.Repos {
		fmt.Fprintf(b, "  repo: %s (%s, branch %s)\n", r.URL, r.Provider, r.DefaultBranch)
	}
	names := make([]string, 0, len(p.Commands))
	for k := range p.Commands {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		fmt.Fprintf(b, "  %s: %s\n", k, p.Commands[k])
	}
	for _, t := range p.TestCommands {
		fmt.Fprintf(b, "  test %s: %s (%s)\n", t.Level, t.Command, t.Format)
	}
}

// formatRules renders the sections as Markdown under a header naming the
// project and the version (work items refer to that number).
func formatRules(p projects.Project, v projects.RulesVersion, asked []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Rules of %s, version %d\n", p.Name, v.Version)
	if len(v.Sections) == 0 {
		fmt.Fprintf(&b, "\nNo section matches %s. Sections are named by key or title; leave sections out for all of them.\n",
			strings.Join(asked, ", "))
		return b.String()
	}
	for _, s := range v.Sections {
		fmt.Fprintf(&b, "\n## %s (%s)\n\n%s\n", s.Title, s.Key, s.Body)
	}
	return b.String()
}
