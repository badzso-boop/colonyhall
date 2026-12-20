// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package workshop

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/schedule"
	"colonyhall/internal/platform/ids"
)

// Automation states.
const (
	AutoDraft   = "draft"
	AutoActive  = "active"
	AutoPaused  = "paused"
	AutoDone    = "done"
	AutoDeleted = "deleted"
)

// Automation action kinds.
const (
	ActionPostMessage = "post_message"
	ActionAskAgent    = "ask_agent"
	ActionRunTool     = "run_tool"
)

// Draft proposal operations (#111).
const (
	DraftOpCreate = "create"
	DraftOpUpdate = "update"
	DraftOpDelete = "delete"
)

// Draft limits (#111).
const (
	MaxOpenDraftsPerAgent = 5
	DraftExpiry           = 7 * 24 * time.Hour
	DraftPreviewRuns      = 3
)

// Automation event types (audit log & live updates).
const (
	EventAutomationCreated        = "automation.created"
	EventAutomationUpdated        = "automation.updated"
	EventAutomationPaused         = "automation.paused"
	EventAutomationResumed        = "automation.resumed"
	EventAutomationDeleted        = "automation.deleted"
	EventAutomationRunNow         = "automation.run_now"
	EventAutomationWebhookCreated = "automation.webhook_created"
	EventAutomationFailing        = "automation.failing"
)

// AutomationChanged is the audit payload for automation lifecycle events.
type AutomationChanged struct {
	AutomationID string `json:"automation_id"`
	Title        string `json:"title,omitempty"`
	State        string `json:"state,omitempty"`
	TriggerKind  string `json:"trigger_kind,omitempty"`
	ActionKind   string `json:"action_kind,omitempty"`
	NextRunAt    string `json:"next_run_at,omitempty"`
}

