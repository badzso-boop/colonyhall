// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package mcptools gives agents the plan tools of the Focus plan (docs/27
// 5.1-5.4, F1a): plan_list, plan_create, plan_read, plan_submit,
// plan_request_delete and plan_propose_ready. The plan itself is a file in
// the project's repository; these tools tell the server about its versions.
package mcptools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/mcpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/planfile"
	"colonyhall/internal/platform/ids"
)

// CurrentActor returns the calling actor with its up-to-date state.
type CurrentActor func(ctx context.Context) (identity.Actor, error)

// PlanListInput is the input of plan_list.
type PlanListInput struct {
	State string `json:"state,omitempty" jsonschema:"only plans in this state: draft, ready, paused or cancelled"`
}

// PlanCreateInput is the input of plan_create.
type PlanCreateInput struct {
	Title   string `json:"title" jsonschema:"the plan's title"`
	Message string `json:"message" jsonschema:"the id of a message in the conversation the plan grows out of; the plan's thread is that message's thread"`
	Project string `json:"project,omitempty" jsonschema:"the project's name or id; omitted, the channel's project when it has exactly one"`
}

// PlanRef names a plan.
type PlanRef struct {
	Plan string `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
}

// PlanReadInput is the input of plan_read.
type PlanReadInput struct {
	Plan          string   `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
	Sections      []string `json:"sections,omitempty" jsonschema:"only these chapters (e.g. 3, 6) or blocks (4.2, K1, E3); the whole plan when empty"`
	SinceRevision int      `json:"since_revision,omitempty" jsonschema:"only what changed since this revision"`
}

// PlanSubmitInput is the input of plan_submit.
type PlanSubmitInput struct {
	Plan    string `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
	Commit  string `json:"commit" jsonschema:"the commit you pushed the file at (git rev-parse HEAD)"`
	Content string `json:"content" jsonschema:"the whole plan file as pushed"`
}

// PlanDeleteInput is the input of plan_request_delete.
type PlanDeleteInput struct {
	Plan    string   `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
	Blocks  []string `json:"blocks" jsonschema:"the blocks to delete: ids or numbers (4.2)"`
	Reason  string   `json:"reason" jsonschema:"why, in one sentence"`
	Message string   `json:"message" jsonschema:"the id of the human's message in the plan's thread that asked for the delete"`
}

// Register adds the plan tools to the MCP server.
func Register(s *mcp.Server, svc *plans.Service, current CurrentActor) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "plan_list",
		Description: "List the workspace's plans (P-NN): title, state, file and branch.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PlanListInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		list, err := svc.List(ctx, actor, in.State)
		if err != nil {
			return nil, nil, err
		}
		if len(list) == 0 {
			return mcpx.Text("No plans yet."), nil, nil
		}
		var b strings.Builder
		for _, p := range list {
			fmt.Fprintf(&b, "%s %s [%s] %s on branch %s\n", p.Ref(), p.Title, p.State, p.FilePath, p.PlanBranch)
		}
		return mcpx.Text(strings.TrimRight(b.String(), "\n")), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "plan_create",
		Description: "Start a plan (P-NN) in the conversation of a message, with you as its architect. It returns the file path, " +
			"the plan branch and the template (chapters 1-11 with block ids): commit it there, push, then plan_submit.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PlanCreateInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		mid, err := ids.Parse(strings.TrimSpace(in.Message))
		if err != nil {
			return nil, nil, plans.ErrThreadInvalid
		}
		ci := plans.CreateInput{Title: in.Title, FromMessageID: mid, Project: in.Project}
		if actor.Kind == identity.KindAgent {
			ci.ArchitectID = &actor.ID
		}
		c, err := svc.Create(ctx, actor, ci)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("Created %s. File: %s, branch: %s.\n%s\nThe template to commit:\n\n%s",
			c.Plan.Ref(), c.Plan.FilePath, c.Plan.PlanBranch, rulesText, c.File)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "plan_read",
		Description: "Read a plan: its last valid version, split into numbered blocks (§4.2, K1, E3), or only some chapters or " +
			"blocks, or only what changed since a revision.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PlanReadInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		p, err := svc.Find(ctx, actor, in.Plan)
		if err != nil {
			return nil, nil, err
		}
		d, changes, err := svc.ChangesSince(ctx, actor, p.ID, max(in.SinceRevision, 0))
		if errors.Is(err, plans.ErrNoValidRevision) {
			return mcpx.Text(fmt.Sprintf("%s has no valid version yet: commit the file %s on %s, push, then plan_submit.\n%s\n"+
				"The template to commit:\n\n%s", p.Ref(), p.FilePath, p.PlanBranch, rulesText, svc.Template(ctx, p))), nil, nil
		}
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(formatDoc(d, changes, in.SinceRevision > 0, in.Sections)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "plan_submit",
		Description: "Tell the server about a version of the plan file you pushed. It checks the structure and the append-only " +
			"rule (only new blocks, text added at a block's end, superseded_by or an approved deleted= mark) and answers " +
			"with the problems; fix them in a new commit, never by rewriting history.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PlanSubmitInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		p, err := svc.Find(ctx, actor, in.Plan)
		if err != nil {
			return nil, nil, err
		}
		res, err := svc.Submit(ctx, actor, p.ID, in.Commit, in.Content)
		if err != nil {
			return nil, nil, err
		}
		r := res.Revision
		switch {
		case res.Duplicate:
			return mcpx.Text(fmt.Sprintf("%s revision %d already has this commit and content; nothing new.", p.Ref(), r.Revision)), nil, nil
		case r.Valid:
			return mcpx.Text(fmt.Sprintf("%s revision %d accepted.", p.Ref(), r.Revision)), nil, nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s revision %d breaks the plan's rules; the plan keeps reading the last valid revision. Fix these in a new commit:\n", p.Ref(), r.Revision)
		for _, pr := range r.Problems {
			fmt.Fprintf(&b, "- %s\n", pr)
		}
		return mcpx.Text(strings.TrimRight(b.String(), "\n")), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "plan_request_delete",
		Description: "Ask a human to delete blocks of a plan, only when a human asked for it in the plan's thread (cite that message). " +
			"When approved, mark each block deleted=<request id> in the file (its text stays) and submit.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PlanDeleteInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		p, err := svc.Find(ctx, actor, in.Plan)
		if err != nil {
			return nil, nil, err
		}
		mid, err := ids.Parse(strings.TrimSpace(in.Message))
		if err != nil {
			return nil, nil, plans.ErrDeleteMessage
		}
		q, err := svc.RequestDelete(ctx, actor, p.ID, plans.DeleteInput{BlockIDs: in.Blocks, Reason: in.Reason, MessageID: mid})
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("Delete request %s for %d block(s) of %s waits for a human. When approved, add deleted=%s to their comments.",
			q.ID, len(q.BlockIDs), p.Ref(), q.ID)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "plan_propose_ready",
		Description: "Say a plan is complete (chapters 1-6 filled, every requirement with an acceptance criterion); a human decides on Go (\"Mehet\" in Hungarian).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PlanRef) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		p, err := svc.Find(ctx, actor, in.Plan)
		if err != nil {
			return nil, nil, err
		}
		if _, err := svc.ProposeReady(ctx, actor, p.ID); err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("%s is proposed as Ready; a human decides.", p.Ref())), nil, nil
	})
}

