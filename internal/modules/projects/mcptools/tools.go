// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package mcptools gives every agent the project tools of the Focus plan
// (docs/27 6.3, 13.4): project_list and project_rules, and the rules
// steward's project_rules_propose and project_rules_proposals (part 15).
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

// ProjectRulesProposeInput is the input of project_rules_propose.
type ProjectRulesProposeInput struct {
	Project string   `json:"project" jsonschema:"the project's name (e.g. quiz-app) or id"`
	Section string   `json:"section" jsonschema:"the section key: architecture, naming, testing, api_contract, clean_code, migrations, errors_logging, security, git, definition_of_done, review_checklist, testing_guide, documentation, or a custom lowercase_key"`
	Title   string   `json:"title,omitempty" jsonschema:"the section title; the current one (or the recommended one for a new section) when empty"`
	Body    string   `json:"body,omitempty" jsonschema:"the whole new Markdown of the section (not a patch); required unless remove is true"`
	Remove  bool     `json:"remove,omitempty" jsonschema:"propose deleting the section instead"`
	Summary string   `json:"summary,omitempty" jsonschema:"one line: why this change (at most 300 characters)"`
	Sources []string `json:"sources,omitempty" jsonschema:"repository files the section summarizes, e.g. CLAUDE.md, migrations/RULES.md (an import)"`
	Import  bool     `json:"import,omitempty" jsonschema:"true when the section is summarized from the repository's own rule files"`
}

// ProjectRulesProposalsInput is the input of project_rules_proposals.
type ProjectRulesProposalsInput struct {
	Project string `json:"project" jsonschema:"the project's name (e.g. quiz-app) or id"`
	Status  string `json:"status,omitempty" jsonschema:"open, accepted, rejected or superseded; all when empty"`
}

// Register adds the project tools to the MCP server.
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

	mcp.AddTool(s, &mcp.Tool{
		Name: "project_rules_propose",
		Description: "Propose a change to ONE section of a project's rules: its whole new Markdown, or its removal. " +
			"Nothing changes until a human accepts the proposal on the project's Rules tab; a newer proposal for the same " +
			"section replaces your open one. For an import, propose each section separately with import true and the files in sources. " +
			"Read the current rules with project_rules first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectRulesProposeInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		p, err := svc.Resolve(ctx, actor, in.Project)
		if err != nil {
			return nil, nil, err
		}
		kind := projects.ProposalEdit
		if in.Import {
			kind = projects.ProposalImport
		}
		pr, err := svc.ProposeRules(ctx, actor, p.ID, projects.ProposalInput{Key: in.Section, Title: in.Title, Body: in.Body,
			Remove: in.Remove, Summary: in.Summary, Sources: in.Sources, Kind: kind})
		if err != nil {
			return nil, nil, err
		}
		what := "changes"
		switch {
		case pr.Remove:
			what = "removes"
		case pr.BaseTitle == "":
			what = "adds"
		}
		return mcpx.Text(fmt.Sprintf("Proposal %s %s the section %s of %s (written against rules version %d). "+
			"It waits for a human: /app/projects/%s?tab=rules", pr.ID, what, pr.Key, p.Name, pr.BaseVersion, p.ID)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "project_rules_proposals",
		Description: "List the rules proposals of a project, newest first: section, status, summary and the human's note " +
			"on accepted or rejected ones. Use it to see what is still waiting and why a proposal was rejected.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectRulesProposalsInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		p, err := svc.Resolve(ctx, actor, in.Project)
		if err != nil {
			return nil, nil, err
		}
		list, err := svc.Proposals(ctx, actor, p.ID, strings.TrimSpace(in.Status))
		if err != nil {
			return nil, nil, err
		}
		if len(list) == 0 {
			return mcpx.Text("No rules proposals."), nil, nil
		}
		var b strings.Builder
		for _, pr := range list {
			fmt.Fprintf(&b, "%s  %s  section %s (base version %d)", pr.ID, pr.Status, pr.Key, pr.BaseVersion)
			if pr.Remove {
				b.WriteString(", removal")
			}
			if pr.AcceptedVersion > 0 {
				fmt.Fprintf(&b, ", became version %d", pr.AcceptedVersion)
			}
			if pr.Summary != "" {
				fmt.Fprintf(&b, "\n  summary: %s", pr.Summary)
			}
			if pr.DecisionNote != "" {
				fmt.Fprintf(&b, "\n  note: %s", pr.DecisionNote)
			}
			b.WriteString("\n")
		}
		return mcpx.Text(strings.TrimRight(b.String(), "\n")), nil, nil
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
