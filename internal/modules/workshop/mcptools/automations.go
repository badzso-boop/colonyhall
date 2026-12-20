// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package mcptools

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/platform/ids"
)

type autoTriggerArgs struct {
	Kind     string `json:"kind" jsonschema:"cron, at, message, or webhook"`
	Cron     string `json:"cron,omitempty" jsonschema:"5-field cron expression when kind=cron"`
	Timezone string `json:"timezone,omitempty" jsonschema:"IANA timezone, default Europe/Budapest"`
	CatchUp  string `json:"catch_up,omitempty" jsonschema:"once or skip"`
	At       string `json:"at,omitempty" jsonschema:"RFC 3339 or YYYY-MM-DD HH:MM when kind=at"`
	Channel  string `json:"channel,omitempty" jsonschema:"channel UUID or #name when kind=message"`
	Contains string `json:"contains,omitempty" jsonschema:"substring filter when kind=message"`
}

type autoActionArgs struct {
	Kind          string         `json:"kind" jsonschema:"post_message, ask_agent, or run_tool"`
	Body          string         `json:"body,omitempty" jsonschema:"message text when kind=post_message"`
	Agent         string         `json:"agent,omitempty" jsonschema:"agent handle when kind=ask_agent"`
	Prompt        string         `json:"prompt,omitempty" jsonschema:"prompt when kind=ask_agent"`
	ConnectorSlug string         `json:"connector_slug,omitempty" jsonschema:"connector slug when kind=run_tool"`
	Tool          string         `json:"tool,omitempty" jsonschema:"tool name when kind=run_tool"`
	Input         map[string]any `json:"input,omitempty" jsonschema:"tool JSON input when kind=run_tool"`
}

type autoOutputArgs struct {
	Channel      string `json:"channel" jsonschema:"output channel UUID or #name"`
	ThreadRootID string `json:"thread_root_id,omitempty" jsonschema:"optional thread root UUID"`
}

type autoDraftIn struct {
	Title   string          `json:"title" jsonschema:"short automation title (1-120 chars)"`
	Trigger autoTriggerArgs `json:"trigger"`
	Action  autoActionArgs  `json:"action"`
	Output  autoOutputArgs  `json:"output"`
}

type autoChangeIn struct {
	ID      string           `json:"id" jsonschema:"UUID of the existing automation to modify"`
	Title   string           `json:"title,omitempty"`
	Trigger *autoTriggerArgs `json:"trigger,omitempty"`
	Action  *autoActionArgs  `json:"action,omitempty"`
	Output  *autoOutputArgs  `json:"output,omitempty"`
}

type autoDeleteIn struct {
	ID string `json:"id" jsonschema:"UUID of the existing automation to delete"`
}

func buildAutomationInput(ctx context.Context, svc *workshop.Service, actor identity.Actor, title string, tr *autoTriggerArgs, ac *autoActionArgs, out *autoOutputArgs) (workshop.AutomationInput, error) {
	res := workshop.AutomationInput{Title: title}
	if tr != nil {
		at, err := workshop.ParseAutomationAt(tr.At, tr.Timezone)
		if err != nil {
			return res, err
		}
		res.Trigger = workshop.AutomationTrigger{
			Kind: tr.Kind, Cron: tr.Cron, Timezone: tr.Timezone, CatchUp: tr.CatchUp, At: at,
		}
		if tr.Kind == workshop.TriggerMessage {
			chID, err := svc.ResolveChannelID(ctx, actor, tr.Channel)
			if err != nil {
				return res, err
			}
			res.Trigger.Message = &workshop.AutomationMessageTrigger{ChannelID: chID, Contains: tr.Contains}
		}
	}
	if ac != nil {
		res.Action = workshop.AutomationAction{
			Kind: ac.Kind, Body: ac.Body, Agent: ac.Agent, Prompt: ac.Prompt,
			ConnectorSlug: ac.ConnectorSlug, Tool: ac.Tool, Input: workshop.MarshalJSONObj(ac.Input),
		}
	}
	if out != nil && out.Channel != "" {
		chID, err := svc.ResolveChannelID(ctx, actor, out.Channel)
		if err != nil {
			return res, err
		}
		var threadID ids.ID
		if out.ThreadRootID != "" {
			if parsed, err := ids.Parse(out.ThreadRootID); err == nil {
				threadID = parsed
			}
		}
		res.Output = workshop.AutomationOutput{ChannelID: chID, ThreadRootID: threadID}
	}
	return res, nil
}

