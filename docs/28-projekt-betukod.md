# Projektenkénti betűkód a tervek azonosítójában (feladatleírás)

**Állapot:** megírandó (döntés: Norbi, 2026-12-16). Ez a fájl a megvalósítás feladatleírása; a kész munka után a lényege a `docs/27` megfelelő pontjaiba kerül (5.1, 9.2, 19.3, új 13.x pont), ez a fájl pedig törölhető vagy rövid döntési jegyzetté szűkíthető.

## Cél

A Fókusz-tervek azonosítója ma `P-<szám>` (pl. `P-2`), a tételeké `P-<szám>/<tétel>` (pl. `P-2/3`). Döntés: a `P` helyére **a terv projektjének három betűből álló, véletlenszerű kódja** kerül, amely a munkaterületen belül egyedi: `KRV-2`, `KRV-2/3`. A szám marad, ahogy ma: a munkaterületen belüli sorszám.

## Döntések (kötelezőek)

1. **A betűkód a projekthez tartozik**, nem a tervhez: egy projekt minden terve ugyanazt a kódot kapja (mint a Jira kulcsa). Projekt nélküli terv: marad `P-`.
2. **Három nagybetű, `A–Z`, véletlenszerű**, a projekt létrehozásakor a szerver adja (a `Random` porttal, nem `math/rand`-dal: 2. architektúra-szabály). Egyedi a munkaterületen belül: egyedi index `(workspace_id, ref_key)`, ütközéskor új sorsolás (pár próbálkozás, utána hiba).
   - Ne ütközzön a meglévő egybetűs előtagokkal: a három betű miatt a `P-` és a `Q-` (kérdések) nem keverhető vele.
   - Ajánlott: kis tiltólista a nem kívánt szavakra (pl. trágár hárombetűsek), és ne legyen `AAA`-szerű ismétlés. Nem kötelező.
