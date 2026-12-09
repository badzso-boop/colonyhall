// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package mcptools exposes session tools over MCP (§19.8).
package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/mcpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/sessions"
	"colonyhall/internal/platform/ids"
)

// CurrentActor returns the calling actor with its up-to-date state.
type CurrentActor func(ctx context.Context) (identity.Actor, error)

// ActorLookup resolves an agent handle or UUID for session_handover / session_list.
type ActorLookup interface {
	ActorByHandle(ctx context.Context, workspaceID ids.ID, handle string) (identity.Actor, error)
}

// SessionNameInput is the input for session_name.
type SessionNameInput struct {
	Name   string `json:"name" jsonschema:"session name in <verb>-<object>[-<context>] kebab-case format (3-8 words, max 60 chars)"`
	Thread string `json:"thread,omitempty" jsonschema:"message id in the thread (default: current thread)"`
}

// SessionStateGetInput is the input for session_state_get.
type SessionStateGetInput struct {
	Session string `json:"session,omitempty" jsonschema:"session id (default: current thread's open session)"`
	Thread  string `json:"thread,omitempty" jsonschema:"message id in the thread (default: current thread)"`
}

// SessionBlockerInput represents a blocker in session_state_set.
type SessionBlockerInput struct {
	Text       string `json:"text"`
	WaitingFor string `json:"waiting_for,omitempty"`
	Ref        string `json:"ref,omitempty"`
}

// SessionLinkInput represents a link in session_state_set.
type SessionLinkInput struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

// SessionStateSetInput is the input for session_state_set.
type SessionStateSetInput struct {
	Goal            *string              `json:"goal,omitempty" jsonschema:"one-sentence goal (max 200 chars; changing an existing goal requires a goal_changed log entry)"`
	Status          *string              `json:"status,omitempty" jsonschema:"planning | active | waiting | blocked | paused | done | abandoned"`
	Progress        *[]string            `json:"progress,omitempty" jsonschema:"completed steps in past tense (max 7 items)"`
	Blocker         *SessionBlockerInput `json:"blocker,omitempty" jsonschema:"required when status is blocked or waiting"`
	ClearBlocker    bool                 `json:"clear_blocker,omitempty" jsonschema:"clear any existing blocker"`
	Next            *[]string            `json:"next,omitempty" jsonschema:"1 to 3 concrete next steps (required unless done/abandoned)"`
	Links           *[]SessionLinkInput  `json:"links,omitempty" jsonschema:"related objects (work, pr, question, test_run)"`
	Notes           *string              `json:"notes,omitempty" jsonschema:"optional free-text notes (max 1000 chars)"`
	RunID           string               `json:"run_id,omitempty" jsonschema:"optional run id"`
	ExpectedVersion *int                 `json:"expected_version,omitempty" jsonschema:"optimistic lock version"`
	Thread          string               `json:"thread,omitempty" jsonschema:"message id in the thread (default: current thread)"`
}

// SessionLogAddInput is the input for session_log_add.
type SessionLogAddInput struct {
	Kind         string   `json:"kind" jsonschema:"decision | goal_changed | scope_cut | rule_exception"`
	Decision     string   `json:"decision" jsonschema:"one-line summary of the decision (max 200 chars)"`
	Rationale    string   `json:"rationale" jsonschema:"why this choice was made (max 500 chars)"`
	Alternatives string   `json:"alternatives,omitempty" jsonschema:"rejected alternatives (max 500 chars)"`
	Refs         []string `json:"refs,omitempty" jsonschema:"references such as §4.2, Q-41, commit hash"`
	Promote      bool     `json:"promote,omitempty" jsonschema:"propose promoting to workspace decision log (D-NN)"`
	Thread       string   `json:"thread,omitempty" jsonschema:"message id in the thread (default: current thread)"`
}

// SessionLogReadInput is the input for session_log_read.
type SessionLogReadInput struct {
	Session string `json:"session,omitempty" jsonschema:"session id"`
	Thread  string `json:"thread,omitempty" jsonschema:"message id in the thread (default: current thread)"`
	Since   string `json:"since,omitempty" jsonschema:"RFC3339 timestamp filter"`
	Limit   *int   `json:"limit,omitempty" jsonschema:"maximum entries to return"`
}

// SessionListInput is the input for session_list.
type SessionListInput struct {
	Status        string `json:"status,omitempty" jsonschema:"filter by status"`
	Agent         string `json:"agent,omitempty" jsonschema:"filter by agent id or @handle"`
	Project       string `json:"project,omitempty" jsonschema:"filter by project id"`
	IncludeClosed bool   `json:"include_closed,omitempty" jsonschema:"include done and abandoned sessions"`
	Limit         *int   `json:"limit,omitempty" jsonschema:"max rows (default 100)"`
}

