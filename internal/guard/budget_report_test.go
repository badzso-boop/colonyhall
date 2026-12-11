// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"colonyhall/internal/apispec"
)

func TestClaudeLimiterWeeklySnapshotAndSupervisorBudgetAccounts(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	reset := now.Add(48 * time.Hour)
	lim := NewClaudeLimiter(filepath.Join(t.TempDir(), "u.json"), 90, 80, slog.Default(), func() time.Time { return now })
	if _, _, ok := lim.WeeklySnapshot(); ok {
		t.Fatal("expected no weekly snapshot before first update")
	}
	lim.Update(RateLimit{
		Status:   "allowed",
		FiveHour: &RateLimitWindow{Utilization: 0.30, ResetsAt: now.Add(2 * time.Hour), Status: "allowed"},
		SevenDay: &RateLimitWindow{Utilization: 0.42, ResetsAt: reset, Status: "allowed"},
	})
	pct, gotReset, ok := lim.WeeklySnapshot()
	if !ok || pct < 41.9 || pct > 42.1 || !gotReset.Equal(reset) {
		t.Fatalf("WeeklySnapshot = (%v, %v, %v)", pct, gotReset, ok)
	}

	s := Supervisor{
		Cfg: Config{
			BudgetAccounts: map[string]string{
				"claude-code": "shared-max",
				"antigravity": "shared-agy",
			},
		},
		claudeLimiter: lim,
		agyUsage: []apispec.AgyUsageGroup{
			{
				Name:     "Claude",
				FiveHour: &apispec.AgyUsageWindow{Remaining: 0.70, ResetsAt: &reset},
				Weekly:   &apispec.AgyUsageWindow{Remaining: 0.55, ResetsAt: &reset},
			},
		},
	}
	s.mu.Lock()
	accounts := s.buildBudgetAccountsLocked(lim.ReportLimits())
	s.mu.Unlock()
	if len(accounts) != 2 || accounts[0].AccountKey != "shared-max" || accounts[1].AccountKey != "shared-agy" {
		t.Fatalf("budget accounts = %+v", accounts)
	}
}

func TestAgentReportsWeeklyDeltaPct(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	reset := now.Add(72 * time.Hour)
	lim := NewClaudeLimiter(filepath.Join(t.TempDir(), "u.json"), 90, 80, nil, func() time.Time { return now })
	lim.Update(RateLimit{
		Status:   "allowed",
		SevenDay: &RateLimitWindow{Utilization: 0.25, ResetsAt: reset, Status: "allowed"},
	})

	var mu sync.Mutex
	var got RunReportCapture
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/agent/runs" {
			mu.Lock()
			_ = json.NewDecoder(r.Body).Decode(&got.in)
			got.seen = true
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "run-1"})
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	a := &Agent{
		Cfg:              AgentConfig{Name: "coder", Client: "claude-code"},
		Client:           &Client{BaseURL: srv.URL, HTTP: srv.Client()},
		ClaudeLimiter:    lim,
		BudgetAccountKey: "shared-max",
	}
	a.beginWeeklyRun("sonnet")
	res := RunResult{
		Duration: 2 * time.Second,
		RateLimit: &RateLimit{
			Status:   "allowed",
			SevenDay: &RateLimitWindow{Utilization: 0.28, ResetsAt: reset, Status: "allowed"},
		},
	}
	a.reportRun(context.Background(), "direct", "sonnet", "s1", "c1", "t1", 1, res, "ok", "", nil, "m1")

	mu.Lock()
	defer mu.Unlock()
	if !got.seen || got.in.AccountKey != "shared-max" || got.in.WeeklyDeltaPct == nil || *got.in.WeeklyDeltaPct < 2.9 || *got.in.WeeklyDeltaPct > 3.1 {
		t.Fatalf("reported run = %+v (delta=%v)", got.in, got.in.WeeklyDeltaPct)
	}
}

type RunReportCapture struct {
	seen bool
	in   ReportRunInput
}