3. **A szám nem változik:** a tervszám továbbra is a munkaterület sorszáma (`focus_plan.number`, egyedi a munkaterületen). Az előtag csak megjelenítés: `KRV-2` és `P-2` ugyanazt a tervet jelenti.
4. **A régi hivatkozások örökre működnek:** a felismerés elfogad `P-2`-t, `KRV-2`-t, `2`-t és UUID-t is (a `KRV-2` csak akkor, ha a terv projektjének tényleg ez a kódja; eltérő kódnál nem található).
5. **Az ágnevek és a munkamenet-név technikai utótagja nem változnak:** `plan/p<szám>-<slug>`, `docs/plan-p<szám>-<slug>`, `colony/<handle>/p<szám>-<tétel>`, `docs/plans/p<szám>-<slug>.md`, valamint a feladat-munkamenet ütközés-feloldó utótagja (`…-p<szám>-task<tétel>`, `internal/modules/work/items.go` `ThreadSessionName`, amelyet a #118 óta a szál többi agentje is örökölhet a saját nevével kiegészítve, lásd `docs/27` 19.3). A meglévő ágak, fájlok és munkamenet-nevek így nem törnek el, és a 19.3-as 60 karakteres / szószámos szabály sem sérül; ezek nem tervazonosítók, csak technikai nevek. A felhasználónak mutatott szál- és PR-címekben (`KRV-12/3 · <munkamenet-név>`) viszont az új kód jelenik meg.
6. **A kód nem szerkeszthető** az első változatban (egyszerűség; később admin-szerkesztés jöhet, ha kell).

## Megvalósítás lépései

### Adatbázis (`migrations/`, kiterjeszt-majd-szűkít)

- Új migráció (a következő szabad szám a `main` fölött; a `make check-migrations` ellenőrzi):
  - `project.ref_key text` (null megengedett az átmenethez), `CHECK (ref_key ~ '^[A-Z]{3}$')`, egyedi index `(workspace_id, ref_key) WHERE ref_key IS NOT NULL`.
  - `focus_plan.ref_key text` (null = `P`): a terv a projektje kódját **lemásolja** létrehozáskor és projekt-beállításkor, hogy a `Plan.Ref()` tiszta modellfüggvény maradhasson (nem kell hozzá a projekt betöltése).
  - Feltöltés a meglévő sorokra: minden meglévő projekt kapjon egyedi véletlen kódot (plpgsql ciklus, `chr(65 + floor(random()*26))` ×3, ütközésre újra), utána a meglévő tervek `ref_key`-e a projektjükéből. A `FORCE ROW LEVEL SECURITY` miatt a feltöltő migráció `SET LOCAL colony.system = 'on'`-nal kezdődik (10. szabály).
- A sqlc-lekérdezések (`internal/modules/projects/postgres/queries.sql`, `internal/modules/plans/postgres/queries.sql`) írják és olvassák az új oszlopot; utána `make gen`.

### Szerver

- `internal/modules/projects`: a `Project` modell kap egy `RefKey string` mezőt; a `Create` sorsolja (a `Random` porttal), ütközésre újrapróbál (a store egyedi-index hibáját `ErrConflict`-ként adja vissza). Memória-store: ugyanaz az egyediség. Store-szerződésteszt (`internal/storetest`): két projekt nem kaphat azonos kódot ugyanabban a munkaterületen, másikban igen.
- `internal/modules/plans`:
  - `model.go`: `Plan.RefKey`; `Ref()` → `RefKey`, ha van, különben `P`; plusz `-<szám>`.
  - `service.go`: `Create` (és az alapértelmezett projekt ága) és `SetProject` beállítja a terv `RefKey`-ét a projektéből (projektcserénél frissül).
  - `refRe` (`service.go` ~306. sor, ma `^(?i)(?:p-?)?([1-9][0-9]{0,6})$`) → fogadja a `[A-Za-z]{1,3}-?<szám>` alakot; ha az előtag nem `P` és nem egyezik a talált terv `RefKey`-ével, `ErrNotFound`.
- `internal/modules/work`:
  - `model.go:330` `Ref(planNumber, number int)` → a terv azonosítóját kapja (`Ref(planRef string, number int)` vagy `Ref(p plans.Plan, n int)`); kb. 38 hívási hely van, mind a terv `Ref()`-jét adja át.
  - A tételhivatkozások felismerése (`items.go` `DependsOn` „`P-12/3`”, `supervise.go` ~431. sor) fogadja az új alakot is.
- MCP-eszközleírások: a „`P-NN`”, „`P-12/3`” példák → „`KRV-12`, `KRV-12/3` (or `P-12` for a plan without a project)” (`internal/modules/plans/mcptools/tools.go`, `internal/modules/work/mcptools/*.go`, `internal/modules/deploy/mcptools/tools.go`).
- Commit- és PR-címek (`integrate.go`: `P-12/3 · <cím>`, záró PR: `P-2 · <cím>`) a `Ref()`-ből jönnek, maguktól átállnak; ezt teszt rögzítse.

### API és felület

- `api/openapi.yaml`: a `Project` sémába `ref_key` (csak olvasható), a `FocusPlan.ref` leírása `"KRV-12 (P-12 without a project)"`; utána `make gen`.
- `web/`: a felület a szervertől kapott `ref` mezőt mutatja (a `P-${…}` alakot sehol nem rakja össze, ezt ellenőrizd újra); a projekt oldalán/kártyáján jelenjen meg a kód (i18n-kulccsal, magyar és angol szöveggel). A komponens-kommentek „`P-N`” példái frissüljenek.

### Dokumentáció

- `docs/27`: 5.1 (terv létrehozása, azonosító), 9.2 (commit- és PR-cím), 19.3 (szál-cím példa: `KRV-12/3 · add-quiz-result-api-dto`; a `…-p12-task3` utótag és a szálbeli névöröklés változatlan marad), új 13.x pont ezzel a döntéssel; `docs/en/api.md` a `go run ./scripts/apidoc`-kal.

## Tesztek (kötelezők)

- Egység: `Plan.Ref()` projekttel és nélküle; a `refRe` elfogadja a `KRV-2`, `krv2`, `P-2`, `2` alakot, és elutasítja a hibás előtagot.
- Store-szerződés (memória + Postgres): egyedi kód munkaterületen belül; a feltöltő migráció után minden projektnek van kódja (Postgres-teszt).
- e2e (memória): projektes terv létrehozása → `ref` = `<KÓD>-<n>`; projekt nélküli → `P-<n>`; `GET /plans/<KÓD>-<n>` és `GET /plans/P-<n>` ugyanazt adja; integráláskor a PR címe `<KÓD>-<n>/<t> · …` (a `work_integration_github_test.go` hamis írójával).
- A meglévő, kb. 220 `P-<szám>`-ot váró tesztsor: ahol a teszt projektes tervet hoz létre, a várt érték a projekt kódjára változik (a kódot a tesztben léptethető/rögzített `Random` adja, így determinisztikus); projekt nélküli tervnél marad `P-`.
- `internal/e2e/crosstenant_test.go`: új végpont nincs; ha mégis lesz, le kell fedni (10. szabály).

## Ellenőrzés és átadás

- Helyben csak célzott tesztek (a homelabon nincs `make ci`): az érintett csomagok `go test`-je, `go test ./internal/e2e -run '…'`, `make gen-check`, `make lint`; a teljes ellenőrzés a GitHub CI.
- Funkcióág (`feature/project-ref-key`), kis commitok, PR a `main`-re. Merge és élesítés csak Norbi kérésére; élesítéskor előbb a szerver, az őr nem változik.