// SessionHandoverInput is the input for session_handover.
type SessionHandoverInput struct {
	To      string `json:"to" jsonschema:"target agent id or @handle"`
	Note    string `json:"note,omitempty" jsonschema:"reason and context for the handover"`
	Session string `json:"session,omitempty" jsonschema:"session id (default: current thread)"`
	Thread  string `json:"thread,omitempty" jsonschema:"message id in the thread (default: current thread)"`
}

func resolveThreadID(inThread string, r *http.Request) (*ids.ID, error) {
	threadStr := strings.TrimSpace(inThread)
	if threadStr == "" && r != nil {
		threadStr = strings.TrimSpace(r.Header.Get("X-Colonyhall-Thread"))
	}
	if threadStr == "" {
		return nil, errors.New("thread is required: pass thread or run within a thread context")
	}
	parsed, err := ids.Parse(threadStr)
	if err != nil {
		return nil, fmt.Errorf("invalid thread id: %w", err)
	}
	return &parsed, nil
}

func validationErrResult(err error) (*mcp.CallToolResult, any, error) {
	var ve *sessions.ValidationError
	if errors.As(err, &ve) {
		raw, _ := json.Marshal(ve)
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}},
		}, nil, nil
	}
	return nil, nil, err
}

func resolveAgentRef(ctx context.Context, actors ActorLookup, wsID ids.ID, ref string) (ids.ID, error) {
	ref = strings.TrimSpace(ref)
	if id, err := ids.Parse(ref); err == nil {
		return id, nil
	}
	if actors != nil {
		handle := strings.TrimPrefix(ref, "@")
		a, err := actors.ActorByHandle(ctx, wsID, handle)
		if err == nil {
			return a.ID, nil
		}
	}
	return ids.Nil, sessions.ErrAgentNotFound
}

