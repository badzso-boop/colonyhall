// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package mcptools gives agents the work tools of the Focus plan (docs/27
// 7.6, 8, 13.4): the orchestrator's work_create, work_update, work_assign,
// work_cancel, work_list, work_breakdown_submit and plan_status_post; the
// worker's work_start, work_block and work_submit; the reviewer's work_diff,
// review_pass and review_fail (9.1); the tester's test_pass and test_fail
// (10.1); the supervisor's plan_pause and supervisor_flag (11); and
// work_get for all.
package mcptools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/mcpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/plans"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
)

// CurrentActor returns the calling actor with its up-to-date state.
type CurrentActor func(ctx context.Context) (identity.Actor, error)

// Directory finds a worker by handle.
type Directory interface {
	ActorByHandle(ctx context.Context, workspaceID ids.ID, handle string) (identity.Actor, error)
}

// TaskRef names a work item.
type TaskRef struct {
	Task string `json:"task" jsonschema:"the work item: P-12/3 or its id"`
}

// ListInput is the input of work_list.
type ListInput struct {
	Plan string `json:"plan,omitempty" jsonschema:"the plan: P-12, 12 or its id; your own open items when empty"`
}

// BudgetStatusInput is the input of budget_status (7.6, 7.7).
type BudgetStatusInput struct {
	Plan string `json:"plan,omitempty" jsonschema:"optional plan: P-12, 12 or its id for plan overrides and cost estimate"`
}

// ItemFields are the fields of a work item (7.1).
type ItemFields struct {
	Title        string   `json:"title" jsonschema:"what the item delivers, in one line"`
	Description  string   `json:"description,omitempty" jsonschema:"5-20 lines, enough to understand the item on its own"`
	Size         string   `json:"size" jsonschema:"S (at most 2 hours) or M (at most a day); split anything larger"`
	Refs         []string `json:"refs" jsonschema:"the plan blocks it implements (4.2 or block ids) and its K/E ids; at least one E"`
	Areas        []string `json:"areas,omitempty" jsonschema:"path patterns it touches (backend/src/quiz/**, migrations/); items with overlapping areas never run at once"`
	RuleSections []string `json:"rule_sections,omitempty" jsonschema:"the project rules sections the worker needs (testing, migrations, ...)"`
	DependsOn    []string `json:"depends_on,omitempty" jsonschema:"items it waits for: their numbers (3) or P-12/3"`
	Project      string   `json:"project,omitempty" jsonschema:"the project's name or id; the plan's project when empty"`
	SkipTest     bool     `json:"skip_test,omitempty" jsonschema:"no test step (documentation only, test refactor); review is never skipped"`
	TestKind     string   `json:"test_kind,omitempty" jsonschema:"the test step: web, api or cli"`
	Environment  string   `json:"environment,omitempty" jsonschema:"the environment it is tried in (local-preview, staging)"`
	SessionName  string   `json:"session_name,omitempty" jsonschema:"the coder's session name in the item's thread: <verb>-<object>[-<context>], e.g. add-quiz-result-api-dto (the session_name rules); made from the title when empty"`
}

// CreateFields are the fields only work_create takes.
type CreateFields struct {
	Kind string `json:"kind,omitempty" jsonschema:"docs for a documentation item of the plan's documenter (no E needed, no test step; it depends on the code items it documents); code (default) otherwise"`
}

// CreateInput is the input of work_create.
type CreateInput struct {
	Plan string `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
	ItemFields
	CreateFields
}

// UpdateInput is the input of work_update.
type UpdateInput struct {
	Task string `json:"task" jsonschema:"the work item: P-12/3 or its id"`
	ItemFields
}

// AssignInput is the input of work_assign.
type AssignInput struct {
	Task   string `json:"task" jsonschema:"the work item: P-12/3 or its id"`
	Worker string `json:"worker" jsonschema:"the worker's handle (one of the plan's workers)"`
}

// ReasonInput is the input of work_cancel and work_block.
type ReasonInput struct {
	Task   string `json:"task" jsonschema:"the work item: P-12/3 or its id"`
	Reason string `json:"reason" jsonschema:"why, in one or two sentences"`
}

// PlanInput is the input of work_breakdown_submit.
type PlanInput struct {
	Plan string `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
}