// rulesText is the short form of the file rules (docs/27 5.1-5.3) the
// architect gets with the template.
const rulesText = "Rules: every block starts with <!-- §id=<new lowercase UUID> kind=<chapter|heading|paragraph|list|table|code|requirement|acceptance|note> -->; " +
	"requirements have ref=K<n>, acceptance criteria ref=E<n>. Never change or remove a block: add new ones, add text at a block's end, " +
	"or supersede it (a new block, and superseded_by=<new id> on the old one). Chapters 1-11 stay; extra chapters (n=8a) only before 9."

func formatDoc(d plans.Doc, changes []plans.Change, onlyChanges bool, sections []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s [%s], revision %d", d.Plan.Ref(), d.Plan.Title, d.Plan.State, d.Revision.Revision)
	if d.Revision.CommitSHA != "" {
		fmt.Fprintf(&b, " (commit %s)", d.Revision.CommitSHA[:min(len(d.Revision.CommitSHA), 12)])
	}
	b.WriteString("\n")
	if onlyChanges {
		if len(changes) == 0 {
			b.WriteString("\nNothing changed.\n")
		}
		for _, c := range changes {
			fmt.Fprintf(&b, "\n[%s] ", c.Kind)
			writeBlock(&b, c.Block)
		}
		return b.String()
	}
	for _, blk := range d.Doc.Blocks {
		if len(sections) > 0 && !wanted(blk, sections) {
			continue
		}
		b.WriteString("\n")
		writeBlock(&b, blk)
	}
	return b.String()
}

func wanted(b planfile.Block, sections []string) bool {
	for _, s := range sections {
		s = strings.TrimPrefix(strings.TrimSpace(s), "§")
		if s == b.ChapterKey || s == b.Number || s == b.ID || (b.Ref != "" && strings.EqualFold(s, b.Ref)) {
			return true
		}
	}
	return false
}

func writeBlock(b *strings.Builder, blk planfile.Block) {
	marks := []string{}
	if blk.Ref != "" {
		marks = append(marks, blk.Ref)
	}
	if blk.SupersededBy != "" {
		marks = append(marks, "superseded by "+blk.SupersededBy)
	}
	if blk.Deleted != "" {
		marks = append(marks, "deleted")
	}
	if blk.Kind == planfile.KindChapter {
		fmt.Fprintf(b, "%s\n", blk.Text)
		return
	}
	fmt.Fprintf(b, "§%s (%s, id %s", blk.Number, blk.Kind, blk.ID)
	if len(marks) > 0 {
		fmt.Fprintf(b, "; %s", strings.Join(marks, "; "))
	}
	fmt.Fprintf(b, ")\n%s\n", blk.Text)
}
