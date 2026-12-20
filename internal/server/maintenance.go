// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"
	"time"

	"colonyhall/internal/platform/db/system"
)

// maintenanceInterval is how often the housekeeping runs (also once at start).
const maintenanceInterval = time.Hour

// maintenanceLoop runs Maintain at start-up and then every interval until
// ctx ends. Every step is idempotent, so several servers may run it at once.
func (a *App) maintenanceLoop(ctx context.Context, interval time.Duration) {
	a.Maintain(ctx)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.Maintain(ctx)
		}
	}
}

// Maintain deletes ended credentials and old login failures (round 40),
// samples the database size (round 50), refreshes the workspaces' storage
// usage and removes unreferenced file contents (round 54). It logs counts only, never token data. It runs in system mode: the
// cleanup covers every workspace (round 45).
func (a *App) Maintain(ctx context.Context) {
	ctx = system.Context(ctx)
	if err := a.DBStats.SampleToday(ctx); err != nil && ctx.Err() == nil {
		a.logger.Warn("database size sample failed", "err", err)
	}
	a.maintainStorage(ctx)
	if n, err := a.Identity.CleanupAuthFailures(ctx); err != nil {
		if ctx.Err() == nil {
			a.logger.Warn("login failure cleanup failed", "err", err)
		}
	} else if n > 0 {
		a.logger.Info("deleted old login failures", "rows", n)
	}
	// Round 51b: an access past its time is closed in the records too (its
	// session already stopped working at the time: every request checks).
	if n, err := a.Identity.ExpireBreakGlass(ctx); err != nil {
		if ctx.Err() == nil {
			a.logger.Warn("break-glass expiry failed", "err", err)
		}
	} else if n > 0 {
		a.logger.Info("closed expired break-glass accesses", "count", n)
	}
	if a.Operator != nil {
		if n, err := a.Operator.CleanupSessions(ctx); err != nil {
			if ctx.Err() == nil {
				a.logger.Warn("operator session cleanup failed", "err", err)
			}
		} else if n > 0 {
			a.logger.Info("deleted ended operator sessions", "rows", n)
		}
	}
	if a.Schedule != nil {
		if n, err := a.Schedule.CleanupRuns(ctx); err != nil {
			if ctx.Err() == nil {
				a.logger.Warn("schedule run cleanup failed", "err", err)
			}
		} else if n > 0 {
			a.logger.Info("deleted old schedule runs", "rows", n)
		}
	}
	if a.Workshop != nil {
		if n, err := a.Workshop.CleanupRoutineRuns(ctx); err != nil {
			if ctx.Err() == nil {
				a.logger.Warn("routine run cleanup failed", "err", err)
			}
		} else if n > 0 {
			a.logger.Info("deleted old routine runs", "rows", n)
		}
		if n, err := a.Workshop.ExpireDraftAutomations(ctx); err != nil {
			if ctx.Err() == nil {
				a.logger.Warn("expired draft automation cleanup failed", "err", err)
			}
		} else if n > 0 {
			a.logger.Info("expired draft automations", "rows", n)
		}
		if n, err := a.Workshop.SweepOAuthPending(ctx); err != nil {
			if ctx.Err() == nil {
				a.logger.Warn("oauth pending cleanup failed", "err", err)
			}
		} else if n > 0 {
			a.logger.Info("deleted expired oauth pending rows", "rows", n)
		}
	}
	res, err := a.Identity.CleanupCredentials(ctx)
	if err != nil {
		if ctx.Err() == nil {
			a.logger.Warn("credential cleanup failed", "err", err)
		}
		return
	}
	if res.HostTokens > 0 || res.Sessions > 0 {
		a.logger.Info("deleted ended credentials", "host_tokens", res.HostTokens, "sessions", res.Sessions)
	}
}
