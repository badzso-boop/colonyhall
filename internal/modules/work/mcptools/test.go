// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package mcptools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/mcpx"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
)

// TestInput is the input of test_pass and test_fail (docs/27 10.1): an
// item's test or, with plan, the integration test of the whole plan branch.
type TestInput struct {
	Task        string          `json:"task,omitempty" jsonschema:"the work item you tested: P-12/3 or its id; leave empty for the plan's integration test"`
	Plan        string          `json:"plan,omitempty" jsonschema:"the plan whose whole branch you tested (P-12), for its integration test; leave empty for an item"`
	Commit      string          `json:"commit,omitempty" jsonschema:"the commit you tested (git rev-parse HEAD); for an item, refused when it has a newer one"`
	Environment string          `json:"environment,omitempty" jsonschema:"where you tested: local-preview or a staging environment"`
	Steps       []work.TestStep `json:"steps" jsonschema:"each step: ref (the E point, E3), action (what you did), expected, actual, ok"`
	FileIDs     []string        `json:"file_ids,omitempty" jsonschema:"ids of the files you uploaded before: screenshots, logs, request/response dumps"`
	Notes       string          `json:"notes,omitempty" jsonschema:"a short summary; a failure needs a failed step or a note"`
}

// errTestTarget: test_pass and test_fail take exactly one of task and plan.
var errTestTarget = errors.New("give either task (an item's test) or plan (the plan branch's integration test), not both")

func registerTestTools(s *mcp.Server, svc *work.Service, current CurrentActor) {
	test := func(ctx context.Context, in TestInput, pass bool) (*mcp.CallToolResult, any, error) {
		by, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		task, plan := strings.TrimSpace(in.Task), strings.TrimSpace(in.Plan)
		if (task == "") == (plan == "") {
			return nil, nil, errTestTarget
		}
		files := make([]ids.ID, 0, len(in.FileIDs))
		for _, f := range in.FileIDs {
			id, err := ids.Parse(strings.TrimSpace(f))
			if err != nil {
				return nil, nil, work.ErrInvalid
			}
			files = append(files, id)
		}
		v := work.Verdict{Pass: pass, Note: in.Notes, Commit: in.Commit, Environment: in.Environment, Steps: in.Steps, FileIDs: files}
		if plan != "" {
			p, err := svc.Plans.Find(ctx, by, plan)
			if err != nil {
				return nil, nil, err
			}
			if _, err := svc.PlanTest(ctx, by, p.ID, v); err != nil {
				return nil, nil, err
			}
			if pass {
				return mcpx.Text(p.Ref() + " passed the integration test; it waits for a human's acceptance."), nil, nil
			}
			return mcpx.Text(p.Ref() + " failed the integration test; the orchestrator creates fix items."), nil, nil
		}
		it, _, err := svc.FindItem(ctx, by, task, ids.Nil)
		if err != nil {
			return nil, nil, err
		}
		if it, err = svc.Test(ctx, by, it.ID, v); err != nil {
			return nil, nil, err
		}
		_, p, err := svc.Get(ctx, by, it.ID)
		if err != nil {
			return nil, nil, err
		}
		ref := work.Ref(p.Number, it.Number)
		if it.State == work.StateFix {
			return mcpx.Text(fmt.Sprintf("%s went back to its worker with the failed steps (fix round %d).", ref, it.Rounds)), nil, nil
		}
		return mcpx.Text(ref + " passed the test; it waits for integration."), nil, nil
	}

	mcp.AddTool(s, &mcp.Tool{
		Name: "test_pass",
		Description: "Tester: the item (task) or the whole plan branch (plan) works against its E points (10.1). Report each " +
			"step you tried; an item moves on to integration, a plan to the human's acceptance.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TestInput) (*mcp.CallToolResult, any, error) {
		return test(ctx, in, true)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "test_fail",
		Description: "Tester: the item (task) or the whole plan branch (plan) does not work (10.1). Report each step with " +
			"what you expected and what happened (ok: false for the failed ones); an item goes back to its worker, a plan's " +
			"failure to the orchestrator for fix items. Never fix the code yourself.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TestInput) (*mcp.CallToolResult, any, error) {
		return test(ctx, in, false)
	})
}