// StatusInput is the input of plan_status_post.
type StatusInput struct {
	Plan string `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
	Text string `json:"text" jsonschema:"the status: done, in review, blocked (and why), what comes next"`
}

// PauseInput is the input of plan_pause.
type PauseInput struct {
	Plan   string `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
	Reason string `json:"reason" jsonschema:"why new work must stop, for the human who resumes it"`
}

// FlagInput is the input of supervisor_flag.
type FlagInput struct {
	Plan string `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
	Task string `json:"task,omitempty" jsonschema:"the work item it is about: P-12/3 or its number (required for the reviewer)"`
	To   string `json:"to" jsonschema:"who acts on it: orchestrator, reviewer (the item's) or human (in the hourly combined notice)"`
	Text string `json:"text" jsonschema:"the finding: what contradicts what (cite the plan block), and what you suggest"`
}

// RunsListInput is the input of runs_list.
type RunsListInput struct {
	Plan  string `json:"plan" jsonschema:"the plan: P-12, 12 or its id"`
	Task  string `json:"task,omitempty" jsonschema:"only this work item's assignee: P-12/3 or its number; every agent of the plan when empty"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many runs, newest first (default 20, at most 200)"`
}

// SubmitInput is the input of work_submit.
type SubmitInput struct {
	Task       string           `json:"task" jsonschema:"the work item: P-12/3 or its id"`
	Summary    string           `json:"summary" jsonschema:"what you changed and how you checked it"`
	Checklist  []work.CheckItem `json:"checklist" jsonschema:"every Definition of Done point: item, status ok or n.a., note (required for n.a.)"`
	Commit     string           `json:"commit" jsonschema:"the commit you pushed to your task branch (git rev-parse HEAD)"`
	TestRun    string           `json:"test_run,omitempty" jsonschema:"the id of your passed local test run (colony test -level unit with the project's ci_quick); not for a documentation item"`
	DocImpact  string           `json:"doc_impact,omitempty" jsonschema:"one line: what changed for users, the API or operations, or none (required when the plan has a documenter)"`
	Files      []string         `json:"files,omitempty" jsonschema:"every file you changed (git diff --name-only against the base); required for a documentation item (only the project's documentation paths)"`
	Deviations []string         `json:"deviations,omitempty" jsonschema:"documentation item: each place where the code deviates from the plan; the orchestrator gets them"`
}

// ReviewPassInput is the input of review_pass.
type ReviewPassInput struct {
	Task        string       `json:"task" jsonschema:"the work item: P-12/3 or its id"`
	Commit      string       `json:"commit" jsonschema:"the commit you reviewed (from work_diff); refused when the item has a newer one"`
	Notes       string       `json:"notes,omitempty" jsonschema:"a short note on the review"`
	Suggestions []Suggestion `json:"suggestions,omitempty" jsonschema:"non-blocking findings: they go into the pull request description"`
}

// Suggestion is a non-blocking finding of review_pass.
type Suggestion struct {
	File   string `json:"file,omitempty" jsonschema:"the file"`
	Line   int    `json:"line,omitempty" jsonschema:"the line"`
	Reason string `json:"reason" jsonschema:"what to improve and why"`
	Ref    string `json:"ref,omitempty" jsonschema:"a project rule or a § of the plan"`
}

// ReviewFailInput is the input of review_fail.
type ReviewFailInput struct {
	Task     string         `json:"task" jsonschema:"the work item: P-12/3 or its id"`
	Commit   string         `json:"commit" jsonschema:"the commit you reviewed (from work_diff); refused when the item has a newer one"`
	Findings []work.Finding `json:"findings" jsonschema:"each: file, line, severity (blocking or suggested), reason, ref (a rule or a § of the plan); at least one blocking"`
	Notes    string         `json:"notes,omitempty" jsonschema:"a short note on the review"`
}

