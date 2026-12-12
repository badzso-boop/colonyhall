// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package work

import (
	"context"
	"time"

	"colonyhall/internal/platform/ids"
)

// Store keeps the plans' runs, the work items and their logs. The reads
// return db.ErrNotFound for a missing row.
type Store interface {
	InsertRun(ctx context.Context, r Run) error
	// UpdateRun writes r when the stored version is still r.Version and
	// bumps r.Version; db.ErrConflict when another write got there first.
	UpdateRun(ctx context.Context, r *Run) error
	GetRun(ctx context.Context, workspaceID, planID ids.ID) (Run, error)
	// RunsWithAgent lists the runs the agent orchestrates, works in or
	// supervises.
	RunsWithAgent(ctx context.Context, workspaceID, agentID ids.ID) ([]Run, error)

	InsertItem(ctx context.Context, it Item) error
	// UpdateItem writes it when the stored version is still it.Version and
	// bumps it.Version; db.ErrConflict when another write got there first,
	// db.ErrNotFound when the item is gone.
	UpdateItem(ctx context.Context, it *Item) error
	// MoveItem is UpdateItem for a state change: it also needs the stored
	// state to be from (db.ErrConflict otherwise).
	MoveItem(ctx context.Context, it *Item, from string) error
	GetItem(ctx context.Context, workspaceID, id ids.ID) (Item, error)
	GetItemByNumber(ctx context.Context, workspaceID, planID ids.ID, number int) (Item, error)
	GetItemByThread(ctx context.Context, workspaceID, threadRootID ids.ID) (Item, error)
	// ListItems lists a plan's items by number.
	ListItems(ctx context.Context, workspaceID, planID ids.ID) ([]Item, error)
	// ActiveItems lists the workspace's items that hold their areas or keep
	// their assignee busy (every plan), for the scheduler.
	ActiveItems(ctx context.Context, workspaceID ids.ID) ([]Item, error)
	// ItemsOf lists the items assigned to the agent that are not done.
	ItemsOf(ctx context.Context, workspaceID, agentID ids.ID) ([]Item, error)
	NextNumber(ctx context.Context, workspaceID, planID ids.ID) (int, error)
	// InIntegration lists up to limit items waiting for integration in
	// every workspace, the longest waiting first (the integration loop;
	// needs system mode on Postgres).
	InIntegration(ctx context.Context, limit int) ([]Item, error)

	// Watched lists up to limit items in every workspace the supervisor
	// watches for stalls and rule changes (assigned, in progress, fix,
	// review, test), the longest unmoved first (needs system mode on
	// Postgres).
	Watched(ctx context.Context, limit int) ([]Item, error)

	// InsertSignal keeps a supervisor signal; false: the plan already has
	// one with the same dedupe key (nothing is written).
	InsertSignal(ctx context.Context, sg Signal) (bool, error)
	// ListSignals lists a plan's signals, the oldest first.
	ListSignals(ctx context.Context, workspaceID, planID ids.ID) ([]Signal, error)
	// DigestDue lists up to limit runs in every workspace with a signal for
	// a human after their last combined notice that is older than before
	// (needs system mode on Postgres).
	DigestDue(ctx context.Context, before time.Time, limit int) ([]Run, error)

	InsertEvent(ctx context.Context, e Event) error
	ListEvents(ctx context.Context, workspaceID, itemID ids.ID) ([]Event, error)

	// Test reports (10.1): append-only, of an item or of the plan branch.
	InsertTestReport(ctx context.Context, t TestReport) error
	// ListTestReports lists a plan's test reports, oldest first.
	ListTestReports(ctx context.Context, workspaceID, planID ids.ID) ([]TestReport, error)
	// InsertAcceptance records a human's acceptance decision (10.4).
	InsertAcceptance(ctx context.Context, a Acceptance) error
	// ListAcceptances lists a plan's acceptance decisions, oldest first.
	ListAcceptances(ctx context.Context, workspaceID, planID ids.ID) ([]Acceptance, error)
	// AcceptedRuns lists up to limit accepted runs of every workspace that
	// are not closed yet, oldest acceptance first (system mode).
	AcceptedRuns(ctx context.Context, limit int) ([]Run, error)
	// APIPullRuns lists up to limit runs of every workspace with an open
	// API-panel pull request (system mode).
	APIPullRuns(ctx context.Context, limit int) ([]Run, error)
	// FinalRetryRuns lists up to limit runs of every workspace with a final
	// pull request that could not be opened yet (17/5), oldest change first.
	FinalRetryRuns(ctx context.Context, limit int) ([]Run, error)

	// Budget pacing (part 18, 7.7).
	GetWorkspaceBudget(ctx context.Context, workspaceID ids.ID) (WorkspaceBudget, error)
	UpsertWorkspaceBudget(ctx context.Context, b WorkspaceBudget) error
	ListAccountBudgets(ctx context.Context, workspaceID ids.ID) ([]AccountBudget, error)
	ListAllAccountBudgets(ctx context.Context) ([]AccountBudget, error)
	GetAccountBudget(ctx context.Context, workspaceID ids.ID, accountKey string) (AccountBudget, error)
	UpsertAccountBudget(ctx context.Context, a AccountBudget) error
	ListAgentAccounts(ctx context.Context, workspaceID ids.ID) ([]AgentAccount, error)
	UpsertAgentAccount(ctx context.Context, a AgentAccount) error
	DeleteAgentAccount(ctx context.Context, workspaceID, agentID ids.ID) error
	InsertBudgetOverride(ctx context.Context, o BudgetOverride) error
	ListBudgetOverrides(ctx context.Context, workspaceID ids.ID, planID *ids.ID, limit int) ([]BudgetOverride, error)
	ListBudgetDaily(ctx context.Context, workspaceID ids.ID, sinceDay string, limit int) ([]BudgetDaily, error)
	AddBudgetDaily(ctx context.Context, d BudgetDaily) error
	ListActiveRuns(ctx context.Context, workspaceID ids.ID) ([]Run, error)
	ListAllActiveRunWorkspaces(ctx context.Context) ([]ids.ID, error)

	// Metrics & A/B comparison (part 16, §15).
	ListRuns(ctx context.Context, workspaceID ids.ID) ([]Run, error)
	ListWorkspaceItems(ctx context.Context, workspaceID ids.ID) ([]Item, error)
	ListPlanEvents(ctx context.Context, workspaceID, planID ids.ID) ([]Event, error)
	InsertABBaseline(ctx context.Context, b ABBaseline) error
	ListABBaselines(ctx context.Context, workspaceID ids.ID) ([]ABBaseline, error)
}
