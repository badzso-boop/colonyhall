// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package runs keeps what agents' runs leave behind. For now: error
// details, which the chat must not show (it only gets "I ran into an error"
// and a reference) and which only humans may read.
package runs

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"colonyhall/internal/platform/ids"
)

// Limits.
const (
	MaxSummary = 200
	MaxDetail  = 8000
)

// Error is one reported run error.
type Error struct {
	ID           ids.ID
	WorkspaceID  ids.ID
	AgentID      ids.ID
	ChannelID    ids.ID
	ThreadRootID ids.ID
	Summary      string
	Detail       string
	CreatedAt    time.Time
}

// Phase of an agent run.
const (
	PhaseDecide = "decide"
	PhaseWork   = "work"
	PhaseDirect = "direct"
)

// Status of an agent run.
const (
	StatusOk     = "ok"
	StatusError  = "error"
	StatusHalted = "halted"
)

// Max values from spec.
const (
	MaxTokens     = 1_000_000_000
	MaxDurationMS = 24 * 60 * 60 * 1000 // 24 hours in ms
)

// Step is one recorded step in an agent run.
type Step struct {
	Kind       string    `json:"kind"`
	Label      string    `json:"label"`
	Path       string    `json:"path,omitempty"`
	State      string    `json:"state"`
	StartedAt  time.Time `json:"started_at"`
	DurationMs int64     `json:"duration_ms,omitempty"`
}

// Run is one recorded agent run.
type Run struct {
	ID               ids.ID
	WorkspaceID      ids.ID
	AgentID          ids.ID
	HostID           ids.ID
	Phase            string
	Client           string
	Model            string
	SessionID        string
	ChannelID        ids.ID
	ThreadRootID     ids.ID
	Items            int
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	// ContextTokens is the session's context size after the run as the
	// client measured it; 0 when unknown.
	ContextTokens int64
	// InstructionsVersion is the agent instructions version the run got;
	// 0 when unknown (decision runs, older guards).
	InstructionsVersion int
	DurationMS          int
	Status              string
	ErrorID             ids.ID
	CreatedAt           time.Time
	WebReads            []string
	Steps               []Step
	ReplyMessageID      ids.ID
	NonConformingReply  bool
	// EstimatedUSD and Billing are computed on reads: nil when no price fits.
	EstimatedUSD *float64
	Billing      string
	// AccountKey and WeeklyDeltaPct track Focus (7.7) subscription consumption per run.
	AccountKey     string
	WeeklyDeltaPct *float64
	// HasSessionBlock and StartContextTokens track Focus (§19.13) session block efficiency.
	HasSessionBlock    bool
	StartContextTokens int64
}

// MeasuredRun summarizes one run that reported a weekly quota delta (Focus 7.7).
type MeasuredRun struct {
	AgentID        ids.ID
	AccountKey     string
	Client         string
	Model          string
	ThreadRootID   ids.ID
	WeeklyDeltaPct float64
	CreatedAt      time.Time
}

// RunCursor is where a page of runs ended.
type RunCursor struct {
	CreatedAt time.Time
	ID        ids.ID
}

// RunFilter selects runs; zero values do not filter.
type RunFilter struct {
	// OwnerID narrows to the agents of one person (round 38).
	OwnerID ids.ID
	// AgentIDs, when not nil, is the only agents whose runs match (the
	// service sets it from OwnerID and from what the caller may see).
	AgentIDs     []ids.ID
	AgentID      ids.ID
	HostID       ids.ID
	ChannelID    ids.ID
	ThreadRootID ids.ID
	Status       string
	From         *time.Time
	To           *time.Time
	Before       *RunCursor
	Limit        int
}

// UsageRun is what usage needs of one run.
type UsageRun struct {
	AgentID          ids.ID
	HostID           ids.ID
	Model            string
	Client           string
	Status           string
	DurationMS       int
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CreatedAt        time.Time
}

// Usage groupings.
const (
	GroupByAgent = "agent"
	GroupByHost  = "host"
	GroupByModel = "model"
)

// UsageGroup is one day of one agent, machine or model.
type UsageGroup struct {
	Key              string
	Day              string
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	TotalTokens      int64
	RunCount         int
	ErrorCount       int
	EstimatedUSD     *float64
}

// UsageTotals sums a period. EstimatedUSD splits by billing: the subscription
// part is what it would cost on the API, the API part is the actual estimate.
type UsageTotals struct {
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	TotalTokens      int64
	RunCount         int
	ErrorCount       int
	AvgDurationMS    int
	SubscriptionUSD  float64
	APIUSD           float64
	// UnpricedRuns ran on a model with no price in the table.
	UnpricedRuns int
}

// UsageSummary is the usage of a period.
type UsageSummary struct {
	Days   []DayUsage
	Groups []UsageGroup
	Totals UsageTotals
}

// DayUsage is the daily aggregated token usage and run count for one agent in Europe/Budapest.
type DayUsage struct {
	AgentID          ids.ID
	Day              string
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	TotalTokens      int64
	RunCount         int
	ErrorCount       int
	EstimatedUSD     *float64
}

// AgentBudget is the daily token budget status for one agent in Europe/Budapest.
type AgentBudget struct {
	Limit     int64
	UsedToday int64
	Remaining int64
	ResetsAt  time.Time
}

// Errors.
var (
	ErrForbidden    = errors.New("not allowed")
	ErrEmpty        = errors.New("summary is required")
	ErrInvalidRun   = errors.New("invalid run data")
	ErrInvalidDays  = errors.New("days must be between 1 and 90")
	ErrInvalidGroup = errors.New("group_by must be agent, host or model")
)

// Budapest timezone used for daily aggregations.
var Budapest = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Budapest")
	if err != nil {
		panic("failed to load Europe/Budapest timezone: " + err.Error())
	}
	return loc
}()

// secretPattern matches Colonyhall and common provider tokens, so a client
// that echoes one in its error output does not leak it into the store.
var secretPattern = regexp.MustCompile(`(col_|colh_|sk-ant-[a-z0-9]*-|sk-|AIza|ya29\.|ghp_|github_pat_)[A-Za-z0-9_\-\.]{8,}`)

// Redact masks secrets in s.
func Redact(s string) string { return secretPattern.ReplaceAllString(s, "${1}[redacted]") }

// IsConformingReply checks whether an end-of-run chat message matches §19.10 unified output format
// (or is a short acknowledgement).
func IsConformingReply(body string) bool {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || trimmed == "Rendben, köszi" || trimmed == "OK, thanks" {
		return true
	}
	return strings.Contains(trimmed, "**Result:**")
}