func (f ItemFields) input() work.ItemInput {
	return work.ItemInput{Title: f.Title, Description: f.Description, Project: f.Project, Size: strings.ToUpper(strings.TrimSpace(f.Size)),
		Refs: f.Refs, Areas: f.Areas, RuleSections: f.RuleSections, DependsOn: f.DependsOn, SkipTest: f.SkipTest,
		TestKind: f.TestKind, Environment: f.Environment, SessionName: f.SessionName}
}

func describe(p plans.Plan, it work.Item) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s [%s] size %s, wave %d", work.Ref(p.Number, it.Number), it.Title, it.State, it.Size, it.Wave)
	if it.SessionName != "" {
		fmt.Fprintf(&b, ", session %s", it.SessionName)
	}
	if it.Branch != "" {
		fmt.Fprintf(&b, ", branch %s", it.Branch)
	}
	if it.Rounds > 0 {
		fmt.Fprintf(&b, ", %d fix round(s)", it.Rounds)
	}
	if len(it.Refs) > 0 {
		fmt.Fprintf(&b, "\n  refs: %s", strings.Join(it.Refs, ", "))
	}
	if len(it.Areas) > 0 {
		fmt.Fprintf(&b, "\n  areas: %s", strings.Join(it.Areas, ", "))
	}
	if it.BlockedReason != "" {
		fmt.Fprintf(&b, "\n  blocked: %s", it.BlockedReason)
	}
	return b.String()
}

func detail(p plans.Plan, it work.Item) string {
	var b strings.Builder
	b.WriteString(describe(p, it))
	if it.Description != "" {
		fmt.Fprintf(&b, "\n\n%s", it.Description)
	}
	if len(it.Findings) > 0 {
		b.WriteString("\n\nFindings of the last review or test:")
		for _, f := range it.Findings {
			loc := f.File
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", f.File, f.Line)
			}
			fmt.Fprintf(&b, "\n- [%s] %s %s", f.Severity, loc, f.Reason)
		}
	}
	return b.String()
}

