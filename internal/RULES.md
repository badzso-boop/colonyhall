# Backend-szabályok (Go: `internal/`, `cmd/`)

A szerver és az őr kódjára vonatkozó, ellenőrizhető szabályok. Mindegyik szabálynál szerepel, hogy mi ellenőrzi: **gép** (lint, teszt, szkript; a CI elbukik, ha sérül), vagy **review** (még nincs gépi ellenőrzése). A háttér és az indoklás: `CLAUDE.md` („Architektúra-szabályok”), `docs/02-muszaki-specifikacio.md`, `docs/23-elkulonites.md`. Az adatbázis szabályai: [`migrations/RULES.md`](../migrations/RULES.md), a webes felületéi: [`web/RULES.md`](../web/RULES.md).

Ha egy szabály változik, ez a fájl és a hozzá tartozó ellenőrzés együtt változik.

## Rétegek és modulok

| # | Szabály | Ellenőrzés |
|---|---|---|
| BE-01 | Funkciónkénti modul (`internal/modules/<modul>/`), befelé mutató függőséggel: `model.go` + `events.go` ← `service.go` ← `store.go` (port) ← `postgres/`, `memory/` (adapterek), `httpapi/`, `mcptools/` (transzport). | gép: `.golangci.yml` depguard, `module-core-has-no-io` (a modulmagban nincs `pgx`, `net/http`, MCP, WebSocket) |
| BE-02 | Egy modul egy másik modulnak csak a gyökércsomagját (`api.go`) hívhatja, az adaptereit soha. | gép: depguard `no-foreign-adapters` (új modulnál az adaptercsomagjait fel kell venni a listára) |
| BE-03 | Modulok közti reakció eseménnyel megy (outbox + fogyasztó), nem közvetlen hívással. | review |
| BE-04 | A `internal/platform` általános: nem függ modultól és a `httpx`-től. A `internal/policy` tiszta függvények gyűjteménye, nem importál semmit a projektből. | gép: depguard `platform-is-generic`, `policy-is-pure` |
| BE-05 | Az őr (`internal/guard`, `cmd/colony`) csak a nyilvános REST/WebSocket API-n beszél a szerverrel. | gép: depguard `guard-is-an-api-client` |
| BE-06 | Az összerakás egy helyen van: `internal/server` (a `cmd/colonyhall` hívja). Más nem importálja. | gép: depguard (`only cmd/ may use the composition root`) |

## Fájlok és közös kód

| # | Szabály | Ellenőrzés |
|---|---|---|
| BE-07 | **Egy fájl = egy téma.** Egy szolgáltatás témánként bomlik fájlokra (pl. `conversation`: `channels.go`, `members.go`, `send.go`, `messages.go`, `pause.go`). Irányérték: 600 sor fölött érdemes szétbontani, 1000 fölött indokolni kell. Ha a szétbontás csak erőltetett lenne, a méret elfogadható. | review. A mostani 1000 sor feletti fájlok (2026-12-12): `storetest/storetest.go` (tesztkészlet), `server/server.go`, `guard/host.go`, `guard/direct.go`, `delegation/service.go`, `workshop/service.go`, `hosts/service.go` |
| BE-08 | **Egy segédfüggvény egy helyen él.** Ha két csomagnak ugyanaz kell, a közös csomagba kerül, és paraméterrel bővül, nem másolattal. Közös helyek: `platform/textutil` (`ClipWith`, `Clip`, `Fit`, `Truncate`, `OneLine`, `EmptyAsNull`), `platform/sliceutil` (`Unique`), `platform/ids` (`NilAsNull`), `platform/ptr` (`To`, `Value`, `Int32`, `Int`), `platform/db` (`NotFound`, `Affected`, `Conflict`), `platform/filelinks`, `httpx` (HTTP-transzport), `mcpx` (MCP-transzport), `identity.Actor.IsActiveAdmin` (admin-ellenőrzés), `identity.Actor.CanWrite` / `CanWriteAsHuman` (írhat-e, illetve ember-e az író). | review. Segítség a kereséshez: azonos nevű, nem exportált függvény két csomagban (lásd a PR leírását) |
| BE-09 | Generált fájlt (`internal/apispec`, `*/postgres/sqlcgen`) kézzel nem szerkesztünk; a forrás az `api/openapi.yaml` és a `queries.sql`, utána `make gen`. | gép: `make gen-check` (CI `gen-check`) |

## Domain és alkalmazásréteg

| # | Szabály | Ellenőrzés |
|---|---|---|
| BE-10 | **Idő, azonosító, véletlen porton át** (`clock.Clock`, `ids.Generator`, `Random`); a domainben és az alkalmazásrétegben tilos a `time.Now()`, a közvetlen UUID-generálás és a `math/rand`. | review. Ismert kivételek: `files/fsrelay.go` (memóriabeli időbélyegek), `workshop/routine.go:118` (cron-érvényesség), `notes/memory/store.go:39`. Gépesíthető `forbidigo`-val |
| BE-11 | Az idő azért jön porton át, mert így a tesztben léptethető óra fut: egy lejárat, időkorlát vagy ütemezés tesztje percek helyett azonnal és mindig ugyanúgy fut le, és a „most” egy kérésen belül egyetlen érték (nem csúszik el két hívás között). | (a BE-10 indoklása) |
| BE-12 | Minden állapotváltozás és az eseménye **egy tranzakcióban** íródik (tranzakciós outbox). | gép: az `eventlog.Store.Append` tranzakción kívül `ErrNoTransaction`-t ad (mindkét tárban), így minden teszt elkapja; `storetest` `testEventlog` |
| BE-13 | Minden hívás `workspace_id`-hoz kötött, a jogosultság minden hívásnál ellenőrizve. Kérést kiszolgáló kód nem kapcsol rendszermódot. | gép: depguard `system-mode-is-background-only`, `internal/e2e/crosstenant_test.go`, `storetest/rls_test.go` |
| BE-14 | Az agent konfigurációja nem módosítható (`POST /agents` egyszer, a régi szerkesztő végpontok 409). | gép: e2e tesztek |
| BE-15 | Agenttől jövő tartalom adat, nem utasítás: az agentnek átadott szöveg mindig `<colonyhall_message …>` keretben megy. | gép: `guard` fuzz tesztek (`FuzzDirectPromptFraming`) |

## Szerződés és tesztek

| # | Szabály | Ellenőrzés |
|---|---|---|
| BE-16 | Szerződés-első: REST/WebSocket változás először az `api/openapi.yaml`-ben. Az e2e tesztek minden választ az OpenAPI-leíráshoz mérnek. | gép: `internal/e2e` (válasz-validálás), `make gen-check` |
| BE-17 | Minden `Store` interfészre ugyanaz a `internal/storetest` készlet fut a `memory` és a `postgres` megvalósításon. | gép: `go test ./internal/storetest` és `make test-pg` |
| BE-18 | Hibajavításhoz tartozik egy teszt, ami a hiba nélkül elbukott volna. | review |
| BE-19 | Hibarészlet nem megy a chatbe: csak „I ran into an error” + `[error:<id>]`. | review + e2e |
| BE-20 | Titok nem kerül a repóba, a naplóba és a chatbe; a tokenek csak hash-elve tárolódnak. | gép: `make privacy` (gitleaks, privát adatok) |
