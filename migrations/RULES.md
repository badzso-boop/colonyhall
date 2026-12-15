# Adatbázis-szabályok (PostgreSQL: `migrations/`, `*/postgres/queries.sql`)

Az adatbázisra vonatkozó, ellenőrizhető szabályok. Mindegyik szabálynál szerepel, hogy mi ellenőrzi: **gép** (teszt, szkript; a CI elbukik, ha sérül), vagy **review**. A háttér és az indoklás: `CLAUDE.md` (4–6. és 10. szabály), `docs/02-muszaki-specifikacio.md` (adatmodell), `docs/23-elkulonites.md` (RLS). A Postgres-tesztek: `make test-pg` (vagy a `make ci` eldobható Postgresszel).

## Migrációk

| # | Szabály | Ellenőrzés |
|---|---|---|
| DB-01 | **Már lefutott migrációt nem módosítunk, nem nevezünk át és nem törlünk.** Sémaváltozás = új migráció. Kivétel csak a valódi adaton le sem futni tudó migráció javítása, ahol az már lefutott, ott nem változtat semmit; a `scripts/check-migrations.sh` `fixed` listája okkal sorolja fel (eddig: `00078`, az `untitled-…` nevek ütközése). Az új migráció száma nagyobb, mint az alapág utolsóé, és minden szám egyszer szerepel. | gép: `scripts/check-migrations.sh` (`make lint`, `make check-migrations`, CI `go-lint`); az alapág a PR bázisa, push után az előző commit |
| DB-02 | `goose`, sorszámozott SQL (`NNNNN_leiras.sql`), `-- +goose Up` és `-- +goose Down` résszel. | gép: a migrációk minden Postgres-teszt elején lefutnak |
| DB-03 | Kiterjeszt-majd-szűkít minta: új oszlop először nullable vagy alapértékes, a régi kód mellett is működik; a régi oszlop csak egy későbbi kiadásban szűnik meg. | review |

## Adatok

| # | Szabály | Ellenőrzés |
|---|---|---|
| DB-04 | **Append-only táblák:** a sorok soha nem törlődnek és nem módosulnak, kivéve a felsorolt oszlopokat. Lista: `message` (csak `reply_count`, `last_reply_at`, `deleted_at`, `deleted_by`), `event`, `agent_run`, `run_error`, `audit_log`, `operator_audit`, `model_price`, `wiki_revision`, `tool_call`, `extension_approval`, `message_action`, `project_rules_version`, `agent_session_state_version`, `agent_session_log_entry`, `agent_session_name_history`, `test_run` (csak az állapotoszlopok: `status`, `exit_code`, `runner_id`, a számlálók, `duration_ms`, `started_at`, `finished_at`), `test_case_result`, `test_run_attachment`, `focus_plan_revision`, `agent_role_rules`, `work_item_event`, `work_test_report`, `work_acceptance`, `work_signal`, `work_budget_override`, `work_ab_baseline`, `deploy_run_log`. Törlés = `deleted_at` jelölés. | gép: a `colony_append_only` trigger (migráció `00076`) elutasítja a módosítást (SQLSTATE `23001`); `storetest/dbrules_test.go` `TestPostgresAppendOnly` ellenőrzi, hogy a lista és a triggerek egyeznek, és hogy a tiltott módosítás elbukik |
| DB-05 | Ha egy migrációnak tényleg át kell írnia egy append-only táblát (adatpótlás), ugyanabban a migrációban kikapcsolja és visszakapcsolja a triggert: `ALTER TABLE t DISABLE TRIGGER t_append_only; … ENABLE TRIGGER t_append_only;`. | review |
| DB-06 | **Tranzakciós outbox:** minden állapotváltozás ugyanabban a tranzakcióban írja az `event` táblát, mint maga az adat. | gép: az `eventlog.Store.Append` tranzakción kívül `ErrNoTransaction`-t ad (memória és Postgres); `storetest` `testEventlog` |
| DB-07 | **Az eseménysorszám advisory lock alatt kap értéket** (`pg_advisory_xact_lock`, a commitig tartva): egy író egyszerre, így a sorszámok a commit sorrendjében látszanak, és az olvasó nem ugorhat át eseményt. | gép: `storetest/dbrules_test.go` `TestPostgresEventSeqCommitOrder` (a lock nélkül elbukik) |

## Elkülönítés (több ügyfél)

| # | Szabály | Ellenőrzés |
|---|---|---|
| DB-08 | Minden új tábla `workspace_id`-t kap (vagy indokolt kivétel a `noTenantPolicy` listán), `ENABLE` + `FORCE ROW LEVEL SECURITY`-t és `tenant` szabályt, ugyanabban a migrációban. | gép: `storetest/rls_test.go` `TestPostgresRowLevelSecurity` |
| DB-09 | Feltöltő migráció a `FORCE` miatt `SET LOCAL colony.system = 'on'`-nal kezdődik. | review (a migráció a tesztekben elbukik nélküle, ha sort ír) |
| DB-10 | Új végpont, MCP-eszköz vagy útvonal-paraméter → a `internal/e2e/crosstenant_test.go` lefedi. | gép: `crosstenant_test.go` (egy új paraméterfajtát hozzá kell rendelni egy acme-objektumhoz) |

## Lekérdezések

| # | Szabály | Ellenőrzés |
|---|---|---|
| DB-11 | SQL a modul `postgres/queries.sql`-jébe kerül, a Go-kódot az sqlc generálja (`make gen`); kézzel írt SQL-t a Go-kódban csak indokolt esetben használunk (pl. dinamikus szűrő). | gép: `make gen-check`; review |
| DB-12 | A tárak hiányzó sorra `db.ErrNotFound`-ot, egyedi kulcs ütközésére `db.ErrConflict`-ot adnak (`db.NotFound`, `db.Affected`, `db.IsUniqueViolation`). | gép: `internal/storetest` |
| DB-13 | Tranzakciót csak a szolgáltatás nyit (`TxRunner.InTx`), a tár soha; a tár a kontextusból veszi a futó tranzakciót. | review |