// Register adds the work tools to the MCP server.
func Register(s *mcp.Server, svc *work.Service, dir Directory, current CurrentActor) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "work_get",
		Description: "Read a work item (P-12/3): state, refs, areas, branch, the last findings.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TaskRef) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		it, p, err := svc.FindItem(ctx, by, in.Task, ids.Nil)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(detail(p, it)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "work_list",
		Description: "List a plan's work items by number with their state, or your own open items.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ListInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		var lines []string
		if strings.TrimSpace(in.Plan) == "" {
			items, err := svc.Mine(ctx, by)
			if err != nil {
				return nil, nil, err
			}
			for _, it := range items {
				_, p, err := svc.Get(ctx, by, it.ID)
				if err != nil {
					return nil, nil, err
				}
				lines = append(lines, describe(p, it))
			}
		} else {
			p, err := findPlan(ctx, svc, by, in.Plan)
			if err != nil {
				return nil, nil, err
			}
			items, _, err := svc.List(ctx, by, p)
			if err != nil {
				return nil, nil, err
			}
			for _, it := range items {
				_, pl, _ := svc.Get(ctx, by, it.ID)
				lines = append(lines, describe(pl, it))
			}
		}
		if len(lines) == 0 {
			return mcpx.Text("No work items."), nil, nil
		}
		return mcpx.Text(strings.Join(lines, "\n")), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "work_create",
		Description: "Orchestrator: add a work item to a plan in breakdown (or in progress). One item is a vertical slice no larger " +
			"than a day, citing its § blocks and at least one E; a migration is its own item and comes first; items touching the " +
			"same shared files depend on each other. With a documenter on the plan, add documentation items (kind docs) " +
			"that depend on the code items they document.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CreateInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		ii := in.input()
		ii.Kind = in.Kind
		c, err := svc.Create(ctx, by, in.Plan, ii)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("Created %s (wave %d).", c.Ref, c.Item.Wave)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "work_update",
		Description: "Orchestrator: replace the fields of a work item that is not assigned yet (send every field).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UpdateInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		it, err := svc.Update(ctx, by, in.Task, ids.Nil, in.input())
		if err != nil {
			return nil, nil, err
		}
		_, p, err := svc.Get(ctx, by, it.ID)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text("Updated " + describe(p, it)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "work_assign",
		Description: "Orchestrator: name the worker of a new item. The server assigns it as soon as its dependencies are " +
			"integrated, its areas are free and the worker has room; otherwise it picks a free worker itself.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in AssignInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		w, err := dir.ActorByHandle(ctx, by.WorkspaceID, strings.TrimPrefix(strings.TrimSpace(in.Worker), "@"))
		if err != nil {
			return nil, nil, work.ErrWorkerInvalid
		}
		it, err := svc.Assign(ctx, by, in.Task, ids.Nil, w.ID)
		if err != nil {
			return nil, nil, err
		}
		_, p, err := svc.Get(ctx, by, it.ID)
		if err != nil {
			return nil, nil, err
		}
		if it.State == work.StateNew {
			return mcpx.Text(fmt.Sprintf("%s waits for @%s (dependencies, areas or room).", work.Ref(p.Number, it.Number), w.Handle)), nil, nil
		}
		return mcpx.Text(fmt.Sprintf("%s is assigned to @%s.", work.Ref(p.Number, it.Number), w.Handle)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "work_cancel",
		Description: "Orchestrator: cancel a work item that is no longer needed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ReasonInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		it, err := svc.Cancel(ctx, by, in.Task, ids.Nil, in.Reason)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("Cancelled item %d.", it.Number)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "work_breakdown_submit",
		Description: "Orchestrator: the breakdown is done. The server checks it (every K and E covered, every item has an E, " +
			"no L size, no dependency cycle, no overlapping areas within a wave, every reference live); a failing breakdown " +
			"comes back with the list, a passing one goes to a human for approval (or straight to assignment).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PlanInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		bd, err := svc.SubmitBreakdown(ctx, by, in.Plan)
		var be *work.BreakdownError
		if errors.As(err, &be) {
			var b strings.Builder
			b.WriteString("The breakdown does not pass the checks; fix these and submit again:")
			for _, p := range be.Problems {
				if p.Item > 0 {
					fmt.Fprintf(&b, "\n- item %d: %s", p.Item, p.Text)
				} else {
					fmt.Fprintf(&b, "\n- %s", p.Text)
				}
			}
			return nil, nil, errors.New(b.String())
		}
		if err != nil {
			return nil, nil, err
		}
		if bd.Run.BreakdownState == work.BreakdownApproved {
			return mcpx.Text(fmt.Sprintf("The breakdown passed (%d waves); the assignment started.", bd.Waves)), nil, nil
		}
		return mcpx.Text(fmt.Sprintf("The breakdown passed (%d waves) and waits for a human's approval.", bd.Waves)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "plan_status_post",
		Description: "Orchestrator: post the plan's status in its thread: after the breakdown, per wave, once a day, or when a " +
			"human is needed. Everything else shows on the Tasks tab.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in StatusInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		if err := svc.StatusPost(ctx, by, in.Plan, in.Text); err != nil {
			return nil, nil, err
		}
		return mcpx.Text("Posted."), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "plan_pause",
		Description: "Supervisor: pause a running plan (11): no new item starts, the running ones finish. Only a human resumes it, " +
			"so use it only for a problem that must stop new work; otherwise supervisor_flag.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PauseInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		p, err := svc.PausePlan(ctx, by, in.Plan, in.Reason)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("%s is paused; a human gets your reason in the combined notice.", p.Ref())), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "supervisor_flag",
		Description: "Supervisor: report a finding that needs judgement (11): a deviation from the plan, an item against the " +
			"plan's non-goals, contradicting answers of the orchestrator. The orchestrator or the item's reviewer gets it in the " +
			"item's thread; a human in the hourly combined notice.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in FlagInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		if _, err := svc.Flag(ctx, by, work.FlagInput{Plan: in.Plan, Item: in.Task, Target: strings.TrimSpace(in.To), Text: in.Text}); err != nil {
			return nil, nil, err
		}
		return mcpx.Text("Flagged."), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "runs_list",
		Description: "Supervisor: the latest runs of the plan's agents (or of one item's assignee), newest first: when, " +
			"who, the item whose thread it ran in, status, duration and the error id. To judge a stall or failed runs (11); " +
			"the error details are for humans only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in RunsListInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		list, err := svc.PlanRuns(ctx, by, in.Plan, in.Task, in.Limit)
		if err != nil {
			return nil, nil, err
		}
		if len(list) == 0 {
			return mcpx.Text("No runs."), nil, nil
		}
		var sb strings.Builder
		for _, r := range list {
			fmt.Fprintf(&sb, "- %s %s", r.CreatedAt.UTC().Format(time.RFC3339), r.Agent)
			if r.Item != "" {
				fmt.Fprintf(&sb, " in %s", r.Item)
			}
			fmt.Fprintf(&sb, ": %s, %ds", r.Status, r.DurationMS/1000)
			if r.ErrorID != ids.Nil {
				fmt.Fprintf(&sb, " [error:%s]", r.ErrorID)
			}
			sb.WriteString("\n")
		}
		return mcpx.Text(sb.String()), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "work_start",
		Description: "Worker: start (or resume after a fix request or a block) the work item assigned to you.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TaskRef) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		it, err := svc.Start(ctx, by, in.Task)
		if err != nil {
			return nil, nil, err
		}
		_, p, err := svc.Get(ctx, by, it.ID)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text("Started " + detail(p, it)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "work_block",
		Description: "Worker: you cannot go on with the item at all (an open question alone does not block: keep working on " +
			"the rest). The orchestrator is told.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ReasonInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		if _, err := svc.Block(ctx, by, in.Task, in.Reason); err != nil {
			return nil, nil, err
		}
		return mcpx.Text("Blocked; the orchestrator is told. work_start when you can go on."), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "work_submit",
		Description: "Worker or documenter: hand the item over for review: a summary, the Definition of Done checklist (each point ok, or n.a. " +
			"with a reason), the commit you pushed to your task branch and your passed local test run (ci_quick); with a documenter on the " +
			"plan also doc_impact. A documentation item gives the files it changed and the deviations from the plan instead of a test run.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SubmitInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		var run ids.ID
		if t := strings.TrimSpace(in.TestRun); t != "" {
			if run, err = ids.Parse(t); err != nil {
				return nil, nil, work.ErrTestRun
			}
		}
		it, err := svc.Submit(ctx, by, in.Task, work.SubmitInput{Summary: in.Summary, Checklist: in.Checklist, Commit: in.Commit, TestRunID: run,
			DocImpact: in.DocImpact, Files: in.Files, Deviations: in.Deviations})
		if err != nil {
			return nil, nil, err
		}
		_, p, err := svc.Get(ctx, by, it.ID)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("%s is waiting for review.", work.Ref(p.Number, it.Number))), nil, nil
	})

	registerReview(s, svc, current)

	mcp.AddTool(s, &mcp.Tool{
		Name: "budget_status",
		Description: "Orchestrator/Supervisor: subscription 5-hour and weekly budget pacing status per account (daily used/allowed/remaining, " +
			"overrun, resets, waiting items, and optional plan cost estimate).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BudgetStatusInput) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		var planPtr *ids.ID
		if strings.TrimSpace(in.Plan) != "" {
			pid, err := findPlan(ctx, svc, by, in.Plan)
			if err != nil {
				return nil, nil, err
			}
			planPtr = &pid
		}
		ov, err := svc.BudgetOverview(ctx, by, planPtr)
		if err != nil {
			return nil, nil, err
		}
		var lines []string
		lines = append(lines, fmt.Sprintf("Settings: daily_cap=%.0f%%, 5h_limit=%d%%, reserve=%d%% (%s)",
			ov.Settings.DailyShareCap, ov.Settings.FiveHourStartLimit, ov.Settings.WeeklyReserve, ov.Settings.Timezone))
		for _, a := range ov.Accounts {
			line := fmt.Sprintf("- %s (%s): today %.1f/%.1f%% (left %.1f%%, overrun %.1f%%), 5h %.0f%%, week %.0f%% [%s]",
				a.Label, a.AccountKey, a.DailyUsedPct, a.DailyAllowancePct, a.DailyRemainingPct, a.DailyOverrunPct,
				a.FiveHourPct, a.SevenDayPct, a.Status)
			if a.WaitUntil != nil {
				line += " until " + a.WaitUntil.Format("2006-01-02T15:04Z07:00")
			}
			lines = append(lines, line)
		}
		if len(ov.WaitingItems) > 0 {
			lines = append(lines, fmt.Sprintf("Waiting items (%d):", len(ov.WaitingItems)))
			for _, w := range ov.WaitingItems {
				lines = append(lines, fmt.Sprintf("- %s %s (%s): %s", w.Ref, w.Title, w.Size, w.WaitReason))
			}
		}
		if ov.PlanEstimate != nil {
			e := ov.PlanEstimate
			lines = append(lines, fmt.Sprintf("Plan estimate: %dS+%dM items -> %d-%d runs (~%.1f%% weekly)",
				e.SItems, e.MItems, e.EstimatedRunsMin, e.EstimatedRunsMax, e.EstimatedWeeklyPct))
		}
		return mcpx.Text(strings.Join(lines, "\n")), nil, nil
	})
}