// AutomationFailingEvent is emitted once when an automation hits
// schedule.FailureNotifyThreshold consecutive failures.
type AutomationFailingEvent struct {
	AutomationID        string `json:"automation_id"`
	CreatedBy           string `json:"created_by"`
	ChannelID           string `json:"channel_id,omitempty"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	Error               string `json:"error,omitempty"`
}

// Automation errors.
var (
	ErrBadAutomationTitle   = errors.New("title is required (1–120 characters)")
	ErrBadAutomationTrigger = errors.New("give a valid trigger: cron, at, message, or webhook")
	ErrBadAutomationAction  = errors.New("give a valid action: post_message, ask_agent, or run_tool")
	ErrBadAutomationOutput  = errors.New("output channel is required")
	ErrAutoNotEditable      = errors.New("only active or paused automations can be edited")
	ErrAutoNotActive        = errors.New("automation is not active")
	ErrAutoNotPaused        = errors.New("automation is not paused")
	ErrAutoOneOffExpired    = errors.New("this one-off automation's time has already passed")
	ErrAutoCannotRun        = errors.New("this automation cannot be run in its current state")
	ErrAutoRunToolAdminOnly = errors.New("only workspace owners and admins can create tool automations")
	ErrCallNotApproved      = errors.New("call was not approved")
	ErrDraftLimitReached    = errors.New("at most 5 open automation drafts per agent")
	ErrDraftExpired         = errors.New("automation draft has expired")
	ErrAgentOnly            = errors.New("this tool is for agents only")
)

// AutomationTrigger describes when an automation runs.
type AutomationTrigger struct {
	Kind     string                    `json:"kind"` // cron | at | message | webhook
	Cron     string                    `json:"cron,omitempty"`
	Timezone string                    `json:"timezone,omitempty"`
	CatchUp  string                    `json:"catch_up,omitempty"` // once | skip
	At       *time.Time                `json:"at,omitempty"`
	Message  *AutomationMessageTrigger `json:"message,omitempty"`
}

// AutomationMessageTrigger fires on matching messages in a channel.
type AutomationMessageTrigger struct {
	ChannelID ids.ID `json:"channel_id"`
	Contains  string `json:"contains,omitempty"`
}

// AutomationAction describes what an automation does.
type AutomationAction struct {
	Kind          string          `json:"kind"` // post_message | ask_agent | run_tool
	Body          string          `json:"body,omitempty"`
	Agent         string          `json:"agent,omitempty"`
	Prompt        string          `json:"prompt,omitempty"`
	ConnectorSlug string          `json:"connector_slug,omitempty"`
	Tool          string          `json:"tool,omitempty"`
	Input         json.RawMessage `json:"input,omitempty"`
}

// AutomationOutput describes where an automation posts its result.
type AutomationOutput struct {
	ChannelID    ids.ID `json:"channel_id"`
	ThreadRootID ids.ID `json:"thread_root_id,omitempty"`
}

// Automation is a user-created (or agent-drafted) automation backed by the
// Workshop routine engine.
type Automation struct {
	ID                  ids.ID
	WorkspaceID         ids.ID
	CreatedBy           ids.ID
	DraftedBy           ids.ID
	Title               string
	State               string
	Trigger             AutomationTrigger
	Action              AutomationAction
	Output              AutomationOutput
	RunCount            int
	LastRunAt           *time.Time
	LastMessageID       ids.ID
	LastError           string
	ConsecutiveFailures int
	FailureNotified     bool
	DraftOp             string
	TargetAutomationID  ids.ID
	ApprovalID          ids.ID
	ExpiresAt           *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
	DeletedAt           *time.Time
}

// AutomationView pairs an Automation with its current RoutineState summary.
type AutomationView struct {
	Automation
	NextRunAt   *time.Time
	HasWebhook  bool
	WebhookPath string // only populated once at creation
}

// AutomationInput is used for creating or updating an automation.
type AutomationInput struct {
	Title   string
	Trigger AutomationTrigger
	Action  AutomationAction
	Output  AutomationOutput
}

func normalizeAutomationTrigger(tr AutomationTrigger, now time.Time) (AutomationTrigger, *time.Time, error) {
	tr.Kind = strings.TrimSpace(tr.Kind)
	switch tr.Kind {
	case TriggerCron:
		tr.Cron = strings.TrimSpace(tr.Cron)
		if tr.Cron == "" {
			return tr, nil, schedule.ErrBadCron
		}
		if strings.TrimSpace(tr.Timezone) == "" {
			tr.Timezone = schedule.DefaultTimezone
		}
		if _, err := time.LoadLocation(tr.Timezone); err != nil {
			return tr, nil, schedule.ErrBadZone
		}
		if tr.CatchUp == "" {
			tr.CatchUp = schedule.CatchUpOnce
		}
		if tr.CatchUp != schedule.CatchUpOnce && tr.CatchUp != schedule.CatchUpSkip {
			return tr, nil, schedule.ErrBadCatchUp
		}
		next, err := schedule.Next(tr.Cron, tr.Timezone, now)
		if err != nil {
			return tr, nil, err
		}
		tr.At = nil
		tr.Message = nil
		return tr, &next, nil
	case TriggerAt:
		if tr.At == nil || tr.At.Before(now.Add(-time.Minute)) {
			return tr, nil, schedule.ErrBadTime
		}
		if strings.TrimSpace(tr.Timezone) == "" {
			tr.Timezone = schedule.DefaultTimezone
		}
		if _, err := time.LoadLocation(tr.Timezone); err != nil {
			return tr, nil, schedule.ErrBadZone
		}
		if tr.CatchUp == "" {
			tr.CatchUp = schedule.CatchUpOnce
		}
		if tr.CatchUp != schedule.CatchUpOnce && tr.CatchUp != schedule.CatchUpSkip {
			return tr, nil, schedule.ErrBadCatchUp
		}
		t := tr.At.UTC()
		tr.At = &t
		tr.Cron = ""
		tr.Message = nil
		return tr, &t, nil
	case TriggerMessage:
		if tr.Message == nil || tr.Message.ChannelID == ids.Nil {
			return tr, nil, ErrBadAutomationTrigger
		}
		tr.Message.Contains = strings.TrimSpace(tr.Message.Contains)
		if utf8.RuneCountInString(tr.Message.Contains) > 200 {
			return tr, nil, ErrBadAutomationTrigger
		}
		tr.Cron, tr.Timezone, tr.CatchUp, tr.At = "", "", "", nil
		return tr, nil, nil
	case TriggerWebhook:
		tr.Cron, tr.Timezone, tr.CatchUp, tr.At, tr.Message = "", "", "", nil, nil
		return tr, nil, nil
	default:
		return tr, nil, ErrBadAutomationTrigger
	}
}

func normalizeAutomationAction(ac AutomationAction) (AutomationAction, error) {
	ac.Kind = strings.TrimSpace(ac.Kind)
	switch ac.Kind {
	case ActionPostMessage:
		body, err := conversation.ValidateBody(ac.Body)
		if err != nil {
			return ac, schedule.ErrEmptyBody
		}
		return AutomationAction{Kind: ActionPostMessage, Body: body}, nil
	case ActionAskAgent:
		agent := strings.TrimPrefix(strings.TrimSpace(ac.Agent), "@")
		prompt := strings.TrimSpace(ac.Prompt)
		if !handleRe.MatchString(agent) || prompt == "" || utf8.RuneCountInString(prompt) > 4000 {
			return ac, ErrBadAutomationAction
		}
		return AutomationAction{Kind: ActionAskAgent, Agent: agent, Prompt: prompt}, nil
	case ActionRunTool:
		slug := strings.TrimSpace(ac.ConnectorSlug)
		tool := strings.TrimSpace(ac.Tool)
		if !ValidSlug(slug) || tool == "" {
			return ac, ErrBadAutomationAction
		}
		in := ac.Input
		if len(in) == 0 {
			in = json.RawMessage(`{}`)
		} else {
			var obj map[string]any
			if err := json.Unmarshal(in, &obj); err != nil {
				return ac, ErrBadAutomationAction
			}
		}
		return AutomationAction{Kind: ActionRunTool, ConnectorSlug: slug, Tool: tool, Input: in}, nil
	default:
		return ac, ErrBadAutomationAction
	}
}
