// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package storetest

import (
	"context"
	"errors"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"colonyhall/internal/eventlog"
	evpg "colonyhall/internal/eventlog/postgres"
	"colonyhall/internal/modules/conversation"
	convpg "colonyhall/internal/modules/conversation/postgres"
	idpg "colonyhall/internal/modules/identity/postgres"
	"colonyhall/internal/platform/db"
	"colonyhall/migrations"
)

// appendOnly lists the tables whose rows are never deleted and never
// changed (migrations/RULES.md DB-04), with the columns that may change.
// A new append-only table goes into its migration's trigger and here.
var appendOnly = map[string][]string{
	"message":                     {"reply_count", "last_reply_at", "deleted_at", "deleted_by"},
	"event":                       nil,
	"agent_run":                   nil,
	"run_error":                   nil,
	"audit_log":                   nil,
	"operator_audit":              nil,
	"model_price":                 nil,
	"wiki_revision":               nil,
	"tool_call":                   nil,
	"extension_approval":          nil,
	"message_action":              nil,
	"project_rules_version":       nil,
	"agent_session_state_version": nil,
	"agent_session_log_entry":     nil,
	"agent_session_name_history":  nil,
	"test_run": {"status", "exit_code", "runner_id", "total", "passed", "failed", "skipped", "flaky",
		"duration_ms", "started_at", "finished_at"},
	"test_case_result":     nil,
	"test_run_attachment":  nil,
	"focus_plan_revision":  nil,
	"agent_role_rules":     nil,
	"work_item_event":      nil,
	"work_budget_override": nil,
	"work_signal":          nil,
	"work_ab_baseline":     nil,
	"work_test_report":     nil,
	"work_acceptance":      nil,
	"deploy_run_log":       nil,
}

// openRulesDB gives a fresh, migrated database as the application role,
// or skips without COLONY_TEST_DATABASE_URL (see `make test-pg`).
func openRulesDB(t *testing.T) *db.Postgres {
	t.Helper()
	url := os.Getenv("COLONY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("COLONY_TEST_DATABASE_URL not set")
	}
	url = AppRoleDatabase(t, url)
	ctx := context.Background()
	pg, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pg.Pool.Close)
	if err := migrations.Up(ctx, pg.Pool); err != nil {
		t.Fatal(err)
	}
	return pg
}

// TestPostgresAppendOnly proves that the database itself refuses to change
// or delete append-only rows (CLAUDE.md rule 4), not just the code.
func TestPostgresAppendOnly(t *testing.T) {
	pg := openRulesDB(t)
	ctx := context.Background()

	// Every listed table has the trigger with exactly the listed columns,
	// and no other table has it.
	rows, err := pg.Pool.Query(ctx, `SELECT c.relname, t.tgnargs, t.tgargs
		FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid JOIN pg_proc p ON p.oid = t.tgfoid
		WHERE p.proname = 'colony_append_only' AND NOT t.tgisinternal AND t.tgenabled <> 'D'`)
	must(t, err)
	seen := map[string]bool{}
	for rows.Next() {
		var table string
		var nargs int16
		var raw []byte
		must(t, rows.Scan(&table, &nargs, &raw))
		seen[table] = true
		want, ok := appendOnly[table]
		if !ok {
			t.Errorf("table %s has the append-only trigger but is not listed in appendOnly", table)
			continue
		}
		if got := splitTriggerArgs(raw, int(nargs)); !sameSet(got, want) {
			t.Errorf("table %s: mutable columns %v, want %v", table, got, want)
		}
	}
	must(t, rows.Err())
	for table := range appendOnly {
		if !seen[table] {
			t.Errorf("table %s has no enabled append-only trigger (migrations/RULES.md DB-04)", table)
		}
	}

	f := setup(t, pgBackend(pg))
	in := db.WithWorkspace(ctx, f.ws.ID)
	conv := &convpg.Store{DB: pg}
	m := conversation.Message{ID: gen.New(), WorkspaceID: f.ws.ID, ChannelID: f.channel.ID, AuthorID: f.human.ID,
		Kind: "text", Body: "original", CreatedAt: t0}
	must(t, conv.InsertMessage(in, m))
	ev, err := eventlog.NewEvent(gen.New(), f.ws.ID, "test.event", f.human.ID, f.channel.ID, "test", m.ID, nil, t0)
	must(t, err)
	events := &evpg.Store{DB: pg}
	must(t, pg.InTx(in, func(ctx context.Context) error { return events.Append(ctx, &ev) }))

	exec := func(sql string, args ...any) error {
		return pg.InTx(in, func(ctx context.Context) error {
			_, err := pg.Q(ctx).Exec(ctx, sql, args...)
			return err
		})
	}
	refused := func(what string, err error) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23001" {
			t.Errorf("%s: got %v, want the append-only refusal (23001)", what, err)
		}
	}
	refused("editing a message body", exec(`UPDATE message SET body = 'changed' WHERE id = $1`, m.ID))
	refused("deleting a message", exec(`DELETE FROM message WHERE id = $1`, m.ID))
	refused("changing an event", exec(`UPDATE event SET type = 'other' WHERE id = $1`, ev.ID))
	refused("deleting an event", exec(`DELETE FROM event WHERE id = $1`, ev.ID))

	// The listed columns still change: the thread counter and the soft delete.
	must(t, conv.BumpThread(in, m.ID, t0.Add(time.Minute)))
	must(t, conv.RetractMessage(in, m.ID, f.human.ID, t0.Add(2*time.Minute)))
	got, err := conv.MessageByID(in, m.ID)
	must(t, err)
	if got.Body != "original" || got.DeletedAt == nil {
		t.Fatalf("after the allowed updates: body %q, deleted_at %v", got.Body, got.DeletedAt)
	}
}