func registerReview(s *mcp.Server, svc *work.Service, current CurrentActor) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "work_diff",
		Description: "Reviewer: what to review for a submitted work item: the task, the cited plan blocks, the project's review " +
			"checklist and rules, the worker's summary and local test run, the earlier findings on a re-review, and the git " +
			"commands that show the diff in the project's checkout on your machine.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TaskRef) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		text, err := svc.Brief(ctx, by, in.Task)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(text), nil, nil
	})

	verdict := func(ctx context.Context, task string, v work.Verdict) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		it, _, err := svc.FindItem(ctx, by, task, ids.Nil)
		if err != nil {
			return nil, nil, err
		}
		it, err = svc.Review(ctx, by, it.ID, v)
		if err != nil {
			return nil, nil, err
		}
		_, p, err := svc.Get(ctx, by, it.ID)
		if err != nil {
			return nil, nil, err
		}
		ref := work.Ref(p.Number, it.Number)
		switch it.State {
		case work.StateFix:
			return mcpx.Text(fmt.Sprintf("%s went back to its worker (fix round %d).", ref, it.Rounds)), nil, nil
		case work.StateTest:
			return mcpx.Text(ref + " passed the review; it waits for testing."), nil, nil
		default:
			return mcpx.Text(ref + " passed the review; it waits for integration."), nil, nil
		}
	}

	mcp.AddTool(s, &mcp.Tool{
		Name: "review_pass",
		Description: "Reviewer: the item's commit is fine (9.1). Non-blocking suggestions go into the pull request " +
			"description; the item moves on to testing or integration.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ReviewPassInput) (*mcp.CallToolResult, any, error) {
		fs := make([]work.Finding, 0, len(in.Suggestions))
		for _, sg := range in.Suggestions {
			fs = append(fs, work.Finding{File: sg.File, Line: sg.Line, Severity: "suggested", Reason: sg.Reason, Ref: sg.Ref})
		}
		return verdict(ctx, in.Task, work.Verdict{Pass: true, Findings: fs, Note: in.Notes, Commit: in.Commit})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "review_fail",
		Description: "Reviewer: the item's commit needs fixes (9.1). Only blocking findings send it back to its worker; " +
			"give each with file, line, reason and a reference (a project rule or a § of the plan).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ReviewFailInput) (*mcp.CallToolResult, any, error) {
		return verdict(ctx, in.Task, work.Verdict{Pass: false, Findings: in.Findings, Note: in.Notes, Commit: in.Commit})
	})

	registerTestTools(s, svc, current)
}

func findPlan(ctx context.Context, svc *work.Service, by identity.Actor, ref string) (ids.ID, error) {
	p, err := svc.Plans.Find(ctx, by, ref)
	if err != nil {
		return ids.Nil, err
	}
	return p.ID, nil
}