// RegisterAutomations adds the 4 core automation-drafting tools (no "__" in
// names) so any agent can propose automations for a human to approve (#111).
func RegisterAutomations(s *mcp.Server, svc *workshop.Service, actor identity.Actor, current CurrentActor, r *http.Request) {
	if svc == nil || actor.Kind != identity.KindAgent {
		return
	}
	conversationOf := func(req *mcp.CallToolRequest) (ids.ID, ids.ID) {
		h := r.Header
		if req != nil && req.Extra != nil && req.Extra.Header != nil && req.Extra.Header.Get("X-Colonyhall-Channel") != "" {
			h = req.Extra.Header
		}
		ch, _ := ids.Parse(h.Get("X-Colonyhall-Channel"))
		th, _ := ids.Parse(h.Get("X-Colonyhall-Thread"))
		return ch, th
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "automation_draft",
		Description: "Draft a new automation and post an approval card in the current conversation. Runs only after a human approves it (max 5 open drafts, expires after 7 days).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in autoDraftIn) (*mcp.CallToolResult, any, error) {
		a, err := current(ctx)
		if err != nil {
			return failed(err), nil, nil
		}
		ch, th := conversationOf(req)
		autoIn, err := buildAutomationInput(ctx, svc, a, in.Title, &in.Trigger, &in.Action, &in.Output)
		if err != nil {
			return failed(err), nil, nil
		}
		draft, err := svc.DraftAutomation(ctx, a, ch, th, autoIn)
		if err != nil {
			return failed(err), nil, nil
		}
		return jsonText(map[string]any{
			"id": draft.ID.String(), "state": draft.State, "approval_id": draft.ApprovalID.String(),
			"expires_at": draft.ExpiresAt,
		}), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "automation_list",
		Description: "List the automations you have drafted and their current state.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		a, err := current(ctx)
		if err != nil {
			return failed(err), nil, nil
		}
		list, err := svc.ListAgentDraftedAutomations(ctx, a)
		if err != nil {
			return failed(err), nil, nil
		}
		items := make([]map[string]any, 0, len(list))
		for _, v := range list {
			items = append(items, map[string]any{
				"id": v.ID.String(), "title": v.Title, "state": v.State,
				"trigger_kind": v.Trigger.Kind, "action_kind": v.Action.Kind,
				"next_run_at": v.NextRunAt, "run_count": v.RunCount, "last_error": v.LastError,
			})
		}
		return jsonText(map[string]any{"automations": items}), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "automation_propose_change",
		Description: "Create a draft proposing changes to an existing automation; a human must approve it before the change is applied.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in autoChangeIn) (*mcp.CallToolResult, any, error) {
		a, err := current(ctx)
		if err != nil {
			return failed(err), nil, nil
		}
		targetID, err := ids.Parse(in.ID)
		if err != nil {
			return failed(workshop.ErrNotFound), nil, nil
		}
		ch, th := conversationOf(req)
		autoIn, err := buildAutomationInput(ctx, svc, a, in.Title, in.Trigger, in.Action, in.Output)
		if err != nil {
			return failed(err), nil, nil
		}
		draft, err := svc.ProposeAutomationChange(ctx, a, ch, th, targetID, autoIn)
		if err != nil {
			return failed(err), nil, nil
		}
		return jsonText(map[string]any{
			"id": draft.ID.String(), "target_id": targetID.String(), "state": draft.State,
			"approval_id": draft.ApprovalID.String(), "expires_at": draft.ExpiresAt,
		}), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "automation_propose_delete",
		Description: "Create a draft proposing deletion of an existing automation; a human must approve it before deletion.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in autoDeleteIn) (*mcp.CallToolResult, any, error) {
		a, err := current(ctx)
		if err != nil {
			return failed(err), nil, nil
		}
		targetID, err := ids.Parse(in.ID)
		if err != nil {
			return failed(workshop.ErrNotFound), nil, nil
		}
		ch, th := conversationOf(req)
		draft, err := svc.ProposeAutomationDelete(ctx, a, ch, th, targetID)
		if err != nil {
			return failed(err), nil, nil
		}
		return jsonText(map[string]any{
			"id": draft.ID.String(), "target_id": targetID.String(), "state": draft.State,
			"approval_id": draft.ApprovalID.String(), "expires_at": draft.ExpiresAt,
		}), nil, nil
	})
}
