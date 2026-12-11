// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package mcptools exposes question tools (ask, answer, withdraw) over MCP for agents.
package mcptools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"colonyhall/internal/mcpx"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/modules/conversation"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/question"
	"colonyhall/internal/platform/ids"
)

// CurrentActor returns the calling actor with its up-to-date state.
type CurrentActor func(ctx context.Context) (identity.Actor, error)

// AskInput is the input for the ask tool.
type AskInput struct {
	Question        string   `json:"question" jsonschema:"the question text"`
	To              string   `json:"to,omitempty" jsonschema:"target: @handle or 'human' (default: human)"`
	Options         []string `json:"options,omitempty" jsonschema:"optional list of choices"`
	Default         string   `json:"default,omitempty" jsonschema:"fallback choice if unanswered at deadline"`
	DeadlineMinutes int      `json:"deadline_minutes,omitempty" jsonschema:"optional deadline in minutes"`
	Channel         string   `json:"channel,omitempty" jsonschema:"channel name (e.g. #general) or @handle; default: current channel when known"`
	Thread          string   `json:"thread,omitempty" jsonschema:"message id: thread to post in (default: current thread)"`
}

// AnswerInput is the input for the answer tool.
type AnswerInput struct {
	Question string     `json:"question" jsonschema:"question identifier (e.g. Q-12 or UUID)"`
	Answer   string     `json:"answer" jsonschema:"answer text or chosen option"`
	Refs     []RefInput `json:"refs,omitempty" jsonschema:"plan questions only: the plan blocks the answer is based on, each with a verbatim quote; required when the orchestrator answers from the plan"`
}

// RefInput is one plan block an answer cites.
type RefInput struct {
	Block string `json:"block" jsonschema:"the block: its id, its K/E ref (K3) or its number (4.2)"`
	Quote string `json:"quote" jsonschema:"a verbatim quote of the block's current text"`
}

// EscalateInput is the input for the question_escalate tool.
type EscalateInput struct {
	Question string   `json:"question" jsonschema:"question identifier (e.g. Q-12)"`
	Summary  string   `json:"summary" jsonschema:"the short question for the human, and which tasks wait for it"`
	Options  []string `json:"options,omitempty" jsonschema:"2-4 choices"`
	Default  string   `json:"default,omitempty" jsonschema:"your suggested choice"`
}

// MergeInput is the input for the question_merge tool.
type MergeInput struct {
	Question string `json:"question" jsonschema:"the later question (e.g. Q-14)"`
	Into     string `json:"into" jsonschema:"the earlier open question of the same plan it repeats (e.g. Q-12)"`
}

// WithdrawInput is the input for the withdraw tool.
type WithdrawInput struct {
	Question string `json:"question" jsonschema:"question identifier (e.g. Q-12 or UUID)"`
}

// Register registers the question tools on the MCP server.
func Register(s *mcp.Server, svc *question.Service, conv *conversation.Service, current CurrentActor) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "ask",
		Description: "Ask a question in the current thread to a teammate (@handle) or to humans ('human'). " +
			"Returns the question number (e.g. Q-12). When you need a decision, use ask instead of guessing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in AskInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}

		var threadRootID ids.ID
		if strings.TrimSpace(in.Thread) != "" {
			parsed, err := ids.Parse(strings.TrimSpace(in.Thread))
			if err != nil {
				return nil, nil, fmt.Errorf("invalid thread id: %w", err)
			}
			threadRootID = parsed
		}

		var channelID ids.ID
		chName := strings.TrimSpace(in.Channel)
		if chName != "" {
			if strings.HasPrefix(chName, "@") {
				dm, err := conv.OpenDMByHandle(ctx, actor, strings.TrimPrefix(chName, "@"))
				if err != nil {
					return nil, nil, err
				}
				channelID = dm.ID
			} else {
				ch, err := conv.ResolveChannel(ctx, actor, chName)
				if err != nil {
					return nil, nil, err
				}
				channelID = ch.ID
			}
		} else if threadRootID != ids.Nil {
			root, err := conv.MessageByID(ctx, threadRootID)
			if err != nil {
				return nil, nil, fmt.Errorf("could not find thread message %s: %w", threadRootID, err)
			}
			channelID = root.ChannelID
		} else {
			ch, err := conv.ResolveChannel(ctx, actor, "")
			if err != nil {
				return nil, nil, errors.New("channel or thread is required")
			}
			channelID = ch.ID
		}

		var defOpt *string
		if in.Default != "" {
			d := in.Default
			defOpt = &d
		}
		var dlMin *int
		if in.DeadlineMinutes > 0 {
			m := in.DeadlineMinutes
			dlMin = &m
		}

		toTarget := in.To
		if toTarget == "" {
			toTarget = "human"
		}

		q, err := svc.Ask(ctx, actor, question.AskInput{
			ChannelID:       channelID,
			ThreadRootID:    threadRootID,
			To:              toTarget,
			Text:            in.Question,
			Options:         in.Options,
			DefaultOption:   defOpt,
			DeadlineMinutes: dlMin,
		})
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(q.FormattedNumber()), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "answer",
		Description: "Answer an open or escalated question (e.g. Q-12). Posts the answer in the thread " +
			"and wakes the asker with the answer in their inbox.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in AnswerInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		var refs []question.Ref
		for _, r := range in.Refs {
			refs = append(refs, question.Ref{Block: r.Block, Quote: r.Quote})
		}
		q, err := svc.AnswerWithRefs(ctx, actor, in.Question, in.Answer, refs)
		if err != nil {
			return nil, nil, err
		}
		ans := ""
		if q.Answer != nil {
			ans = *q.Answer
		}
		return mcpx.Text(fmt.Sprintf("%s answered: %s", q.FormattedNumber(), ans)), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "withdraw",
		Description: "Withdraw an open or escalated question you asked earlier (e.g. Q-12). Only the asker may withdraw.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in WithdrawInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		q, err := svc.Withdraw(ctx, actor, in.Question)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("%s withdrawn", q.FormattedNumber())), nil, nil
	})
}

// RegisterPlan registers the Focus plan question tools (docs/27 7.4):
// only with COLONY_FEATURE_FOCUS.
func RegisterPlan(s *mcp.Server, svc *question.Service, current CurrentActor) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "question_escalate",
		Description: "Orchestrator: send a worker's question that the plan does not answer to a human, " +
			"with a short summary, 2-4 options and your suggested default. Never invent a product decision.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in EscalateInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		q, err := svc.Escalate(ctx, actor, in.Question, question.EscalateInput{Note: in.Summary, Options: in.Options, DefaultOption: in.Default})
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("%s escalated to humans", q.FormattedNumber())), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "question_merge",
		Description: "Orchestrator: tie a question to an earlier open question of the same plan that asks the same; " +
			"humans see one card and the answer reaches both askers.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in MergeInput) (*mcp.CallToolResult, any, error) {
		actor, err := current(ctx)
		if err != nil {
			return nil, nil, err
		}
		q, err := svc.Merge(ctx, actor, in.Question, in.Into)
		if err != nil {
			return nil, nil, err
		}
		return mcpx.Text(fmt.Sprintf("%s merged into %s", q.FormattedNumber(), in.Into)), nil, nil
	})
}