// TestPostgresEventSeqCommitOrder proves the single-writer rule of the event
// log (CLAUDE.md rule 1, advisory lock): a second append waits until the
// first transaction commits, so sequence order is commit order and a reader
// that saw seq N never misses a smaller number committed later.
func TestPostgresEventSeqCommitOrder(t *testing.T) {
	pg := openRulesDB(t)
	f := setup(t, pgBackend(pg))
	in := db.WithWorkspace(context.Background(), f.ws.ID)
	events := &evpg.Store{DB: pg}
	newEvent := func() *eventlog.Event {
		e, err := eventlog.NewEvent(gen.New(), f.ws.ID, "test.event", f.human.ID, f.channel.ID, "test", gen.New(), nil, t0)
		must(t, err)
		return &e
	}
	first, second := newEvent(), newEvent()

	appended, release := make(chan struct{}), make(chan struct{})
	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	var once sync.Once
	letGo := func() { once.Do(func() { close(release) }) }
	// A failing check must still end the open transaction, or closing the
	// pool would wait for it forever.
	defer func() { letGo(); _, _ = <-firstDone, <-secondDone }()
	go func() {
		firstDone <- pg.InTx(in, func(ctx context.Context) error {
			if err := events.Append(ctx, first); err != nil {
				close(appended)
				return err
			}
			close(appended)
			<-release // hold the transaction (and the lock) open
			return nil
		})
	}()
	<-appended
	go func() {
		secondDone <- pg.InTx(in, func(ctx context.Context) error { return events.Append(ctx, second) })
	}()

	select {
	case err := <-secondDone:
		secondDone <- err
		t.Fatalf("the second append finished while the first transaction was open (err %v): the append lock is not held until commit", err)
	case <-time.After(300 * time.Millisecond):
	}
	letGo()
	var firstErr, secondErr error
	select {
	case firstErr = <-firstDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the first transaction never committed")
	}
	select {
	case secondErr = <-secondDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the second append never finished after the first commit")
	}
	firstDone <- firstErr // the deferred cleanup reads them again
	secondDone <- secondErr
	must(t, firstErr)
	must(t, secondErr)
	if first.Seq >= second.Seq {
		t.Fatalf("seq %d (committed first) >= seq %d (committed second)", first.Seq, second.Seq)
	}
}

// pgBackend is the part of a Backend that setup needs.
func pgBackend(pg *db.Postgres) Backend {
	return Backend{Tx: pg, Identity: &idpg.Store{DB: pg}, Conversation: &convpg.Store{DB: pg}}
}

// splitTriggerArgs splits pg_trigger.tgargs: n NUL-terminated strings.
func splitTriggerArgs(raw []byte, n int) []string {
	var out []string
	start := 0
	for i, c := range raw {
		if c == 0 {
			out = append(out, string(raw[start:i]))
			start = i + 1
		}
	}
	return out[:min(n, len(out))]
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	a, b = append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(a)
	sort.Strings(b)
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