// Register registers the 7 session MCP tools on s (§19.8).
func Register(s *mcp.Server, svc *sessions.Service, actors ActorLookup, current CurrentActor, r *http.Request) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "session_name",
		Description: "Assign or update the session name in <verb>-<object>[-<context>] format (3-8 lowercase words, max 60 chars). " +
			"Must be unique among open sessions in the workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SessionNameInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		threadID, err := resolveThreadID(in.Thread, r)
		if err != nil {
			return nil, nil, err
		}
		sess, err := svc.SetName(ctx, actor, *threadID, in.Name)
		if err != nil {
			return validationErrResult(err)
		}
		out, _ := json.Marshal(map[string]any{
			"status":     "ok",
			"session_id": sess.ID.String(),
			"name":       sess.Name,
			"version":    sess.CurrentVersion,
		})
		return mcpx.Text(string(out)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "session_state_get",
		Description: "Get the current structured session state (JSON + canonical text format) for this thread or a given session id.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SessionStateGetInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		var sessID, threadID *ids.ID
		if strings.TrimSpace(in.Session) != "" {
			id, err := ids.Parse(strings.TrimSpace(in.Session))
			if err != nil {
				return nil, nil, fmt.Errorf("invalid session id: %w", err)
			}
			sessID = &id
		} else {
			tid, err := resolveThreadID(in.Thread, r)
			if err != nil {
				return nil, nil, err
			}
			threadID = tid
		}
		sess, st, err := svc.GetState(ctx, actor, sessID, threadID)
		if err != nil {
			return nil, nil, err
		}
		payload, _ := json.Marshal(map[string]any{
			"session": sess,
			"state":   st,
			"text":    sessions.FormatStateText(sess, st),
		})
		return mcpx.Text(string(payload)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "session_state_set",
		Description: "Update the structured session state for this thread (appends a new immutable version). " +
			"Pass only changed fields and optional expected_version for optimistic locking.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SessionStateSetInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		threadID, err := resolveThreadID(in.Thread, r)
		if err != nil {
			return nil, nil, err
		}
		var blocker *sessions.Blocker
		if in.Blocker != nil {
			blocker = &sessions.Blocker{
				Text:       in.Blocker.Text,
				WaitingFor: in.Blocker.WaitingFor,
				Ref:        in.Blocker.Ref,
			}
		}
		var links *[]sessions.Link
		if in.Links != nil {
			arr := make([]sessions.Link, len(*in.Links))
			for i, l := range *in.Links {
				arr[i] = sessions.Link{Kind: l.Kind, Ref: l.Ref}
			}
			links = &arr
		}
		sess, st, err := svc.SetState(ctx, actor, *threadID, sessions.StateInput{
			Goal:            in.Goal,
			Status:          in.Status,
			Progress:        in.Progress,
			Blocker:         blocker,
			ClearBlocker:    in.ClearBlocker,
			Next:            in.Next,
			Links:           links,
			Notes:           in.Notes,
			RunID:           in.RunID,
			ExpectedVersion: in.ExpectedVersion,
		})
		if err != nil {
			return validationErrResult(err)
		}
		out, _ := json.Marshal(map[string]any{
			"session_id": sess.ID.String(),
			"name":       sess.Name,
			"status":     sess.Status,
			"version":    st.Version,
		})
		return mcpx.Text(string(out)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "session_log_add",
		Description: "Append a decision, goal_changed, scope_cut, or rule_exception entry with rationale to the session log.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SessionLogAddInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		threadID, err := resolveThreadID(in.Thread, r)
		if err != nil {
			return nil, nil, err
		}
		entry, err := svc.AddLog(ctx, actor, *threadID, sessions.LogInput{
			Kind:         in.Kind,
			Decision:     in.Decision,
			Rationale:    in.Rationale,
			Alternatives: in.Alternatives,
			Refs:         in.Refs,
			Promote:      in.Promote,
		})
		if err != nil {
			return validationErrResult(err)
		}
		out, _ := json.Marshal(map[string]any{
			"entry_id":        entry.ID.String(),
			"session_id":      entry.SessionID.String(),
			"seq":             entry.Seq,
			"promotion_state": entry.PromotionState,
		})
		return mcpx.Text(string(out)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "session_log_read",
		Description: "Read session decision log entries in chronological order.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SessionLogReadInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		var sessID, threadID *ids.ID
		if strings.TrimSpace(in.Session) != "" {
			id, err := ids.Parse(strings.TrimSpace(in.Session))
			if err != nil {
				return nil, nil, fmt.Errorf("invalid session id: %w", err)
			}
			sessID = &id
		} else {
			tid, err := resolveThreadID(in.Thread, r)
			if err != nil {
				return nil, nil, err
			}
			threadID = tid
		}
		var since *time.Time
		if strings.TrimSpace(in.Since) != "" {
			t, err := time.Parse(time.RFC3339, strings.TrimSpace(in.Since))
			if err != nil {
				return nil, nil, fmt.Errorf("invalid since timestamp: %w", err)
			}
			since = &t
		}
		limit := 0
		if in.Limit != nil {
			limit = *in.Limit
		}
		entries, err := svc.ReadLog(ctx, actor, sessID, threadID, since, limit)
		if err != nil {
			return nil, nil, err
		}
		out, _ := json.Marshal(map[string]any{
			"entries": entries,
			"text":    sessions.FormatLogLines(entries),
		})
		return mcpx.Text(string(out)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "session_list",
		Description: "List visible work sessions (open by default) for the workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SessionListInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		var filter sessions.ListFilter
		filter.Status = strings.TrimSpace(in.Status)
		filter.IncludeClose = in.IncludeClosed
		if in.Limit != nil {
			filter.Limit = *in.Limit
		}
		if strings.TrimSpace(in.Agent) != "" {
			aid, err := resolveAgentRef(ctx, actors, actor.WorkspaceID, in.Agent)
			if err != nil {
				return nil, nil, err
			}
			filter.AgentID = &aid
		}
		if strings.TrimSpace(in.Project) != "" {
			pid, err := ids.Parse(strings.TrimSpace(in.Project))
			if err != nil {
				return nil, nil, fmt.Errorf("invalid project id: %w", err)
			}
			filter.ProjectID = &pid
		}
		list, err := svc.ListSessions(ctx, actor, filter)
		if err != nil {
			return nil, nil, err
		}
		out, _ := json.Marshal(map[string]any{"sessions": list})
		return mcpx.Text(string(out)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "session_handover",
		Description: "Hand over a session to another agent (humans or orchestrators only).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SessionHandoverInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		toID, err := resolveAgentRef(ctx, actors, actor.WorkspaceID, in.To)
		if err != nil {
			return nil, nil, err
		}
		var sessID, threadID *ids.ID
		if strings.TrimSpace(in.Session) != "" {
			id, err := ids.Parse(strings.TrimSpace(in.Session))
			if err != nil {
				return nil, nil, fmt.Errorf("invalid session id: %w", err)
			}
			sessID = &id
		} else {
			tid, err := resolveThreadID(in.Thread, r)
			if err != nil {
				return nil, nil, err
			}
			threadID = tid
		}
		oldSess, newSess, err := svc.Handover(ctx, actor, sessID, threadID, toID, in.Note)
		if err != nil {
			return validationErrResult(err)
		}
		out, _ := json.Marshal(map[string]any{
			"old_session_id": oldSess.ID.String(),
			"new_session_id": newSess.ID.String(),
			"name":           newSess.Name,
			"owner_agent_id": newSess.OwnerAgentID.String(),
		})
		return mcpx.Text(string(out)), nil, nil
	})
}
