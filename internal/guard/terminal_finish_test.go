// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Issue #101: a short command launched outside this TerminalManager (e.g. via
// `colony term start`) that finishes before the first watcher tick must still
// invoke onFinish exactly once, using the exit file's mtime as FinishedAt.
func TestTerminalShortCommandBeforeFirstTick(t *testing.T) {
	state := t.TempDir()
	tm := NewTerminalManager(state, nil, "")
	tm.SetSocketName(fmt.Sprintf("colonyhall-test-%d", time.Now().UnixNano()))

	startedAt := time.Date(2026, 12, 17, 7, 5, 50, 0, time.UTC)
	exitedAt := startedAt.Add(time.Second)
	watchAt := startedAt.Add(5 * time.Minute)
	tm.SetClock(func() time.Time { return watchAt })

	termDir := filepath.Join(state, "terminals", "coder", "quick")
	if err := os.MkdirAll(termDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rawMeta, err := json.Marshal(TerminalMeta{
		AgentID:   "agent-1",
		Handle:    "coder",
		Name:      "quick",
		Command:   "false",
		Cwd:       state,
		ChannelID: "ch-1",
		StartedAt: startedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(termDir, "meta.json"), rawMeta, 0o600); err != nil {
		t.Fatal(err)
	}
	exitPath := filepath.Join(termDir, "exit")
	if err := os.WriteFile(exitPath, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(exitPath, exitedAt, exitedAt); err != nil {
		t.Fatal(err)
	}

	var calls int
	var got *TerminalMeta
	tm.SetOnFinishErr(func(m *TerminalMeta) error {
		calls++
		cp := *m
		got = &cp
		return nil
	})

	tm.WatchTick()
	tm.WatchTick()

	if calls != 1 {
		t.Fatalf("onFinish called %d times, want 1", calls)
	}
	if got == nil || got.ExitCode == nil || *got.ExitCode != 1 {
		t.Fatalf("unexpected finish meta: %+v", got)
	}
	if got.FinishedAt == nil || !got.FinishedAt.Equal(exitedAt) {
		t.Fatalf("FinishedAt = %v, want %v (exit file mtime)", got.FinishedAt, exitedAt)
	}
	if got.Duration(watchAt) != time.Second {
		t.Fatalf("Duration = %v, want 1s", got.Duration(watchAt))
	}

	saved, err := tm.Get("coder", "quick")
	if err != nil {
		t.Fatal(err)
	}
	if !saved.FinishNotified || saved.FinishPending {
		t.Fatalf("expected FinishNotified=true FinishPending=false, got %+v", saved)
	}
}

// Issue #101: a brand-new meta.json with no exit file and no tmux session yet
// is left alone during terminalStartGrace so WatchTick does not catch a
// terminal whose session is still being created.
func TestTerminalStartingGracePeriod(t *testing.T) {
	state := t.TempDir()
	tm := NewTerminalManager(state, nil, "")
	tm.SetSocketName(fmt.Sprintf("colonyhall-test-%d", time.Now().UnixNano()))

	startedAt := time.Date(2026, 12, 17, 7, 5, 50, 0, time.UTC)
	now := startedAt.Add(2 * time.Second)
	tm.SetClock(func() time.Time { return now })

	termDir := filepath.Join(state, "terminals", "coder", "starting")
	if err := os.MkdirAll(termDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rawMeta, _ := json.Marshal(TerminalMeta{
		AgentID:   "agent-1",
		Handle:    "coder",
		Name:      "starting",
		Command:   "sleep 10",
		Cwd:       state,
		ChannelID: "ch-1",
		StartedAt: startedAt,
	})
	if err := os.WriteFile(filepath.Join(termDir, "meta.json"), rawMeta, 0o600); err != nil {
		t.Fatal(err)
	}

	calls := 0
	tm.SetOnFinish(func(m *TerminalMeta) { calls++ })

	// Within grace period: must not be treated as finished.
	tm.WatchTick()
	if calls != 0 {
		t.Fatalf("expected 0 finish calls during startup grace, got %d", calls)
	}
	m, err := tm.Get("coder", "starting")
	if err != nil || m.FinishedAt != nil {
		t.Fatalf("terminal prematurely finished during grace: %+v (%v)", m, err)
	}

	// Past grace period without session or exit file: marked finished.
	now = startedAt.Add(terminalStartGrace + time.Second)
	tm.WatchTick()
	if calls != 1 {
		t.Fatalf("expected 1 finish call after grace period, got %d", calls)
	}
}

// Issue #101: a finish discovered by AdoptExisting before any agent is loaded
// stays pending until delivery succeeds on a later WatchTick / DeliverPending.
func TestTerminalAdoptExistingRetriesUntilDelivered(t *testing.T) {
	state := t.TempDir()
	tm := NewTerminalManager(state, nil, "")
	tm.SetSocketName(fmt.Sprintf("colonyhall-test-%d", time.Now().UnixNano()))

	startedAt := time.Date(2026, 12, 17, 7, 5, 50, 0, time.UTC)
	exitedAt := startedAt.Add(2 * time.Second)
	var clockMu sync.Mutex
	now := startedAt.Add(time.Hour)
	tm.SetClock(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	})

	termDir := filepath.Join(state, "terminals", "coder", "offline")
	if err := os.MkdirAll(termDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rawMeta, _ := json.Marshal(TerminalMeta{
		AgentID:   "agent-1",
		Handle:    "coder",
		Name:      "offline",
		Command:   "go test ./...",
		Cwd:       state,
		ChannelID: "ch-1",
		StartedAt: startedAt,
	})
	if err := os.WriteFile(filepath.Join(termDir, "meta.json"), rawMeta, 0o600); err != nil {
		t.Fatal(err)
	}
	exitPath := filepath.Join(termDir, "exit")
	if err := os.WriteFile(exitPath, []byte("0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(exitPath, exitedAt, exitedAt); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	ready := false
	attempts := 0
	delivered := 0
	firstAttemptDone := make(chan struct{}, 1)
	tm.SetOnFinishErr(func(m *TerminalMeta) error {
		mu.Lock()
		attempts++
		ok := ready
		if ok {
			delivered++
		}
		mu.Unlock()
		if !ok {
			select {
			case firstAttemptDone <- struct{}{}:
			default:
			}
			return errors.New("agent client not found")
		}
		return nil
	})

	if err := tm.AdoptExisting(); err != nil {
		t.Fatalf("AdoptExisting: %v", err)
	}
	select {
	case <-firstAttemptDone:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial AdoptExisting delivery attempt")
	}
	// Wait briefly for deliverFinish to release tm.delivering.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tm.mu.Lock()
		busy := tm.delivering["coder/offline"]
		tm.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	m, err := tm.Get("coder", "offline")
	if err != nil {
		t.Fatal(err)
	}
	if m.FinishedAt == nil || !m.FinishedAt.Equal(exitedAt) {
		t.Fatalf("FinishedAt = %v, want %v", m.FinishedAt, exitedAt)
	}
	if !m.FinishPending || m.FinishNotified {
		t.Fatalf("expected FinishPending=true FinishNotified=false after failed delivery, got %+v", m)
	}

	// Agent becomes available: after the backoff delay WatchTick retries and delivers once.
	mu.Lock()
	ready = true
	mu.Unlock()
	clockMu.Lock()
	now = now.Add(terminalTickRetryBase)
	clockMu.Unlock()
	tm.WatchTick()
	tm.WatchTick()

	mu.Lock()
	gotDelivered := delivered
	gotAttempts := attempts
	mu.Unlock()
	if gotDelivered != 1 || gotAttempts != 2 {
		t.Fatalf("delivered=%d attempts=%d, want delivered=1 attempts=2", gotDelivered, gotAttempts)
	}
	m, err = tm.Get("coder", "offline")
	if err != nil {
		t.Fatal(err)
	}
	if m.FinishPending || !m.FinishNotified {
		t.Fatalf("expected FinishPending=false FinishNotified=true after delivery, got %+v", m)
	}
}

// Issue #101 backward compatibility: an already-finished meta.json from before
// finish_pending existed must not be spuriously re-notified on restart.
func TestTerminalLegacyFinishedNotRenotified(t *testing.T) {
	state := t.TempDir()
	tm := NewTerminalManager(state, nil, "")
	tm.SetSocketName(fmt.Sprintf("colonyhall-test-%d", time.Now().UnixNano()))

	startedAt := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	finishedAt := startedAt.Add(time.Minute)
	tm.SetClock(func() time.Time { return finishedAt.Add(time.Hour) })

	termDir := filepath.Join(state, "terminals", "coder", "legacy")
	if err := os.MkdirAll(termDir, 0o700); err != nil {
		t.Fatal(err)
	}
	code := 0
	rawMeta, _ := json.Marshal(TerminalMeta{
		AgentID:    "agent-1",
		Handle:     "coder",
		Name:       "legacy",
		Command:    "echo old",
		Cwd:        state,
		ChannelID:  "ch-1",
		StartedAt:  startedAt,
		FinishedAt: &finishedAt,
		ExitCode:   &code,
	})
	if err := os.WriteFile(filepath.Join(termDir, "meta.json"), rawMeta, 0o600); err != nil {
		t.Fatal(err)
	}

	calls := 0
	tm.SetOnFinish(func(m *TerminalMeta) { calls++ })

	if err := tm.AdoptExisting(); err != nil {
		t.Fatal(err)
	}
	tm.WatchTick()
	if calls != 0 {
		t.Fatalf("legacy finished terminal triggered %d notifications, want 0", calls)
	}
}

// Two sequential deliverFinish calls with the same stale meta snapshot (e.g.
// DeliverPending and WatchTick both picking up a terminal before either finishes)
// must invoke onFinish only once.
func TestDeliverFinishDeduplicatesSequentialStaleMeta(t *testing.T) {
	state := t.TempDir()
	tm := NewTerminalManager(state, nil, "")

	startedAt := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	finishedAt := startedAt.Add(time.Second)
	code := 0
	stale := TerminalMeta{
		AgentID:        "agent-1",
		Handle:         "coder",
		Name:           "once",
		Command:        "echo ok",
		Cwd:            state,
		ChannelID:      "ch-1",
		StartedAt:      startedAt,
		FinishedAt:     &finishedAt,
		ExitCode:       &code,
		FinishPending:  true,
		FinishNotified: false,
	}
	termDir := filepath.Join(state, "terminals", "coder", "once")
	if err := os.MkdirAll(termDir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(stale)
	if err := os.WriteFile(filepath.Join(termDir, "meta.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	calls := 0
	tm.SetOnFinishErr(func(m *TerminalMeta) error {
		calls++
		return nil
	})

	cp1, cp2 := stale, stale
	tm.deliverFinish(&cp1)
	tm.deliverFinish(&cp2)

	if calls != 1 {
		t.Fatalf("onFinish called %d times for sequential stale copies, want 1", calls)
	}

	// A stale snapshot from an older StartedAt must also be ignored even if a
	// newer run with the same name is pending.
	newer := stale
	newer.StartedAt = startedAt.Add(time.Minute)
	newerRaw, _ := json.Marshal(newer)
	if err := os.WriteFile(filepath.Join(termDir, "meta.json"), newerRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	oldSnap := stale
	tm.deliverFinish(&oldSnap)
	if calls != 1 {
		t.Fatalf("stale StartedAt snapshot triggered delivery: calls=%d, want 1", calls)
	}
}

// Persistent failures (e.g. an agent removed from this guard) back off on
// WatchTick and stop retrying on ticks after terminalTickRetryWindow, while
// DeliverPending (triggered by reconcile) still retries unconditionally.
func TestWatchTickBackoffStopsAfterWindowAndDeliverPendingRetries(t *testing.T) {
	state := t.TempDir()
	tm := NewTerminalManager(state, nil, "")
	tm.SetSocketName(fmt.Sprintf("colonyhall-test-%d", time.Now().UnixNano()))

	startedAt := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	finishedAt := startedAt.Add(time.Second)
	now := finishedAt.Add(time.Second)
	tm.SetClock(func() time.Time { return now })

	termDir := filepath.Join(state, "terminals", "ghost", "job")
	if err := os.MkdirAll(termDir, 0o700); err != nil {
		t.Fatal(err)
	}
	code := 0
	raw, _ := json.Marshal(TerminalMeta{
		AgentID:        "missing-agent",
		Handle:         "ghost",
		Name:           "job",
		Command:        "true",
		Cwd:            state,
		ChannelID:      "ch-1",
		StartedAt:      startedAt,
		FinishedAt:     &finishedAt,
		ExitCode:       &code,
		FinishPending:  true,
		FinishNotified: false,
	})
	if err := os.WriteFile(filepath.Join(termDir, "meta.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	shouldFail := true
	attempts := 0
	tm.SetOnFinishErr(func(m *TerminalMeta) error {
		attempts++
		if shouldFail {
			return errors.New("agent client not found")
		}
		return nil
	})

	// First tick tries immediately and fails.
	tm.WatchTick()
	if attempts != 1 {
		t.Fatalf("after first tick: attempts=%d, want 1", attempts)
	}

	// Immediate next tick (before 5s backoff) does not retry.
	now = now.Add(2 * time.Second)
	tm.WatchTick()
	if attempts != 1 {
		t.Fatalf("before backoff elapsed: attempts=%d, want 1", attempts)
	}

	// After 5s backoff: retries once (attempt 2); next delay is 10s.
	now = now.Add(3 * time.Second)
	tm.WatchTick()
	if attempts != 2 {
		t.Fatalf("after 5s backoff: attempts=%d, want 2", attempts)
	}
	now = now.Add(5 * time.Second)
	tm.WatchTick()
	if attempts != 2 {
		t.Fatalf("before 10s backoff elapsed: attempts=%d, want 2", attempts)
	}

	// Past the tick retry window: WatchTick stops retrying altogether.
	now = now.Add(terminalTickRetryWindow + time.Minute)
	beforeWindowEnd := attempts
	tm.WatchTick()
	now = now.Add(10 * time.Minute)
	tm.WatchTick()
	if attempts != beforeWindowEnd {
		t.Fatalf("WatchTick kept retrying after window: attempts=%d, want %d", attempts, beforeWindowEnd)
	}

	// DeliverPending (e.g. from reconcile when the agent returns) still retries and succeeds.
	shouldFail = false
	tm.DeliverPending()
	if attempts != beforeWindowEnd+1 {
		t.Fatalf("DeliverPending did not retry: attempts=%d, want %d", attempts, beforeWindowEnd+1)
	}
	saved, err := tm.Get("ghost", "job")
	if err != nil {
		t.Fatal(err)
	}
	if !saved.FinishNotified || saved.FinishPending {
		t.Fatalf("expected delivered state after DeliverPending, got %+v", saved)
	}
}

type levelCaptureHandler struct {
	mu      sync.Mutex
	records []slog.Level
}

func (h *levelCaptureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *levelCaptureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.records = append(h.records, r.Level)
	h.mu.Unlock()
	return nil
}
func (h *levelCaptureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *levelCaptureHandler) WithGroup(string) slog.Handler      { return h }

// Repeated failures for the same terminal log WARN once and DEBUG thereafter.
func TestHandleTerminalFinishLogsRepeatsAtDebug(t *testing.T) {
	h := &levelCaptureHandler{}
	s := &Supervisor{
		Log:    slog.New(h),
		agents: map[string]*managed{},
	}
	meta := &TerminalMeta{
		AgentID:   "missing-agent",
		Handle:    "ghost",
		Name:      "job",
		StartedAt: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC),
	}

	for i := 0; i < 3; i++ {
		if err := s.handleTerminalFinish(meta); err == nil {
			t.Fatalf("call %d: expected error for missing agent", i)
		}
	}

	h.mu.Lock()
	got := append([]slog.Level(nil), h.records...)
	h.mu.Unlock()
	want := []slog.Level{slog.LevelWarn, slog.LevelDebug, slog.LevelDebug}
	if len(got) != len(want) {
		t.Fatalf("logged levels = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("record %d level = %v, want %v (all=%v)", i, got[i], want[i], got)
		}
	}
}
