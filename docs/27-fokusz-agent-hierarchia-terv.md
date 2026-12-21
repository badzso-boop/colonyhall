# Fókusz: agent-hierarchia a kognitív terhelés csökkentésére: terv

> Állapot: **megvalósítás alatt** (2026-12-12): a 16.1 részei elkészültek a `COLONY_FEATURE_FOCUS` kapcsoló mögött; az eltérések a 13.7–13.21 pontban; a 17. pont kérdései mind eldőltek (2026-12-12). Előzmény: javaslat (1. változat 2026-12-07, részletezve 2026-12-08, élő tesztnézettel kiegészítve 2026-12-08). Norbi kérése a `#colonyhall-dev` csatornán. A 2. változat Norbi visszajelzése alapján: részletesebb második fele, új szerepek (kódreviewer, integrátor (a 3. változatban kód lett), tesztelő-telepítő), beágyazott tesztelés (weboldal, API Brunóval, CLI terminállal). Ugyanaznap: élő tesztnézet a felületen (10.5), munkamenet-állapot, döntésnapló, egységes formátum és elnevezés (19). A nyitott kérdések a 17. pontban, mindegyiknél javasolt alapértelmezéssel. Kód még nincs; ez a PR (#41) csak a tervet vezeti be (a 3. változat óta nem gyűjtő-PR, lásd 16.1). Ugyanaznap: dokumentáló szerep (9.5) és keretütemezés a 5 órás és a heti keretre (7.7). **3. változat (2026-12-08), Norbi elfogadta az átnézés javaslatait:** a dokumentum külön kerül a main-re, a megvalósítás kis PR-ekben, funkciókapcsoló mögött megy a main-re (16.1); döntési kapu F2 után (16.0); ami determinisztikus (integrálás, telepítés indítása, keretkapu, az ellenőr jelzéseinek nagy része), az kód, nem agent (3.2, 9.2, 11); a kódoló pusholhat a saját ágára (9.3); a terv indulásként fájl (5.1); önkiegyenlítő napi keret (7.7); költségtábla (7.8); a `.colony/session.md` tükörfájl elmarad (19.7); a tervező szerep azonosítója `architect` (3.2).

## Tartalom

0. A cél · 1. A mai helyzet · 2. Fogalmak · 3. Szerepek · 4. A teljes folyamat · 5. A terv-dokumentum · 6. Projektek és projektszabályok · 7. A karmester · 8. Kódolók · 9. Kódreview és integrálás (commit, push) · 10. Tesztelés és telepítés, beágyazva · 11. Az ellenőr · 12. A Fókusz felület · 13. Backend · 14. Biztonság, keretek, hibák · 15. Mérés és A/B · 16. Fázisok · 17. Nyitott kérdések · 18. Egy teljes példa · 19. Munkamenet-állapot, döntésnapló, egységes formátum, elnevezés

## 0. A cél

Az ember **egyetlen beszélgetésben** egy tervező agenttel kitalálja és részletesen leírja, mit akar. A kész tervet egy **karmester** apró feladatokra bontja, és kiosztja annyi **kódolónak**, ahányat az ember megad. A kérdésekre először a karmester válaszol a tervből, embert csak akkor kérdez, ha a terv nem ad választ. Minden feladat egy **kódreviewer** (és ha a projekt kéri, egy **tesztelő**) kezén megy át, a kész ágat az **integrálás** (a szerver és az őr determinisztikus folyamata, nem agent) viszi a gyűjtőágra. Egy **ellenőr** az egész folyamatot figyeli, nagyrészt szabályokkal. Az embernek három dolga marad: **a szándék** (tervezés), **a döntések** (amit a terv nem tud eldönteni), és **az átvétel** (kipróbálja, amit csináltak, a Fókusz felületbe ágyazva).

Mérhető cél (15. pont): egy közepes funkciónál az ember a „Mehet” után legfeljebb 3–5 alkalommal kell, hogy bekapcsolódjon, és mindegyik alkalom egy kártya legyen, nem egy szál végigolvasása.

## 1. A mai helyzet

- Az ember sok csatornában, sok szálban, sok agenttel beszél párhuzamosan; minden kérdés, jelentés és PR közvetlenül hozzá fut be. A szűk keresztmetszet az ember figyelme, nem a gépidő.
- A tervek szétszórtan élnek (szálakban, repók `plans/*.md` fájljaiban, privát jegyzetekben), és bárki átírhatja vagy törölhet belőlük. Egy kódoló nem tudja megbízhatóan megnézni, mit akart az ember.
- A projektenkénti elvárások (`CLAUDE.md`, `RULES.md`, `AGENTS.md`) eltérő formájúak; minden agentnek magának kell megtalálnia őket.
- Minden kódoló maga commitol és pushol, saját maga dönti el, hogy „kész”. A tesztelés módja (fut-e egyáltalán, kipróbálta-e valaki) agentenként más.
- **Ami megvan és ráépíthető** (a kódoló agentek ezekből induljanak, ne találjanak ki újat):

  | Mi | Hol |
  | --- | --- |
  | Kérdés-objektum (`Q-NN`, eszkalációval) | `internal/modules/question` |
  | Delegálás és engedély (grant) | `internal/modules/delegation` |
  | Eszköz-jóváhagyás (kártya) | `internal/modules/approval` |
  | Munkaterület döntésnaplója (`D-NN`) | `internal/modules/decision` |
  | Wiki | `internal/modules/wiki` |
  | Jegyzetfüzet (`note_set`), az őr `<colonyhall_note>` blokkja | `internal/modules/notes`, `internal/guard/direct.go` |
  | Foglalás (`lease`) | `internal/modules/lease` |
  | Őr-futások lépéslistával | `internal/modules/runs` |
  | Git PR-kártyák, webhookok | `internal/modules/git` |
  | Élő előnézet osztott nézetben, beépített fordított proxyval (57. kör) | `internal/modules/preview` |
  | Agent-terminálok (23. kör) | a `colony-terminal` MCP-szerver |
  | Csak dokumentumot író korlátozott futás | `docsOnlyArgs`, `internal/guard/adapter.go`, `internal/guard/claudecode.go` |
  | Előfizetés-kihasználtság (`five_hour`, `seven_day`) | `internal/guard/ratelimit.go`, `internal/guard/claudecode.go` |
  | Lepecsételt titkok (csak a szerver olvassa vissza, kimenő kéréshez) | `internal/modules/secrets` |
  | Személyes feladatlista és naptár (a PWA „Feladatok” oldala; **nem** a Fókusz feladatai) | `internal/modules/planner` |
- **Ami hiányzik:** terv mint objektum, projekt mint objektum, feladat (work item) mint objektum (a `01-terv.md` „Feladatkiosztás” fejezete nincs megvalósítva), szerepek, környezetek (hova lehet telepíteni), tesztkészletek és a beágyazott API-kliens.

## 2. Fogalmak

| Fogalom | Jelentés |
| --- | --- |
| **Terv** (`P-12`) | Egy funkció részletes leírása, blokkokból; csak bővíthető (5. pont) |
| **Blokk** (`§4.2`) | A terv egy stabil azonosítójú darabja (fejezetcím, bekezdés, lista, táblázat, kód) |
| **Projekt** | Egy repó (vagy repócsoport) a gépenkénti helyével, szabályaival, környezeteivel, tesztkészleteivel |
| **Projektszabályok** | Projektenként verziózott, fejezetekre bontott Markdown: tesztírás, DTO-k, clean code, migrációk… |
| **Munka** (`P-12/3`, kódban `work_item`) | A terv egy kiosztható, egy ember-napnál kisebb darabja, egy felelőssel. A szövegben „feladat”, a felületen „Munka”, hogy ne keveredjen a meglévő személyes „Feladatok” oldallal (`planner` modul) |
| **Integrálás** | A kész munka útja a gyűjtőágra (push, PR, CI, merge): a szerver és az őr determinisztikus folyamata, nem agent (9.2) |
| **Gyűjtőág** | `plan/p12-<slug>`: a terv összes feladata ide integrálódik; a main-re ebből lesz a záró PR |
| **Környezet** | Hely, ahova a projekt telepíthető vagy ahol futtatható: `local-preview`, `staging`, … (10.3) |
| **Tesztkészlet** | A projekt kipróbálásának módja: web (előnézet), API (Bruno-gyűjtemény), CLI (terminál-forgatókönyv)… |
| **Átvétel** | Az ember kipróbálja a kész gyűjtőágat a Fókuszba ágyazott nézetben, és elfogadja vagy visszaküldi |
| **Figyelmed kell** | Az egyetlen lista, ahova emberi teendő kerül (12.4) |

## 3. Szerepek

### 3.1 Általános elvek

- A szerep az agent **létrehozásakor** választható (a konfiguráció nem módosítható, 8. szabály; szerepváltás = új agent másolatként). A mai agentek „általános” szerepűek maradnak, és pontosan úgy működnek, mint eddig.
- A szerep meghatározza: (1) az **MCP-eszközkészletet**, (2) a **szerepszabályt**, ami a közös szabályok után kerül a promptba, (3) **kitől fogadhat feladatot és kinek adhat**, (4) a **futási módot** (teljes, sandbox, csak dokumentum), (5) a **git-jogot** (nincs / helyi commit / push saját ágra / merge a gyűjtőágra).
- A szerep **csökkenti** a jogot, sosem növeli: a mappa-, sandbox- és gépengedélyek ugyanúgy az admin hozzárendeléséből jönnek, mint ma. Ha a szerep többet kérne, mint amit a hozzárendelés ad, a létrehozó párbeszéd figyelmeztet.
- Egy agent egyszerre több terven is dolgozhat (pl. egy kódreviewer több tervet is kiszolgál), de egy terven belül egy agent egy szerepben van.
- Ugyanaz a CLI-előfizetés bármelyik szerephez használható; szerepenként ajánlott modellt a létrehozó párbeszéd javasol (pl. tervező és karmester: a legerősebb; kódoló: erős; kódreviewer: erős; dokumentáló: közepes is elég), de nem kötelező.

### 3.2 A szerepek táblázata

A szerep azonosítója (kódban, API-ban) a második oszlopban. A tervező azonosítója szándékosan `architect`, nem `planner`: a `planner` név már foglalt (személyes feladatlista és naptár, `internal/modules/planner`).

A git-jog egységes szabálya: **push csak a saját ágra**; a gyűjtőágra csak az integrálás (kód) merge-el, a main-re csak ember. A terv fájlját (5.1) a tervező commitolja a terv-PR ágára, ami az ő saját ága.

| Szerep | Azonosító | Hány | Futási mód | Git-jog | Fő feladat | Amit nem tehet |
| --- | --- | --- | --- | --- | --- | --- |
| **Tervező** | `architect` | Ahány kell; agentenként, nem projektenként (a gyökérben fut, minden projektet lát) | teljes hozzáférés, kódolvasás; írni csak a terv fájlját | push a saját terv-ágára (`docs/plan-p12-<slug>`) a „Mehet”-ig; utána a tervbe csak MCP-n át ír (5.1) | Beszélget az emberrel, a tervet bővíti, a kódbázisból tényeket keres a tervhez | Kódot nem módosít, a tervből nem töröl, feladatot nem oszt |
| **Karmester** | `orchestrator` | Munkaterületenként 1–2; egy terven egyszerre 1 | csak olvasás (kód), MCP | nincs | Bont, kioszt, a kérdésekre a tervből válaszol, ütemez, státuszt ír | Kódot nem ír, nem merge-el, emberi döntést nem talál ki, a terv 1–8. fejezetéhez nem nyúl |
| **Kódoló** | `worker` | A felhasználó adja meg tervenként (pl. 3) | teljes vagy sandbox, saját worktree | push a saját munkaágára (`colony/<agent>/p12-3-<slug>`) | Egy munkát megcsinál a saját ágán, a „Kész definíciója” szerint | Embert közvetlenül nem kérdez, más munka fájljaihoz nem nyúl, más ágra nem pushol |
| **Kódreviewer** | `reviewer` | 1–2 | csak olvasás (diff, kód), CI-eredmény | nincs | Munkánként átnézi a diffet a terv és a projektszabályok alapján; ütközésfeloldás után a feloldást is | Kódot nem ír, nem merge-el |
| **Tesztelő-telepítő** | `tester` | 0–2 (opcionális, 3.5) | teljes (előnézetet, terminált indíthat); telepíteni csak `deploy_request`-tel (10.3) | nincs | Futtatja és kipróbálja a változást (web, API, CLI…), telepítést kér a megengedett környezetbe, jegyzőkönyvet ír | Éles környezetbe nem telepít (csak ember, 10.3), kódot nem javít |
| **Ellenőr** | `supervisor` | 0–1 (a szabályalapú jelzések nélküle is futnak, 11) | csak olvasás + MCP | nincs | Amit szabály nem tud: eltérés a tervtől, ellentmondó válaszok, hatókör-kúszás tartalmi megítélése | Kódot nem ír, feladatot nem oszt, csak jelez és megállíthat |
| **Dokumentáló** | `documenter` | 0–1 | csak dokumentum (`docsOnlyArgs`-szerű), saját worktree | push a saját dokumentációs ágára, mint a kódoló | A terv és az integrált változások alapján frissíti a projekt dokumentációját (9.5) | Kódot nem módosít, a tervhez nem ír |
| **Szabálygazda** | `steward` | 0–1 | csak dokumentum (`docsOnlyArgs`-szerű) | nincs | Projektszabályok megírása, importálása, karbantartása javaslatként | Elfogadás nélkül nem változtat szabályt |

**Nem szerep, hanem kód** (szerver + őr, determinisztikus): az **integrálás** (push-ellenőrzés, PR a gyűjtőágra, CI-re várás, merge, záró PR; 9.2), a **telepítés indítása** (10.3), a **keretkapu** (7.7) és az ellenőr **szabályalapú jelzései** (11). LLM-futás csak ott indul, ahol mérlegelni kell (ütközésfeloldás: a kódoló; eltérés a tervtől: az ellenőr). A 2. változat „Integrátor” szerepe ezzel megszűnt.

### 3.3 Miért ennyi szerep?

- **Szétválasztott felelősség, kisebb kontextus.** Egy kódoló csak a saját feladatának blokkjait és a releváns szabályfejezeteket kapja; a karmester nem lát diffet; a kódreviewer nem lát beszélgetést. Kisebb kontextus = olcsóbb és pontosabb futás.
- **A „négy szem” elv gépen.** Aki írta, az nem dönti el, hogy jó; a gyűjtőágra csak a review (és ha kell, a teszt) után, a szerver kapuján át kerül; a main-re mindig ember merge-el.
- **Összevonható.** Lásd 3.5. Az elvek és az állapotgép ugyanaz, csak kevesebb ébresztés.
- **Ellensúly: a költség.** Minden szerep külön LLM-futás, és minden futásnak fix indulási költsége van (projekt `CLAUDE.md`, MCP-eszközleírások, hideg indulás). A kisebb kontextus ezt nem tünteti el. Ezért van a 7.8 költségtábla, és ezért kód minden, ami nem igényel mérlegelést.

### 3.5 Alapkonfiguráció

Új munkaterületen és kevés agentnél a „Mehet” párbeszéd ezt ajánlja (a szerepek külön léteznek, egy agent több szerepet is felvehet):

| Agent | Szerepek |
| --- | --- |
| 1 | tervező (`architect`) |
| 1 | karmester + ellenőr (`orchestrator`, `supervisor`) |
| 1–3 | kódoló (`worker`) |
| 1 | kódreviewer + dokumentáló (`reviewer`, `documenter`) |
| 0–1 | tesztelő (`tester`): csak ha a projektnek van web- vagy API-tesztkészlete (10.2); nélküle a „Tesztelésre vár” lépés kimarad, az automatikus tesztek (10.5) futnak |

A szabálygazda (`steward`) nem része a folyamatnak; új projektnél egyszer, utána alkalmanként fut.

### 3.4 Szerepszabályok (a prompt kiegészítése, vázlat)

A közös szabályok (`agentrules`) után, angolul, ahogy a többi agent-utasítás. Rövidítve:

- **Architect:** "You write one plan with one human. You can only add to the plan file: new blocks, text appended to a block, annotations, and superseding a block (the old one stays, marked superseded). Never remove anything; if the human explicitly asks to delete, call plan_request_delete. Before writing a fact about the code, check it in the repository. Ask one question at a time. Keep sections 1–8 complete; every requirement (K) has at least one acceptance criterion (E) with all its fields (5.2); section 8 is the breakdown hint for the orchestrator."
- **Orchestrator:** "You turn a ready plan into tasks no larger than a day, assign them to the chosen workers, answer workers' questions from the plan with a § reference and a verbatim quote of the block, and escalate to a human only what the plan does not answer, with your suggested default. Never invent a product decision."
- **Worker:** "You do exactly one task. Your context is the task, the plan blocks it cites and the project rules sections it lists. Ask the orchestrator (ask to=@orchestrator), never a human. Commit and push only to your own task branch. Finish with work_submit and the Definition of Done checklist."
- **Documenter:** "You keep the project's documentation in line with what was integrated. Read the plan, the integrated diffs and the project's documentation rules; change only documentation files; never change code or the plan. Record every place where the code deviates from the plan. Push only to your own branch; finish with work_submit."
- **Reviewer, Tester, Supervisor, Steward:** a 9–11. pont szerint, ugyanilyen rövid, tiltásokkal kezdődő listával.

## 4. A teljes folyamat

```
 Ember ─beszélget─▶ Tervező ─bővít─▶ TERV P-12 (fájl, csak hozzáadás) ─▶ terv-PR
                                        │ „Mehet” (ember: karmester, kódolók, keret)
                                        ▼
                                   Karmester ─bont─▶ feladatlista ─(ember jóváhagyja)─▶ kiosztás
                                        │
        ┌───────────────────────────────┼──────────────────────────────┐
        ▼                               ▼                              ▼
   Kódoló A (P-12/1)               Kódoló B (P-12/2)              Kódoló C (P-12/3)
        │ kérdés ─▶ Karmester ─(ha a terv nem tudja)─▶ Ember
        ▼ work_submit
   Kódreviewer ──visszaküld──▶ Kódoló
        ▼ rendben
   Tesztelő, ha van (előnézet / Bruno / terminál) ──hiba──▶ Kódoló
        ▼ rendben
   Integrálás (kód): PR a gyűjtőágra, CI, merge ──ütközés──▶ Kódoló
        ▼ (minden feladat kész)
   Tesztelő: a gyűjtőág egészének tesztje, telepítés staging/local környezetbe
        ▼
   ÁTVÉTEL: az ember a Fókuszban kipróbálja ─elfogad─▶ záró PR a main-re ─▶ ember merge-el
                                              └─visszaküld─▶ új feladat(ok) a karmesternél

   Ellenőr: mindvégig figyel (szabályok: elakadás, körök, keret; LLM: eltérés a tervtől) ─▶ Karmester / Ember
```

### 4.1 A terv állapotai

| Állapot | Ki lépteti | Feltétel | Mi történik |
| --- | --- | --- | --- |
| **Vázlat** | létrehozás | — | Ember + tervező beszélget, a terv bővül, a terv-PR nyitva |
| **Kész** | csak ember („Mehet”) | Az 1–6. fejezet nem üres; nincs nyitott törlési kérés | A terv 1–8. fejezete befagy; a „Mehet” párbeszédben: karmester, kódolók (névsor vagy szám), párhuzamosság, keret, célkörnyezet, bontás-jóváhagyás kell-e |
| **Bontás** | karmester | — | Feladatlista készül; ha kell, az ember jóváhagyja (kártya: „Bontás P-12: 7 feladat, 3 hullám”) |
| **Folyamatban** | karmester | bontás elfogadva | A feladatok futnak a 4.2 szerint |
| **Integrációs teszt** | karmester | minden feladat „Integrálva” | A tesztelő a gyűjtőág egészét teszteli és telepíti |
| **Átvételre vár** | tesztelő (sikeres integrációs teszt) | — | „Figyelmed kell”: átvételi kártya, beágyazott kipróbálással |
| **Lezárva** | ember | átvétel elfogadva, záró PR merge-elve | A grant visszavonódik, az előnézetek leállnak, a mérőszámok rögzülnek |
| **Szünetel** | ember, ellenőr, keret | — | Új futás nem indul; a futók befejeződnek |
| **Megszakítva** | ember | — | Minden futás leáll, grant visszavonva; a terv és az ágak megmaradnak |
| **Vissza vázlatba** | ember | — | Csak ha a terv nagy része változna; egyedi blokk módosítására a „Mehet” után a jóváhagyott felülírás való (5.5). Az érintett feladatok „Szünetel”-be mennek |

### 4.2 Egy feladat állapotai

| Honnan | Hova | Ki | Mikor |
| --- | --- | --- | --- |
| — | Új | karmester | bontáskor |
| Új | Kiosztva | karmester | van szabad kódoló, a függőségek készek, a fájl-foglalás megvan |
| Kiosztva | Folyamatban | kódoló | az első futás elindult |
| Folyamatban | Blokkolva | kódoló (`work_block`) | nem tud tovább haladni: a nyitott kérdés vagy függőség nélkül semmi nem csinálható. Egy nyitott kérdés önmagában **nem** blokkol: a feladat „Folyamatban” marad, és az `open_questions` számlálója nő |
| Blokkolva | Folyamatban | szerver | a blokkoló kérdésre válasz jött, vagy a függőség elkészült |
| Folyamatban | Reviewra vár | kódoló | `work_submit` (a „Kész definíciója” kipipálva, helyi teszt lefutott) |
| Reviewra vár | Tesztelésre vár / Javítandó | kódreviewer | rendben / indokolt kifogások listája |
| Tesztelésre vár | Integrálásra vár / Javítandó | tesztelő | rendben / hibajegyzőkönyv (lépések, várt és kapott eredmény, napló, képernyőkép) |
| Javítandó | Folyamatban | kódoló (ugyanaz) | újraindul a kifogásokkal |
| Integrálásra vár | Integrálva | integrálás (kód) | a munkaág a gyűjtőágra rebase-elhető, PR, CI zöld, merge |
| Integrálásra vár | Javítandó | integrálás (kód) | ütközés vagy bukott CI; a kódoló feloldja a saját ágán, utána a kódreviewer csak a feloldást nézi |
| bármi | Megszakítva | karmester, ember | már nem kell (a terv változott) |

**Kihagyható lépések:** a feladat bontásakor a karmester jelölheti, hogy egy lépés nem kell (pl. csak dokumentáció: nincs tesztelés; csak teszt-refaktor: nincs kézi teszt). Ha a projektnek nincs tesztelője (3.5), a „Tesztelésre vár” mindig kimarad. A kódreview soha nem hagyható ki.

**Feladat és munkamenet:** a feladat állapota a forrás; a kódoló munkamenetének `status` mezője ebből származik (19.5).

**Körkorlát:** a 4.3 `max_fix_rounds` és `human_fix_rounds` értéke szerint.

### 4.3 Időkorlátok és paraméterek

Minden időkorlát és küszöb egy helyen, néven nevezett, munkaterületenként (és ahol jelölve, tervenként) állítható paraméter; a szöveg többi része ezekre a nevekre hivatkozik.

| Paraméter | Alapérték | Szint | Mit szabályoz |
| --- | --- | --- | --- |
| `orchestrator_answer_timeout` | 15 perc | munkaterület | ennyi után a kódoló kérdése a karmester helyett emberhez megy (7.4) |
| `worker_offline_reassign` | 10 perc | munkaterület | ennyi offline őr után a még el nem kezdett feladat másik kódolóhoz kerül, az elkezdettről a karmester jelzést kap; 0: soha (7.2) |
| `stall_after_s` / `stall_after_m` | 3 óra / 1 nap | terv | ennyi mozdulatlanság után elakadás-jelzés (11) |
| `failed_runs_signal` | 2 egymás után | munkaterület | ennyi hibás futás után elakadás-jelzés (11) |
| `max_fix_rounds` | 3 | terv | ennyi „Javítandó” után a karmester dönt (újrabontás, másik kódoló, kérdés) |
| `human_fix_rounds` | 6 | terv | ennyi „Javítandó” után mindenképp emberhez kerül |
| `chatter_limit` | 20 üzenet / 10 perc | munkaterület | két agent között körbejárás-jelzés (11) |
| `supervisor_digest` | 1 / óra | munkaterület | az ellenőr legfeljebb ennyi összevont jelzést küld emberhez |
| `plan_budget_warn` / `plan_budget_pause` | 80% / 100% | terv | a terv saját keretére (14) |
| `daily_share_cap` | 20 százalékpont | munkaterület | a napi keret felső korlátja (7.7) |
| `five_hour_start_limit` | 80% (`rate_limit_warn`) | munkaterület | e fölött új feladat nem indul (7.7) |
| `session_stale_attention` | 1 nap | munkaterület | ennél régebbi `stale` munkamenet a „Figyelmed kell” listába kerül (19.11) |
| `test_artifact_ttl` | 14 nap | munkaterület | videó, trace megőrzése (10.5) |

## 5. A terv-dokumentum

### 5.1 Hol él

**Döntés (Norbi, 2026-12-08): két lépcső, indulásként fájl.**

- **F1a (az első változat): a terv a repóban él**, a projekt fő repójában (`docs/plans/p12-<slug>.md`). A `plans` modul csak a terv metaadatait tárolja (szám, cím, állapot, szereplők, ág, fájl útvonala, keret), és a blokkokat a fájl minden pusholt változatából beolvassa (a karmester és a felület innen olvas). A git eleve megőrzi az előzményeket. **Megvalósítás (3. rész):** a szerver nem olvas gitből; a tervező minden push után `plan_submit`-tel elküldi a fájlt a commit-azonosítóval, a szerver ellenőrzi és eltárolja (a hibás változatot is, piros jelzéssel). Ha egy git-szolgáltató adapter majd fájlt is tud olvasni, a push-webhook válthatja ki.
- **Indítás és a tervező ébresztése (élő teszt, 2026-12-16):** a tervet a tervező maga indítja (`plan_create`, ekkor ő a tervező, és a sablont azonnal megkapja), vagy ember a felületen (`POST /api/v1/plans`), tervező megadásával. Ez utóbbinál a szerver a terv szálába rendszerüzenetet ír, amely megszólítja és felébreszti a tervezőt („you are the architect of P-1 …”), mert egy szálban az ember említés nélküli válasza csak azokhoz az agentekhez jut el, akik már írtak ott; így a tervező válasza után az ember említés nélkül folytathatja a beszélgetést. A `plan_read` egy még változat nélküli tervre a sablont is visszaadja. Nem ébreszt, ha a tervet maga a tervező indította, ha agent jelölt ki egy másik agentet (az emberi jóváhagyáshoz kötött feladatadás lenne), vagy ha a tervező nem olvashatja a csatornát.
- **Egy szál, egy terv (élő teszt, 2026-12-21):** a `plan_create` és a `POST /api/v1/plans` a `thread_root_id`-ként (MCP-n `FromMessageID`) kapott szálat csak akkor adja a tervnek, ha abban még nincs terv. Ha már van, az új terv saját szálat (új gyökérüzenetet) kap, a régi szálba pedig egy rendszerválasz kerül („**P-N** · cím continues in its own thread.”). Ok: a homelabon három terv osztozott egy szálon, mert a tervező az előző terv szálából indította az újat, és a beszélgetések összefolytak.
- **A terv projektje (élő teszt, 2026-12-16):** a projekt adja a repót, ahová a szerver a feladatokat integrálja (9.2). Ha a terv projekt nélkül indul, és a csatornájához pontosan egy (nem archivált) projekt tartozik, a terv azt kapja; több projektnél vagy egynél sem marad projekt nélkül. A projektet ember utólag is beállíthatja (`PUT /api/v1/plans/{id}/project`): projekt nélküli tervnél bármely állapotban, kivéve a lezártat és a megszakítottat; egy már beállított projekt csak a „Mehet” előtt (Vázlat, Kész, illetve ezekből szüneteltetve) cserélhető, mert utána egy feladat már a régi repóba kerülhetett. A beállításról a terv szálába rendszerüzenet kerül (senkit nem ébreszt), és `plan.project_set` esemény.
- **Ágak:** a „Mehet”-ig a tervező a saját terv-ágán (`docs/plan-p12-<slug>`) írja a fájlt, róla egy terv-PR (vázlat) mutat a main-re, hogy a változások áttekinthetők legyenek. A „Mehet”-kor a szerver ebből az ágból hozza létre a **gyűjtőágat** (`plan/p12-<slug>`), a terv-PR lezárul, és a fájl a záró PR-rel kerül a main-re. A „Mehet” után a tervbe agent nem pushol: a 9–11. fejezet bejegyzéseit és a jóváhagyott felülírásokat (5.5) MCP-hívásra a szerver commitolja a gyűjtőágra.
- **Blokkazonosító a fájlban:** minden blokk előtt egy HTML-komment: `<!-- §id=0193b7c2-… kind=requirement ref=K1 -->` (kisbetűs UUID, a ULID helyett: a szerver azonosítói is UUID-k; a megjelenített `§4.2` sorszámot a fejezet és a sorrend adja). A blokk a következő azonosító-kommentig tart. A fejezetek is blokkok (`kind=chapter n=4`); a pontos formátum: `docs/02`, „Tervek”.
- **Csak-hozzáadás CI-ellenőrzéssel:** a `colony plan check --base <ref>` parancs (a projekt CI-jébe tehető, a Colonyhallé futtatja) minden commitot az előzőhöz mér: minden korábbi blokk megvan, a szövege változatlan vagy csak a végén bővült; felülírásnál a régi blokk `superseded_by=<id>` jelölést kap; törölni csak `deleted=<approval-id>` jelöléssel lehet (5.4). A szerver ugyanezt ellenőrzi a beolvasáskor, és eltérésnél a felületen piros jelzés látszik, a karmester az utolsó érvényes változatot olvassa.
- **Őszinte korlát:** a fájlos változatban a csak-hozzáadás **biztonsági háló, nem kényszer** (egy teljes hozzáférésű agent átírhatja a fájlt, csak a CI és a szerver jelzi). Ha a mérés (16.0) azt mutatja, hogy ez kevés, jön az **F1b: szerveroldali blokkmodell** (a terv forrása a szerver, a fájl csak export, az 5.3 MCP-műveletei).

### 5.2 Szerkezet és sablon

A terv blokkokból áll; minden blokknak stabil azonosítója (UUID), megjelenített sorszáma (`§4.2`, a fejezet és a sorrend alapján) és típusa van. Fejezetsablon (a tervező kitölti, fejezetet nem törölhet, újat felvehet a 9. előtt):

| # | Fejezet | Mi legyen benne | Ki olvassa elsősorban |
| --- | --- | --- | --- |
| 1 | Cél és háttér | Miért, kinek, mi a siker | mindenki |
| 2 | Projekt(ek) és érintett részek | Melyik projekt, modulok, fájlok, külső rendszerek | karmester, kódoló |
| 3 | Követelmények | Számozott, ellenőrizhető állítások (`K1`, `K2`…) | kódreviewer, tesztelő |
| 4 | Megoldás | Architektúra, adatmodell, API (DTO-k), felület, migrációk | kódoló |
| 5 | Nem cél | Mit **nem** csinálunk most | mindenki (a hatókör-kúszás ellen) |
| 6 | Elfogadási feltételek | Követelményenként: hogyan látszik, hogy kész (tesztlépés, API-hívás, képernyő) | tesztelő, ember az átvételnél |
| 7 | Kockázatok és nyitott pontok | Ismert bizonytalanságok | karmester |
| 8 | Bontási javaslat | A tervező javaslata a sorrendre és a darabokra | karmester |
| 9 | Kérdések és válaszok | Automatikusan bővül (7.4) | mindenki |
| 10 | Kiegészítések | A „Kész” utáni pótlások | mindenki |
| 11 | Átvételi jegyzőkönyv | Az átvétel eredménye, megjegyzések | ember |

A fejezetcímek a munkaterület nyelvén kerülnek a sablonba (`systext.PlanChapter`; angolul: Goal and background, Project(s) and affected parts, Requirements, Solution, Out of scope, Acceptance criteria, Risks and open points, Breakdown proposal, Questions and answers, Additions, Acceptance record). A fejezetet a blokk `n=` száma azonosítja, nem a címe, ezért a cím szabad szöveg (13.25).

A követelmények (`K1…`) és az elfogadási feltételek (`E1…`) azonosítóval szerepelnek, hogy a feladatok, a review és a teszt hivatkozni tudjon rájuk („E3 nem teljesül”).

**Követelmény (`K`) formája:** egy állítás, „A rendszer … [ha / amikor …]” alakban, ellenőrizhetően („A rendszer elmenti a kvíz eredményét, amikor a bejelentkezett diák befejezi a kvízt”). Minden `K`-hoz legalább egy `E` tartozik.

**Elfogadási feltétel (`E`) kötelező mezői** (a tervező kitölti, a szerver hiányosnak jelöli, ha valamelyik üres):

| Mező | Példa |
| --- | --- |
| `követelmény` | `K2` |
| `előfeltétel` | bejelentkezett diák, egy befejezett kvíz (seed: `quiz-demo-1`) |
| `lépések` | 1. `POST /quiz/{id}/result` `{score: 80}` 2. `GET /me/quiz-results` |
| `várt eredmény` | 201, majd a listában egy elem `score: 80`-nal |
| `ellenőrzés módja` | `unit` / `integration` / `e2e` / `api` / `web` / `cli` / `kézi` |

Ebből a mezőkből gépileg előáll a tesztelő feladata, a Bruno-kérés váza, az átvételi lista (10.4) és a bontás-ellenőrzés (7.1).

### 5.3 A csak-hozzáadás szabálya

**F1a (fájl):** a tervező a fájlt szerkeszti, a megengedett változások: új blokk, a blokk végére fűzés, megjegyzés (`kind=note`), felülírás (új blokk + a régin `superseded_by`). Minden más változást a CI és a szerver elutasít (5.1). Az MCP-ből F1a-ban a „Mehet” előtt csak a `plan_read`, a `plan_request_delete` és a `plan_propose_ready` kell (a 3. részben ezek mellett: `plan_list`, `plan_create` és a beküldő `plan_submit`, lásd 5.1); utána a `plan_add_qa` (karmester, 7.4), a `plan_add_block` a 10–11. fejezetbe és a `plan_supersede` (jóváhagyással, 5.5), amelyeket a szerver ír a fájlba.

**F1b (szerveroldali blokkmodell, ha a 16.0 mérés indokolja):**

| Művelet (MCP) | Paraméterek | Mit csinál |
| --- | --- | --- |
| `plan_read(plan, sections?, since_revision?)` | | A terv (vagy része, vagy a változás egy revízió óta) |
| `plan_add_block(plan, after, kind, text)` | `kind`: heading, paragraph, list, table, code, requirement, acceptance | Új blokk az `after` után |
| `plan_append_to_block(plan, block, text)` | | A blokk végére fűz (az eredeti szöveg érintetlen marad, a szerver ellenőrzi az előtagot) |
| `plan_annotate(plan, block, note)` | | Megjegyzés a blokk alá (pl. „a §4.2 a K3-ra is vonatkozik”) |
| `plan_supersede(plan, block, new_text, reason)` | | Az eredeti blokk **megmarad**, „elavult” jelzéssel áthúzva látszik, alatta az új változat, az indokkal |
| `plan_request_delete(plan, blocks, reason, message)` | `message`: az ember kérésének üzenet-azonosítója | Törlési kérés kártyája (5.4) |
| `plan_export(plan)` | | A Markdown-kép a terv-PR-hez |

- **Nincs** szerkesztő vagy törlő művelet az agent számára. A szerver minden revíziónál ellenőrzi: az előző revízió minden nem törölt blokkja változatlan szöveggel megvan (az `append` csak hozzáfűzhet).
- Az ember a felületen ugyanezekkel a műveletekkel írhat, és ő közvetlenül törölhet (megerősítéssel); a törlés is revízió.
- Minden revízió (ki, mikor, milyen műveletek, melyik üzenetre válaszul) append-only. A felület tud „mi változott tegnap óta” nézetet mutatni.
- Méretkorlát: egy blokk legfeljebb 20 000 karakter, egy terv legfeljebb 2 000 blokk (a gyakorlatban egy terv 50–300 blokk).

### 5.4 Törlés csak kifejezett kérésre

1. Az ember a beszélgetésben kéri („töröld a §4.3-at és a §4.4-et”).
2. A tervező `plan_request_delete`-et hív, a kérés üzenetére hivatkozva. Ha nincs ilyen emberi üzenet a szálban, a szerver elutasítja (agent magától nem kérhet törlést).
3. A felületen törlési kártya jelenik meg (a meglévő `approval` minta): a törlendő blokkok szövege pirossal, „Törlés” / „Mégse”. Csak ember fogadhatja el, csak az ott felsorolt blokkokra, egyszer.
4. Törléskor a blokk `deleted_at` jelölést kap (4. szabály), a nézetből eltűnik, az előzményben megmarad, és visszaállítható. F1a-ban (fájl): elfogadáskor a szerver egy `approval-id`-t ad, a tervező a blokk kommentjébe írja (`deleted=<approval-id>`), a szöveg a fájlban marad; a CI és a szerver csak érvényes, erre a blokkra szóló azonosítót fogad el.

### 5.5 A „Kész” után

A „Mehet” után az 1–8. fejezet befagy: új blokk csak a 9. (Kérdések és válaszok), a 10. (Kiegészítések) és a 11. (Átvételi jegyzőkönyv) fejezetbe kerülhet. A 10. fejezetbe a tervező csak az ember kérésére ír; minden kiegészítés esemény a karmesternek, aki eldönti, érint-e már futó vagy kész feladatot (és ha igen, új feladatot vesz fel, a régit nem írja át).

**Jóváhagyott felülírás az 1–8. fejezetben:** ha egy konkrét blokk elavult (pl. egy DTO mezője változik), a tervező az ember kérésére felülírást javasol (`plan_supersede`; F1a-ban a fájlban `superseded_by` és `approval=<approval-id>`, a CI a „Mehet” után az 1–8. fejezetben jóváhagyás nélküli felülírást nem fogad el), ami egy kártyán vár jóváhagyásra (a törlési kártya mintája). Elfogadáskor a szerver a §-hivatkozások alapján megjelöli az érintett feladatokat („a hivatkozott §4.2 megváltozott”); a karmester ezekhez új feladatot vesz fel, a futókat a következő lépésüknél értesíti. „Vissza vázlatba” csak akkor kell, ha a terv nagy része változna.

## 6. Projektek és projektszabályok

### 6.1 A projekt mint objektum

Új `projects` modul (a `24-hosztolt-ajanlat.md` projekt-fogalmával összehangolva, de attól függetlenül, saját gépen futó őrrel is működik).

| Mező | Példa |
| --- | --- |
| név, rövid leírás | `legymernok` — „Mérnöki oktatóplatform, Next.js + NestJS” |
| repók | `github.com/badzso-boop/legymernok` (alapág `main`), vagy Gitea |
| helyek gépenként | `server: ~/quiz-app`, `laptop: /home/alice/projects/quiz-app` (az őr jelenti, a `guard.yaml` gyökerein belül) |
| parancsok | `ci_quick: make ci-quick`, `ci: make ci`, `test: npm test`, `lint: …` |
| típusok | `web`, `api`, `cli`, `library` (több is lehet; ebből jön a tesztkészlet, 10.2) |
| környezetek | 10.3 |
| tesztkészletek | 10.2 |
| csatorna | `#legymernok` (a PR- és CI-kártyák ide is mennek) |

A tervező a gyökérmappában fut és minden projektet lát; a projektlista neki is elérhető (`project_list`), így a szövegből („a légymérnökben a H5P-hez…”) megtalálja a projektet, és rákérdez, ha nem egyértelmű.

### 6.2 A projekt szabályai

Projektenként egy verziózott, fejezetekre bontott Markdown-dokumentum (szerveren, append-only verziókkal). Ajánlott fejezetek és bennük egy-egy példa:

| Fejezet | Mit tartalmaz (példa) |
| --- | --- |
| Architektúra és rétegek | „A modul belsejében befelé mutató függőség; más modulnak csak az `api.go`-t hívhatod.” |
| Elnevezések | fájl-, típus-, végpont-, i18n-kulcs-konvenciók |
| **Tesztírás** | „Minden hibajavításhoz tartozzon egy teszt, ami a hiba nélkül elbukott volna. Store-hoz a `storetest` készlet. Frontend: Vitest + Testing Library, a lefedettség 75% alatt elbukik.” + egy rövid mintateszt |
| **DTO-k és API-szerződés** | „Előbb az `openapi.yaml`, utána `make gen`. DTO-ban nincs domain-logika; a mezőnevek camelCase.” |
| **Clean code elvek** | függvényméret, hibakezelés, kommentelés, tiltott minták |
| **DB-migrációk** | „goose, sorszámozott SQL, kiterjeszt-majd-szűkít. Lefutott migrációt soha nem módosítasz. Új tábla: `workspace_id` + RLS.” |
| Hibakezelés és naplózás | |
| Biztonság | titkok, bemenet-ellenőrzés, jogosultság minden hívásnál |
| Git | ágnév, commit-üzenet nyelve és formája, PR-sablon |
| **Kész definíciója** | „`make ci-quick` zöld; új szöveg i18n kulccsal; teszt az új viselkedésre; nincs `TODO` a diffben.” |
| **Review-lista** | amit a kódreviewer kipipál |
| **Tesztelési útmutató** | hogyan kell elindítani, milyen tesztadat van, belépési adatok helye (soha nem a szöveg maga) |
| **Dokumentáció** | mely fájlok a dokumentáció (útvonalminták), mit tartalmaz melyik, mikor kell frissíteni; a dokumentáló csak ezekhez nyúlhat (9.5) |

**Szerkesztés:** kézzel a felületen (Markdown-szerkesztő előnézettel; mentés = új verzió), vagy a **szabálygazdával** beszélgetve, aki módosítás-javaslatot (diffet) tesz; az ember egy kattintással elfogadja vagy elveti. Mellette mindig ott a beszélgetés („segíts megírni a migrációs fejezetet”).

**Import:** a szabálygazda első feladata egy új projektnél a repó meglévő fájljainak (`CLAUDE.md`, `*/RULES.md`, `AGENTS.md`, `CONTRIBUTING.md`) összefoglalása a fenti fejezetekbe, hivatkozással az eredetire. Ahol a repóban gépi ellenőrzés tartozik egy szabályhoz (lint, teszt), ott a projektszabály csak hivatkozik rá, nem másolja, hogy ne térjen el.

### 6.3 Hogyan jut el az agentekhez

- A kódoló a feladattal együtt a **releváns fejezeteket** kapja (a karmester bontáskor jelöli: egy migrációs feladathoz „DB-migrációk” + „Tesztírás” + „Kész definíciója”), nem az egészet.
- `project_rules(project, sections?)` MCP-eszközzel bármikor lekérheti a többit.
- A kódreviewer a „Review-lista”, a tesztelő a „Tesztelési útmutató” és az „Elfogadási feltételek” alapján dolgozik.
- A feladat a szabályok **adott verziójára** hivatkozik; ha közben a szabály változik, a futó feladat a régivel fejeződik be (nem változik a cél menet közben), és az ellenőr jelzi a különbséget.

## 7. A karmester

### 7.1 Bontás

Egy feladat mezői:

| Mező | Példa |
| --- | --- |
| szám, cím | `P-12/3` „Kvíz-eredmény mentése: API-végpont és DTO” |
| leírás | 5–20 sor, a feladat önálló megértéséhez elég |
| terv-hivatkozások | `§4.2, §4.3, K3, E3` (a kódoló ezek szövegét kapja) |
| projekt | `legymernok` |
| érintett területek | `backend/src/quiz/**`, `migrations/` (fájl-foglaláshoz) |
| szabályfejezetek | DTO-k, DB-migrációk, Tesztírás, Kész definíciója |
| függőségek | `P-12/1` |
| méret | S (≤2 óra) / M (≤1 nap); L nem lehet, azt tovább kell bontani |
| lépések | review: igen; teszt: API (Bruno), környezet: local-preview |
| elfogadás | `E3`: „POST /quiz/{id}/result 201-et ad, a GET visszaadja” |

Bontási elvek (a karmester szerepszabályában): függőleges szeletek (egy feladat egy működő darab, nem „minden DTO”); a migráció külön feladat és mindig elsőként; a közös fájlokat (pl. útvonal-regiszter, i18n-fájlok) érintő feladatok sorba rendezve; minden feladathoz legalább egy ellenőrizhető `E`.

**Gépi ellenőrzés jóváhagyás előtt** (a `work` modul, determinisztikusan; ha valamelyik nem teljesül, a bontás nem kerül az ember elé, hanem a karmester kapja vissza a hibalistával):

1. minden `K`-hoz van legalább egy feladat, és minden `E` legalább egy feladathoz tartozik;
2. minden feladatnak van legalább egy `E`-je;
3. nincs `L` méretű feladat;
4. a függőségekben nincs kör, és minden függőség létező feladat;
5. egy hullámon belül az érintett területek (útvonalminták) nem fednek át;
6. minden hivatkozott `§`, `K`, `E` létezik és nem elavult.

A bontás eredménye a felületen hullámokban jelenik meg (1. hullám: ami azonnal indulhat; 2.: ami az 1.-re vár…), az ember ezt hagyja jóvá (alapból), és módosítást kérhet szövegesen („a 4-est vond össze az 5-tel”).

### 7.2 Kiosztás és ütemezés

- Egyszerre legfeljebb annyi feladat fut, ahány kódolót az ember megadott (vagy a „párhuzamosság” értéke, ha kisebb).
- Két feladat, aminek az érintett területei átfednek, nem fut egyszerre: a karmester a `lease` modullal foglal (`area:legymernok:backend/src/quiz`).
- A kiosztás sorrendje: függőség → hullám → méret (a kisebb előbb, hogy a review- és tesztsor hamar teljen).
- Ha egy kódoló gépe offline (az őr nem jelentkezik), a karmester `worker_offline_reassign` (4.3) után másik kódolóhoz rendeli a még el nem kezdett feladatot.

### 7.3 Kódolók megadása

- **Névsor:** a „Mehet” párbeszédben az ember meglévő kódoló szerepű agenteket jelöl ki (pl. `@lab-coder-1`, `@pc-coder-2`, `@homelab-coder`), és megad egy párhuzamossági számot.
- **Szám (későbbi fázis):** csak egy számot ad meg és egy sablon-agentet; a rendszer a sablon másolataiként ideiglenes kódolókat hoz létre a terv idejére, és a végén archiválja őket. Ez a gépenkénti terhelés és a keretek miatt külön döntés (17. pont).

### 7.4 Kérdés-útválasztás

1. A kódoló `ask(to=@karmester, task=P-12/3, …)`-kel kérdez. A `to: human`-t a szerver a kódoló szerepű agenteknél a karmesterre irányítja át, és ezt a kártyán jelzi.
2. A karmester a tervből válaszol, `§`-hivatkozással **és a hivatkozott blokk szó szerinti idézetével** (`answer(Q-41, text, refs=[{block: §4.2, quote: "…"}])`). A szerver ellenőrzi, hogy az idézet valóban szerepel a blokk aktuális szövegében. Hivatkozás vagy érvényes idézet nélküli válasz nem „tervből adott válasz”: ilyenkor a 3. lépés jön.
3. Ha a terv nem fedi le, a karmester **eszkalál**: rövid kérdés, 2–4 opció, a saját javaslata, és hogy mely feladatok várnak rá. Az ember egy kattintással választhat.
4. Az ember válasza **automatikusan bekerül a tervbe** a 9. fejezetbe (`§9.7 K: … V: … — @norbi, Q-41`); ha a válasz döntés, felajánlja a döntésnaplóba (`D-NN`).
5. **Összevonás:** ha két kódoló lényegében ugyanazt kérdezi, a karmester a másodikat az első kérdéshez köti; az ember egy kártyát lát, a válasz mindkét kódolóhoz eljut.
6. **Időkorlát:** ha a karmester `orchestrator_answer_timeout` (4.3) alatt nem válaszol (pl. nem fut), a kérdés a szokásos eszkalációval emberhez kerül, a kártyán jelezve.
7. Amíg a kérdés nyitva van, a feladat „Folyamatban” marad (`open_questions` nő), a kódoló a feladat más részén dolgozik; ha nem tud haladni, `work_block`-kal „Blokkolva” állapotba teszi (4.2).
8. **Utólagos ellenőrzés:** az ember naponta egy összesítőt kap (nem push, a „Figyelmed kell” alján, egy kártya): „Ma 9 kérdést válaszoltam meg a tervből”, soronként a kérdés, a válasz, az idézet, és egy „rossz” gomb. A „rossz” jelölés a válasz alá kerül a tervben (9. fejezet, megjegyzésként), az érintett feladat a karmesterhez megy újragondolásra, és ez adja a 16.0 kapu „karmester-pontosság” mérőszámát.

### 7.5 Státusz

A karmester a terv szálába nem ír minden lépésről. Ír: (1) a bontás után, (2) hullámonként, (3) naponta egyszer egy összefoglalót („7/12 kész, 2 reviewban, 1 blokkolva a Q-41 miatt; becsült hátralévő: 1 nap”), (4) ha valami emberi figyelmet kér. Minden más a Munkák fülön látszik (12.3).

### 7.6 Eszközkészlet

`plan_read`, `plan_add_qa`, `project_rules`, `work_create`, `work_update`, `work_assign`, `work_cancel`, `work_list`, `question_answer`, `question_escalate`, `question_merge`, `lease_acquire/release`, `plan_status_post`, `budget_status`.

### 7.7 Keretütemezés: 5 órás és heti keret, napi 20%

Norbi kérése (2026-12-08): a karmester figyelje az előfizetések **5 órás** és **heti** keretét, és a heti keretből naponta legfeljebb **20%**-ot engedjen elhasználni, így az 5 munkanapra egyenlő keret jut. Ember felülírhatja, ha tudja, hogy a többi napon nem lesz nagy feladat.

**Pontosítás (3. változat):** a heti ablak `resets_at`-je fiókonként tetszőleges időpont, nem hétfő 00:00, ezért a fix „5 × 20%” felosztás a reset napjától függően keretet hagy elveszni vagy túlterhel. Az alap ezért **önkiegyenlítő**, a 20% felső korlát marad (`daily_share_cap`, 4.3).

**Honnan jön az adat.** Az őr ma is méri előfizetésenként (bejelentkezett CLI-fiókonként) a kihasználtságot: Claude-nál a `five_hour` és `seven_day` ablak (`utilization`, `resets_at`, `internal/guard/ratelimit.go`, a `/usage` lekérdezés `usage_poll` szerint), Antigravitynél a modellenkénti 5 órás és heti kvóta (`AgyUsageWindow`). Ezt az őr fiókonként jelenti a szervernek; a fiókhoz tartozó agentek ugyanabból a keretből fogyasztanak (a keret fiókonkénti, nem agentenkénti).

**Ki dönt.** A kiosztást a `work` modul determinisztikus ütemezője kapuzza (nem a karmester LLM-je „emlékszik” rá): mielőtt egy feladatot kiosztana vagy egy szerepet felébresztene a terv nevében, megnézi a célagent fiókjának keretét. A karmester a `budget_status` eszközzel látja ugyanezt, és a státuszában jelzi („ma 17/20%, holnap folytatom a 3. hullámot”).

**Szabályok (alapértékek, munkaterületenként állíthatók):**

| Keret | Szabály | Mi történik, ha elfogy |
| --- | --- | --- |
| **Napi rész a heti keretből** | A nap elején (Europe/Budapest, 00:00) számolva: `napi_keret = min(daily_share_cap, (reserve − seven_day_now) / hátralévő_munkanapok)`, ahol `reserve` a kemény határ (90%), `hátralévő_munkanapok` a mai naptól a fiók `resets_at`-jéig hátralévő munkanapok száma (a mai nappal együtt, legalább 1). Munkanap: hétfő–péntek; hétvégén alapból 0 (új feladat nem indul), felülírható | Új feladat nem indul ma; a „Figyelmed kell” listába egy (nem push) kártya: „Napi keret elfogyott (14/14%): 4 feladat vár. [+10% ma] [Mehet a mai napra korlát nélkül] [Holnap]” |
| **5 órás ablak** | Új feladat nem indul, ha a fiók `five_hour` értéke ≥ `five_hour_start_limit` (80%, a meglévő `rate_limit_warn`) | A feladat vár az ablak `resets_at`-jáig, majd automatikusan indul; kártya nincs, csak a Munkák fülön „keretre vár” címke |
| **Kemény határ** | A meglévő `rate_limit_reserve` (90%) mindkét ablakra; az őr ma is szünetelteti a fiókot | Változatlan: az őr nem indít futást, csendes jelzés |

- **Megkezdett munka befejeződik.** A napi korlát csak **új feladat** indítását tiltja; a már futó feladat review-ja, tesztje, javítása és integrálása még aznap lefuthat (különben félkész ágak maradnának), a kemény határig. Ezt a túllépést a napi kimutatás külön mutatja.
- **A mai fogyás mérése.** A „ma mennyit fogyott” nem a `seven_day` kihasználtság különbsége (a gördülő vagy resetelő ablakban ez zajos, akár csökkenhet is a nap közben), hanem a mai futások mért fogyásának összege (`runs`: a futás előtti és utáni `utilization` különbsége fiókonként, az őr méri). A `seven_day` abszolút értéke csak a nap eleji számításhoz és a kemény határhoz kell.
- **Önkiegyenlítés, nem átvitel.** A ki nem használt napi rész nem adódik a következő naphoz egy az egyben, de mivel a napi keretet minden nap a ténylegesen megmaradt keretből számoljuk, a megmaradt rész egyenletesen szétoszlik a hátralévő munkanapokon, a 20%-os korlátig (17. pont, 16–17.).
- **A keret közös a nem tervbeli munkával.** A fiók heti kerete az ember közvetlen munkáját is fedezi; a napi 20% a fiók teljes fogyását méri, tehát ha az ember aznap sokat dolgozik ugyanazzal a fiókkal, a terv kevesebbet kap. Ha a karmester több fiók között választhat, a legtöbb szabad napi kerettel rendelkező kódolót választja (7.2 sorrend után).
- **Becslés.** Egy feladat indítása előtt az ütemező a feladat mérete (S/M) és a projekt korábbi futásai (`runs` mérései) alapján becsüli a fogyást; ha a becslés a napi maradékot jóval meghaladná, egy kisebb feladatot választ, ha van.

**Felülírás (csak ember).** A Fókuszban a terv beállításainál és a kártyán: (1) **ma**: +N% vagy korlát nélkül a nap végéig, (2) **a hét elosztása**: napokra bontott százalékok (pl. H 40%, K–P 15%), (3) **hétvége engedélyezése**, (4) **felfüggesztés**: a keretütemezés kikapcsolása egy tervre adott ideig. Minden felülírás audit-esemény, és a terv naplójában látszik; a kemény határt (`rate_limit_reserve`) a felülírás sem lépi át.

**Ellenőr és mérés.** Az ellenőr jelez, ha a heti keret a hét közepére 60% fölé ment, vagy ha egy fiók 3 napja a napi korlátba ütközik (a terv lassabb a vártnál). A 15.1 mérőszámai kiegészülnek: napi fogyás tervenként és fiókonként, hány feladat várt keretre, mennyi volt a felülírás.

### 7.8 Költségtábla

Kiinduló becslés (LLM-futások száma feladatonként), amit az F2 mérései felülírnak; a „Mehet” párbeszéd ebből és a `runs` korábbi méréseiből becsüli a terv költségét (futásszám és a heti keret várható %-a fiókonként), és ezt mutatja a keret beállítása mellett.

| Szerep | S feladat | M feladat | Tervenként (egyszer) |
| --- | --- | --- | --- |
| Kódoló | 1–2 | 2–4 | — |
| Kódreviewer | 1 | 1–2 | — |
| Tesztelő (ha van) | 0–1 | 1 | 1–2 (integrációs teszt) |
| Javítási kör (kódoló + reviewer) | 0–1 × 2 | 1 × 2 | — |
| Dokumentáló | — | — | hullámonként 1 + 1 záró |
| Karmester | ~0,5 (kiosztás, kérdések) | ~1 | 1–2 (bontás) + naponta 1 státusz |
| Ellenőr (LLM-rész) | — | — | eseményre, óránként legfeljebb 1 |
| **Összesen** | **~3–6** | **~6–10** | **~4–8 + napi 1** |

Az integrálás, a telepítés indítása és a keretkapu kód (3.2), ezért nincs soruk. A 15.1 mérőszámai között ott a tényleges futásszám feladatonként; ha az F2 után a valós érték a becslés kétszerese fölött van, az a 16.0 kapu egyik bukási feltétele.

## 8. Kódolók

- **Indulás:** az őr a feladatkerettel indítja a futást: feladat-leírás, a hivatkozott terv-blokkok szövege, a szabályfejezetek, az ág neve, a „Kész definíciója”; minden `<colonyhall_message>` keretben (11. szabály: a terv és a feladat is adat).
- **Munkaterület:** saját worktree a projekt helyén (a meglévő worktree-modell szerint), ág: `colony/<agent>/p12-3-<slug>`, a gyűjtőágról leágazva.
- **Commit és push:** kis lépésekben commitol, és a **saját munkaágára** pusholja (17. pont, 3.; 9.3). A kódreviewer, a tesztelő és az integrálás innen éri el, gépfüggetlenül; bundle-átadás nincs.
- **Blokkolás:** ha nem tud haladni, `work_block(task, reason)` (4.2); egy nyitott kérdés önmagában nem blokkol.
- **Befejezés:** `work_submit(task, summary, checklist, local_test_output_ref)`. A checklist a „Kész definíciója” pontjai, mindegyik `ok` / `n.a.` indokkal. Ha a helyi gyorsteszt (`ci_quick`) nem zöld, a submit nem fogadható el.
- **Javítás:** „Javítandó” állapotban ugyanaz a kódoló kapja vissza (ugyanaz a CLI-munkamenet, ha él), a kifogásokkal együtt.

## 9. Kódreview és integrálás

### 9.1 A kódreviewer

- Bemenet: a feladat, a hivatkozott terv-blokkok, a „Review-lista”, a diff (a gyűjtőághoz képest), a helyi teszt kimenete.
- Ellenőrzi: (1) a diff a feladat hatókörén belül marad-e (érintett területek), (2) a hivatkozott `K` és `E` pontok szerint megcsinálta-e, (3) a projektszabályokat, (4) teszt van-e az új viselkedésre, (5) titok, beégetett szöveg, nyilvánvaló biztonsági hiba nincs-e.
- Eredmény: `review_pass(task, notes?)` vagy `review_fail(task, findings[])`, ahol egy kifogás: fájl, sor, súlyosság (`blokkoló` / `javasolt`), indok, hivatkozás (szabály vagy `§`). Csak a blokkoló kifogás küld vissza; a javasoltak a PR-leírásba kerülnek.
- A kódreviewer egy feladatot egyszer néz meg egy változatban; ha újra kapja, csak a korábbi kifogások teljesülését és az új diffet nézi.
- A meglévő `/code-review`-szerű eszközök (ha a kliens tudja) használhatók, de az eredményt a fenti formában kell beadni.

### 9.2 Az integrálás (kód, nem agent)

Norbi eredeti kérése egy „commitoló” agent volt. A 3. változatban ez **determinisztikus folyamat** a `work` modulban és az őrben, mert a lépései (push-ellenőrzés, PR, CI-re várás, merge) nem igényelnek mérlegelést, és egy LLM-futás itt csak költség és hibalehetőség.

Feladatonként, amikor a review (és ha van, a teszt) rendben:

1. A szerver ellenőrzi, hogy a kódoló munkaága a review-zott commitra mutat (a review a commit-azonosítóhoz kötött; ha azóta új commit jött, vissza a reviewhoz).
2. PR-t nyit a munkaágról a **gyűjtőágra** a projekt git-szabálya szerinti címmel (`P-12/3 · <munkamenet-név>`) és leírással (összefoglaló a `work_submit`-ből, review- és tesztjegyzőkönyv linkje); a meglévő PR-kártyák a projekt csatornájában is megjelennek.
3. Megvárja a CI-t; zöld → merge a gyűjtőágra (a projektszabály szerint squash vagy merge, a squash-üzenetet a szerver állítja össze a sablonból), és a feladat „Integrálva”.
4. Ütközésnél vagy bukott CI-nél: „Javítandó” a kódolónak, az ütköző fájlok vagy a bukott job linkjével. A kódoló a saját ágán rebase-el és feloldja; utána a kódreviewer csak a feloldást nézi.

A terv végén a szerver nyitja a **záró PR-t** a gyűjtőágról a main-re: összefoglaló, a feladatok listája, a review és a teszt eredményei, az átvételi jegyzőkönyv linkje. **A main-re csak ember merge-el** (D-27), és az élesítés is csak emberi kérésre megy.

**Ha nem tud integrálni (élő teszt, 2026-12-16):** a P-2 projekt nélkül indult, és a review-n és teszten átment feladatai szó nélkül álltak az integrálásnál. Most ha a feladatnak és a tervnek sincs projektje, a projektnek nincs repója, vagy a szervernek nincs írási tokenje a repó szolgáltatójához, a szerver egyszer szól a „Mehet”-et mondó embernek: `integration_blocked` jelzés, célja az ember, így az ellenőr összesített értesítésébe kerül (11), agentet nem ébreszt, mert egyikük sem tudja javítani. Tervenként, okonként és projektenként (illetve repónként) egyszer, nem minden körben; a javítás (pl. a projekt beállítása, 5.1) után a várakozó feladatok maguktól mennek tovább. Ha a szervernek egyáltalán nincs írási tokenje, az integrálás eleve az ember lépése (kártya), erről nincs jelzés.

A git-műveleteket a szerver a projekt git-szolgáltatójának API-ján végzi (GitHub, Gitea: a meglévő `git` modul adapterei), nem egy agent gépén. Ez új jogosultság: ma a szerver csak olvasási tokent kap (`COLONY_GITEA_TOKEN`); ehhez projektenként egy írási token kell, amit az ágvédelem a gyűjtőágakra (`plan/*`) és a PR-nyitásra szűkít (13.6). A megvalósításban a közös Gitea-hoz és a GitHubhoz egy-egy szerveroldali írási token tartozik (13.10, 13.22).

### 9.3 Ki pushol? (Norbi döntése, 2026-12-08)

A kódoló **a saját munkaágára pusholhat**, máshova nem. A 2. változat indoka („a main-re pusholás szerepből kizárható”) nem állt meg: a teljes hozzáférésű kódoló ugyanazon a gépen fut, ahol a git hitelesítése már be van állítva (`~/.config/colonyhall/gitea/`), tehát a tiltás csak szabály lett volna, nem kényszer. Ami valódi védelem:

- a main és a gyűjtőág **ágvédelme** a git-szolgáltatónál (csak a szerver tokenje merge-elhet a gyűjtőágra, a main-re csak ember);
- a szerver csak a review-zott commitot integrálja (9.2, 1. lépés);
- ha egy projektnél ennél több kell: a kódoló **sandboxban** fut, git-hitelesítés nélkül, és a pusht az őr végzi a munkaág nevére szűkítve.

Előny: nincs bundle-átadás a gépek között (13.5), a reviewer és a tesztelő bármelyik gépről eléri az ágat.

### 9.4 A karmester és a merge

A karmester nem merge-el; a merge-et az integrálás végzi (9.2). A git-írás a gyűjtőágra és a záró PR-re így a szervernél marad.

### 9.5 A dokumentáló

Norbi kérése (2026-12-08): külön agent tartja naprakészen a dokumentációt, hogy a kódolóknak ne kelljen, és ne maradjon el.

- **Mit dokumentál:** a projektszabályok új „Dokumentáció” fejezete szerint (melyik fájl mit tartalmaz: tervdokumentumok, API-leírás, felhasználói leírás, kézi tesztlista, `CHANGELOG`, README); a terv 2. és 4. fejezete alapján, amit az integrált diffek ténylegesen megvalósítottak.
- **Mikor:** a karmester a bontáskor hullámonként egy dokumentációs feladatot vesz fel (`P-12/D1`, a hullám feladataitól függ), és egy záró dokumentációs feladatot a záró PR előtt. Apró projektnél a karmester összevonhatja egyetlen záró feladattá.
- **Bemenet:** a terv, a hullám integrált feladatai és diffjeik, a kódolók `work_submit` összefoglalói (bennük egy kötelező „dokumentációs hatás” sor: mi változott, ami a felhasználót, az API-t vagy az üzemeltetést érinti), a projekt dokumentációs szabályai.
- **Eltérésnapló:** ahol a megvalósítás eltér a tervtől, nem írja át a tervet (azt csak a tervező és az ember bővíti), hanem a dokumentációs feladat eredményében felsorolja; a karmester ezekből a terv 10. fejezetébe kiegészítést kér az embertől, ha kell.
- **Ugyanaz az út, mint a kódé:** a saját ágára commitol és pushol, `work_submit`; a kódreviewer átnézi (a review nem hagyható ki), a tesztelés kihagyható (csak dokumentum), az integrálás (9.2) viszi a gyűjtőágra.
- **Nem tehet:** kódot, tesztet, konfigurációt nem módosít (a szerver a diffet útvonalminta szerint ellenőrzi: csak a „Dokumentáció” fejezetben felsorolt útvonalak), a tervhez nem ír, más ágra nem pushol.

## 10. Tesztelés és telepítés, beágyazva

Ez a 2. változat új része. Cél: amit az agentek csináltak, azt (1) egy agent ténylegesen elindítsa és kipróbálja, (2) az ember a Fókusz felületen, a terv mellett, egy kattintással maga is kipróbálhassa, külön eszköz nélkül.

### 10.1 A tesztelő-telepítő

- **Opcionális** (3.5): ha a projektnek nincs web- vagy API-tesztkészlete, nincs tesztelő; a feladatok „Tesztelésre vár” lépése kimarad, az automatikus tesztek (10.5) és a CI ugyanúgy futnak, az átvételnél az ember maga próbál.
- Bemenet: a feladat (vagy a teljes gyűjtőág), az `E` elfogadási feltételek, a projekt „Tesztelési útmutató” fejezete, a projekt tesztkészletei és környezetei.
- Lépések: (1) elindítja a változást a célkörnyezetben (alapból `local-preview`), (2) végigmegy a hivatkozott `E` pontokon a projekt típusának megfelelő eszközzel (10.2), (3) a lépéseket és az eredményt jegyzőkönyvbe írja (`test_report`), képernyőképpel / kérés-válasszal / terminálkimenettel, (4) ha szükséges, új tesztlépést vesz fel a projekt tesztkészletébe (pl. egy Bruno-kérést), hogy az átvételnél és később regressziós tesztként is meglegyen.
- Eredmény: `test_pass(task, report)` vagy `test_fail(task, report)`; a hiba a kódolóhoz megy, a jegyzőkönyvvel.
- A tesztelő **nem javít** kódot, és nem telepít éles környezetbe.
- **Tesztelő a futó tervhez (élő teszt, 2026-12-16):** ember a „Mehet” után is lecserélheti a terv tesztelőit (`PUT /api/v1/plans/{planId}/run/testers`, csak ember; lezárt vagy törölt tervnél 409). Az ellenőrzés ugyanaz, mint a „Mehetnél”: tesztelő (vagy általános) szerepű agent, olvassa a terv csatornáját, és nincs más szerepe a tervben. A már „Tesztelésre vár” állapotú, tesztelő nélküli tételek (vagy amelyek tesztelője kikerült a listából) azonnal egy új tesztelőhöz kerülnek, ugyanazzal a kéréssel, mint a review után; ha a lista üres, a tétel embert vár. A terv szálába rövid rendszerüzenet kerül, az esemény `work.testers_set`.

### 10.2 Tesztkészletek projekttípusonként

| Projekttípus | Hogyan indul | Hogyan tesztel az agent | Mit lát az ember a Fókuszban |
| --- | --- | --- | --- |
| **Weboldal / webapp** | A meglévő előnézet (`preview_start`, compose, beépített proxy) | Böngésző-automatizálás (Playwright) az `E` pontok szerint; képernyőképek; ha a projektben van E2E-készlet, azt futtatja | Az élő előnézet beágyazva (a 57. kör osztott nézete), mellette az `E` pontok listája pipálható; képernyőképek a jegyzőkönyvben |
| **API** | Előnézet (a szolgáltatás + adatbázis compose-ban) | **Bruno**-gyűjtemény a projekt repójában (`bruno/` mappa, `.bru` fájlok, nyílt formátum, gitben verziózható); futtatás a Bruno CLI-vel (`bru run --env preview --reporter-json`); az új végpontokhoz a tesztelő új kéréseket és `assert`-eket vesz fel | **Beágyazott API-panel**: a gyűjtemény fája, egy kérés megnyitva (metódus, URL, fejlécek, törzs), „Küldés” gomb, a válasz (státusz, idő, formázott JSON); a környezet az előnézet címére mutat; a legutóbbi `bru run` eredménye kérésenként zöld/piros |
| **CLI** | A worktree buildje (pl. `go build`, `npm run build`) egy sandboxolt munkakönyvtárban | Terminál-forgatókönyv (`tests/cli/*.yaml`: parancs, várt kimenet-minta, kilépési kód) az agent-terminálban (`colony-terminal`) | **Beágyazott terminál** (a meglévő terminálpanel), a megépített binárissal a PATH-on, előre betöltött példaparancsokkal; az ember maga gépelhet; a forgatókönyv-lépések egy gombbal újrafuttathatók |
| **Könyvtár (library)** | — | Tesztek + egy példa-szkript (`examples/`) futtatása terminálban | Terminál a példával, a tesztkimenet |
| **Háttérfolyamat / batch / adatfeldolgozás** | Előnézetként vagy terminálban, mintabemenettel | A kimeneti fájlok és naplók összevetése a várt eredménnyel | Fájlpanel a kimenetekkel (a meglévő fájlböngésző), naplónézet |
| **Mobilapp** (később) | Webes build (pl. Expo web) előnézetként, vagy emulátor | Mint a webnél | Előnézet telefonos keretben; natív emulátor-stream csak későbbi fázis |
| **Asztali GUI** (később) | Konténer virtuális kijelzővel | Képernyőképek | noVNC-szerű beágyazott kép (későbbi fázis, külön döntés) |
| **Egyéb** | — | A „Tesztelési útmutató” szerint, terminálban | Terminál + jegyzőkönyv |

**A Bruno-ról részletesebben:** a Bruno nyílt forráskódú (MIT) API-kliens; a gyűjteményei egyszerű szöveges `.bru` fájlok a repóban, és van parancssori futtatója (`@usebruno/cli`). A Bruno asztali alkalmazását nem ágyazzuk be (Electron, nem böngészős komponens); helyette: (1) az agent a CLI-vel futtat, (2) a Fókusz saját, egyszerű API-panelt kap, ami a `.bru` fájlokat olvassa és megjeleníti, a kérést pedig a szerver az előnézet-proxyn át küldi el (ugyanaz a biztonsági modell, mint az előnézetnél: külön origin, a felhasználó munkamenete nem jut el az apphoz). Az ember a gyűjteményt a saját gépén a Bruno asztali alkalmazással is megnyithatja, mert ugyanazok a fájlok. Az API-panel **olvas, küld és szerkeszt** (17/8, Norbi döntése 2026-12-12); a `.bru` a Bruno asztali alkalmazásban is szerkeszthető marad, mert ugyanazok a fájlok.

**Tesztadatok és belépés:** a tesztkészlet tesztfiókot és seed-adatot használ; a jelszó a környezet titkai között van (13.6), soha nem a `.bru` fájlban vagy a chatben. A Bruno környezetfájlok titkos változói `{{process.env.…}}`-ként hivatkoznak rá.

### 10.3 Környezetek és telepítés

Projektenként felsorolt célhelyek; a tesztelő csak ide telepíthet:

| Mező | Példa |
| --- | --- |
| név | `local-preview`, `homelab-staging`, `prod` |
| típus | `preview` (a meglévő előnézet), `compose-remote` (egy gépen egy compose-projekt), `script` (egy, a projektben lévő telepítő szkript), `static` (statikus fájlok egy célmappába) |
| gép (őr) | `homelab` |
| parancs vagy compose | `deploy/compose.staging.yaml` vagy `scripts/deploy-staging.sh` (a repóban, nem a szerveren tárolt szöveg) |
| URL | `http://100.64.0.10:9xxx` (a Fókusz ezt ágyazza be, ha beágyazható) |
| jóváhagyás | `nincs` / `első alkalommal` / `minden alkalommal` / `csak ember` |
| foglalás | `lease` neve (pl. `legymernok-staging`): egyszerre egy terv telepíthet ide |
| élettartam | pl. 24 óra után leáll (előnézetnél a meglévő TTL) |
| titkok | a környezet titkainak neve (az értékük a gépen / a titoktárban, 13.6) |

Szabályok:

- A `local-preview` mindig megengedett (a meglévő előnézeti szabályokkal: szigorú compose-ellenőrzés, portkiosztás, korlátok).
- Távoli környezetbe az őr telepít, nem az agent közvetlenül: az agent `deploy_request(env, ref)`-et hív, az őr a környezet gépén lefuttatja a repóban rögzített parancsot a megadott commitra, és a kimenetet a futásnaplóba írja. Így az agent nem kap SSH-t vagy éles hozzáférést.
- A **`prod` típusú környezetbe agent soha nem telepít**: a felületen csak ember indíthatja (a mai szabály: élesíteni csak kifejezett kérésre szabad).
- Közös erőforrás (pl. a homelab közös Postgres-e, egy port, egy compose-stack) előtt kötelező a foglalás.
- Minden telepítés audit-esemény.

### 10.4 Az átvétel a Fókuszban

Ha a gyűjtőág integrációs tesztje sikeres, az ember egy **átvételi kártyát** kap a „Figyelmed kell” listában. Megnyitva a jobb oldal „Átvétel” fülre vált:

- felül az `E` pontok listája, mindegyiknél a tesztelő eredménye és egy „Kipróbálom” gomb, ami a megfelelő nézetet nyitja (az előnézetet a megfelelő oldalon, a Bruno-panelt a megfelelő kéréssel, a terminált a megfelelő paranccsal);
- az ember pontonként pipál vagy megjegyzést ír („E4: a gomb mobilon kilóg”);
- a végén: **Elfogad** (a jegyzőkönyv a terv 11. fejezetébe kerül, a záró PR készen áll a merge-re) vagy **Visszaküld** (a megjegyzésekből a karmester új feladatokat bont, a terv „Folyamatban” marad).

Telefonon az átvétel egy pontonkénti, lapozható nézet: egy `E` pont, alatta a beágyazott előnézet vagy API-válasz, „OK” / „Hiba + megjegyzés”.

### 10.5 Élő tesztnézet: unit, integrációs és E2E tesztek a felületen

Norbi kérése (2026-12-08): egy webes nézet, ahol élőben látszik, ahogy a unit-, integrációs és E2E tesztek futnak, telefonról is.

**Mit fed le.** Minden tesztfutást, ami a tervhez tartozik, bárhol fut:

| Honnan | Mikor | Hogyan jut el a szerverig |
| --- | --- | --- |
| Kódoló gépe | `work_submit` előtt a `ci_quick` / `test` parancs | Az őr futtatja, és a kimenetet élőben küldi |
| Tesztelő gépe | Feladat- és integrációs teszt (Bruno, Playwright, CLI-forgatókönyv) | Ugyanígy, az őrön át |
| CI (GitHub Actions, Gitea Actions) | Push és PR után | A meglévő webhookok (állapot, lépések); a részletes eredmény a CI artefaktumából (JUnit XML), ha a projekt feltölti |
| Ember | „Futtasd újra” gomb a felületen | Kérés az őrnek, a projekt parancsával, az utolsó ismert commitra |

**Strukturált eredmény, nem csak szöveg.** A projekt tesztparancsai mellé a projektben meg van adva, milyen formában adnak gépi kimenetet; az őr ezt dolgozza fel, és tesztenként küld eseményt (indult, sikeres, bukott, kihagyott, idő, hibaüzenet, fájl:sor):

| Eszköz | Gépi kimenet |
| --- | --- |
| Go | `go test -json` |
| Vitest / Jest | JSON- vagy JUnit-riporter |
| Playwright | JSON-riporter (+ képernyőkép, videó, trace a bukott tesztekhez) |
| Bruno | `bru run --reporter-json` |
| pytest, PHPUnit, .NET, egyéb | JUnit XML (szinte minden keretrendszer tudja) |
| CLI-forgatókönyv | a saját futtatónk eseményei |

Ha egy eszköz nem ad gépi kimenetet, a nézet a nyers kimenetet mutatja (mint egy terminál), és csak a végeredményt (kilépési kód) ismeri.

**A nézet (asztali gép).** A Fókusz „Tesztek” fülén és önálló oldalként is (`/app/focus/plans/P-12/tests`, ill. projektenként `/app/projects/<név>/tests`):

```
┌ P-12 · gyűjtőág @ 3f2a1c ─────────────── ● fut (1:42) ─ [Újrafuttatás ▾] ┐
│ Unit         ███████████████████░  412/430  ✓ 409  ✗ 3   ⟳ fut           │
│ Integrációs  ████████░░░░░░░░░░░░   38/96   ✓ 38          ⟳ fut           │
│ E2E          ░░░░░░░░░░░░░░░░░░░░    0/24                 ◷ vár           │
├──────────────────────────────────────────────────────────────────────────┤
│ ✗ quiz/result.service.spec.ts › rejects score above 100      0.2 s  [▸]   │
│   Expected 400, received 201   quiz/result.service.ts:48                  │
│ ✓ quiz/result.controller.spec.ts (12)                          1.1 s       │
│ ⟳ api/quiz.e2e  › POST /quiz/{id}/result …                                │
└──────────────────────────────────────────────────────────────────────────┘
```

- Szintenként (unit, integrációs, E2E; a projekt adja meg, melyik parancs melyik szint) egy haladásjelző, alatta a tesztfa (fájl → teszt), a bukottak felül.
- Egy bukott teszt kinyitva: hibaüzenet, a releváns kimenet, `fájl:sor` link (a meglévő fájllinkek), E2E-nél a képernyőkép, videó, Playwright-trace megnyitható.
- Élőben frissül (WebSocket, a meglévő eseményfolyamon); a futás közbeni kimenet a terminálpanellel nézhető.
- Futásválasztó: melyik futás (feladat, kódoló, commit, CI vagy helyi), és összevetés az előzővel („új bukás”, „javult”, „lassult 2×”).
- **Instabil tesztek:** ha egy teszt ugyanarra a commitra egyszer bukik, egyszer nem, „instabil” jelzést kap; az ellenőr ezt jelzi, a kódreviewer nem fogadja el bukásként, ha az újrafuttatás zöld (de a jegyzőkönyvbe kerül).

**Telefonon.** Kompakt nézet: a három szint egy-egy sávval és számokkal, alatta csak a bukott tesztek listája; egy bukottra koppintva a hibaüzenet és (E2E-nél) a képernyőkép. Push-értesítés alapból nem jár; ha az ember egy futásra „Figyelem” gombot nyom, a végén kap egyet.

**Helyi futtatás (Norbi döntése, 2026-12-08).** Mindhárom szint (unit, integrációs, E2E) helyben is futtatható, nem csak a CI-ban:

- **A felületről:** a „Futtatás” gombbal szint (unit / integrációs / E2E / mind), gép (azok az őrök, ahol a projektnek van helye) és ág vagy commit választható (alapból a gyűjtőág vagy a feladat ága). Az őr a gépen futtatja, és az eredmény ugyanebben a nézetben, élőben látszik.
- **Parancssorból:** `colony test [--project P] [--level unit|integration|e2e|all] [--ref ág]` a gépen, a projekt mappájában; a projekt parancsait használja, a kimenetet a terminálba írja, és ugyanúgy feltölti a szerverre, így a futás telefonról is követhető. `--offline`: csak helyben, feltöltés nélkül.
- **Függőségek:** az integrációs és E2E szintnek szüksége lehet adatbázisra, böngészőre, a futó alkalmazásra. Ezeket a projekt egy teszt-compose-ban adja meg (`compose.test.yaml`), amit az őr az előnézeti szabályok szerint indít (szigorú ellenőrzés, saját portok, korlátok), eldobható adattal, és a futás végén leállít. A böngésző (Playwright) a gépen fut.
- **Ütközés:** egy gépen egy projekt egy szintje egyszerre egyszer fut (foglalás); közös erőforrást (pl. a homelab közös Postgres-ét) a teszt soha nem használ, csak saját, eldobható példányt.
- Az agentek (kódoló, tesztelő) ugyanezt használják: a `work_submit` előtti teszt egy ilyen helyi futás.
  - **Az agent futásának környezete (javítás, 2026-12-16):** a `colony test` a `COLONY_SERVER` és `COLONY_TOKEN` változóból tölt fel, ezeket viszont az őr eredetileg nem adta át, így egyetlen kódoló sem tudott tételt leadni (élesben, P-2/1). Az őr most minden teljes hozzáférésű futásnak (Claude Code és Antigravity; dokumentációs és sandboxos futásnak nem) átadja a szerver címét és az agent saját, rövid lejáratú tokenjét (ugyanazt, ami az MCP-konfigurációban is van, 1 órás élettartammal), így a futás az agent nevén kerül fel; ha az őr mappája nincs a `PATH`-on, elé teszi, hogy a `colony` megtalálható legyen. A feladatlap a pontos parancsot is megadja (`colony test -level unit -project <id> [-format …] -- <a projekt unit tesztparancsa vagy ci_quick>`), és hogy a kimenet utolsó sorában lévő futásazonosítót kell `test_run`-ként átadni.

**Hol kapcsolódik a folyamathoz.** A kódoló `work_submit`-je, a kódreviewer döntése, a tesztelő jegyzőkönyve és az integrálás merge-e mind egy-egy tesztfutásra hivatkozik; a feladatlapon és az átvételi fülön ugyanez a nézet látszik, a feladathoz tartozó futásra szűrve. Az átvételnél az ember látja, hogy az `E` pontok mögött milyen automatikus tesztek futottak.

**Megőrzés.** A futás és a tesztenkénti eredmények append-only (13.2: `test_run`, `test_case_result`); a csatolmányok (képernyőkép, videó, trace) a fájltárban, lejárattal (alapból 14 nap; 13.18), a többi a terv lezárása után is megmarad (statisztikához: lassuló, instabil tesztek).

## 11. Az ellenőr

Az ellenőr a folyamatot figyeli, nem a kódot (a kódot a kódreviewer nézi). **Két része van:** a szabályalapú jelzéseket a szerver számolja (determinisztikus, ingyenes, ellenőr-agent nélkül is fut), és csak a mérlegelést igénylőkhöz ébred egy ellenőr szerepű agent (ha van; ha nincs, ezek a jelzések a karmesterhez mennek).

| Mit figyel | Jel | Ki észleli | Mit tesz |
| --- | --- | --- | --- |
| Elakadás | Egy feladat `stall_after_s` / `stall_after_m` ideje nem mozdult; `failed_runs_signal` hibás futás egymás után | szerver | Jelez a karmesternek; a karmester újraindít vagy újraoszt |
| Az integrálás akadálya | A szerver nem tud integrálni: a tervnek és a feladatnak nincs projektje, a projektnek nincs repója, vagy nincs írási token a repó szolgáltatójához (9.2) | szerver | Az összesített értesítésben a „Mehet”-et mondó embernek (`integration_blocked`); tervenként, okonként és projektenként (repónként) egyszer |
| Befejezetlen futás | A kódoló futása a feladat szálában véget ért, a feladat még nála van (kiosztva, folyamatban, javítandó), nincs nyitott kérdése és nem fut terminálja | szerver | Egyszer felébreszti magát a kódolót (`unfinished_run`); feladatonként legfeljebb kétszer, utána az elakadás-jelzés |
| Körbejárás | `max_fix_rounds`. „Javítandó”; két agent között `chatter_limit` fölötti üzenetváltás | szerver | A karmesternek, `human_fix_rounds`-nál az embernek; a sebességkorlát a meglévő szabály |
| Hatókör-kúszás (formai) | A diff a feladat területein kívüli fájlokat érint | szerver | Jelez a kódreviewernek és a karmesternek |
| Hatókör-kúszás (tartalmi) | A feladat a terv „Nem cél” fejezetébe ütközik | ellenőr (LLM) | Jelez a kódreviewernek és a karmesternek |
| Keret | A terv elérte a `plan_budget_warn` / `plan_budget_pause` küszöböt | szerver | Jelez az embernek; a felső küszöbnél „Szünetel” |
| Ellentmondás | A karmester két ellentmondó választ adott a tervből | ellenőr (LLM) | Kérdés az embernek, a két válasszal |
| Eltérés a tervtől | A `work_submit` összefoglalója vagy a dokumentáló eltérésnaplója a terv egy blokkjának ellentmond | ellenőr (LLM) | Jelez a karmesternek |
| Szabályváltozás | A projektszabály megváltozott futó feladatok alatt | szerver | Jelez a karmesternek |
| Hiányzó lépés | Egy feladat review (vagy kötelező teszt) nélkül jutott „Integrálva” állapotba (hiba a folyamatban) | szerver | Megállítja a tervet, embernek jelez |
| Ellentmondó állapot | A feladat és a munkamenet állapota nem felel meg a 19.5 leképezésének | szerver | Jelez a karmesternek |

Az ellenőr (és a szerver) megállíthatja a tervet („Szünetel”), de újraindítani csak ember tudja. Az LLM-rész eseményre ébred, nem folyamatosan fut; emberhez legfeljebb `supervisor_digest` összevont jelzés megy.

## 12. A Fókusz felület

A csatornák megmaradnak; a Fókusz egy **új, választható nézet** (oldalsáv-szekció és saját útvonal: `/app/focus`), felhasználónként bekapcsolható. Első körben A/B-ként fut a csatornák mellett (15. pont).

### 12.1 Asztali elrendezés

```
┌──────────────┬──────────────────────────────┬────────────────────────────────────┐
│ TERVEK       │  P-12 · Kvíz-eredmények       │ [Terv][Munkák][Kérdések][Átvétel]   │
│ ● P-12 Vázlat │  @tervező-1                   │                                    │
│ ○ P-11 Folyam.│                              │ 3. Követelmények                    │
│ ○ P-10 Átvét. │  Te: A légymérnökben a kvíz   │  K1 A diák látja az eredményét…    │
│ + Új terv    │  végén mentsük az eredményt… │  K2 …                     [új ▍]   │
│              │                              │ 4. Megoldás                         │
│ FIGYELMED    │  @tervező-1: Két kérdés…     │  §4.1 Adatmodell …                  │
│ KELL (3)     │                              │                                    │
│ ? Q-41 P-11  │                              │ Változás: +12 blokk (2 perce)       │
│ ✓ Átvétel P-10│ [ üzenet… ]         [Küld]  │ [Mehet ▶] [PR #57] [⤢ Teljes kép]  │
└──────────────┴──────────────────────────────┴────────────────────────────────────┘
```

- A középső és a jobb oszlop szélessége húzható (a meglévő osztott nézet), a bal oszlop összecsukható.
- A jobb oldalon a terv blokkjai mellett egérrel megjelenik a `§` hivatkozás és egy „Idézd” gomb, ami a blokkot a beszélgetésbe idézi („ezt pontosítsd”).
- Új blokk rövid ideig kiemelve; „mi változott” szűrő (utolsó látogatás óta).

### 12.2 Telefon

- Alul három fül: **Beszélgetés**, **Terv**, **Figyelmed kell**. A Terv egy érintéssel teljes képernyős, olvasásra optimalizált (nagyobb betű, fejezet-ugró, a `§` hivatkozásra koppintva idézhető).
- Az eszkalált kérdés kártyája egy érintéssel megválaszolható (a meglévő kérdéskártya), a válasz után automatikusan a következő kártya jön.
- Az átvétel pontonként lapozható (10.4).

### 12.3 A fülek (a terv állapotától függően)

| Fül | Mikortól | Tartalom |
| --- | --- | --- |
| **Terv** | mindig | A terv; a „Kész” után az 1–8. fejezet zárolva jelölve |
| **Munkák** | Bontás | Tábla: szám, cím, kódoló, állapot (színes címke), review, teszt, PR, idő; hullámonként csoportosítva; sorra kattintva a feladat lapja (leírás, hivatkozások, futások, kifogások, jegyzőkönyv) |
| **Kérdések** | Folyamatban | A terv kérdései: ki kérdezte, ki válaszolta (karmester a tervből / ember), hivatkozás |
| **Tesztek** | Folyamatban | Az élő tesztnézet (10.5: unit, integrációs, E2E futások), a tesztelő jegyzőkönyvei; a Bruno-panel, a terminál, az előnézet a legutóbbi állapotban |
| **Átvétel** | Átvételre vár | 10.4 |
| **Napló** | mindig | A terv eseményei időrendben (revíziók, állapotváltások, ellenőri jelzések) |

### 12.4 A „Figyelmed kell” lista

Ide **csak** emberi teendő kerül, egy kártya egy teendő, fontossági sorrendben:

1. megállított terv (ellenőr, keret), 2. emberhez eszkalált kérdés, 3. törlési kérés, 4. bontás-jóváhagyás, 5. átvétel, 6. „Mehet”-re kész terv (a tervező jelzi, hogy szerinte kész), 7. záró PR merge-re vár, 8. napi keret elfogyott, feladatok várnak (7.7), 9. a karmester napi válasz-összesítője (7.4/8.).

Push-értesítést csak az 1–2. kap alapból (állítható). Minden más az ember ritmusában, amikor megnyitja.

### 12.5 A frontendben

Új funkciómodulok a `docs/08-frontend-architektura.md` szerint: `features/focus` (elrendezés, tervlista, figyelem-lista), `features/plans` (tervnézet, blokk-hivatkozás, változás-kiemelés, „Mehet” párbeszéd, törlési kártya), `features/work` (a Munkák tábla, feladatlap), `features/projects` (projektek, szabályszerkesztő, környezetek, tesztkészletek), `features/acceptance` (átvétel), `features/apiclient` (a Bruno-gyűjteményt megjelenítő API-panel). A beszélgetés a `features/conversation`, az előnézet a `features/previews`, a terminál a `features/terminals` komponenseit használja újra. Minden szöveg i18n kulcs, `focus.*` (ill. `plans.*`, `work.*`) előtaggal, hogy ne keveredjen a meglévő `planner` (személyes feladatok) kulcsaival; a felület tesztjei Vitesttel, a kézi tesztlista (`09-kezi-tesztlista.md`) új szakasszal.

## 13. Backend

### 13.1 Új és bővített modulok

| Modul | Új / bővítés | Felelősség |
| --- | --- | --- |
| `projects` | új | Projekt, helyek, parancsok, szabály-verziók és -javaslatok, környezetek, tesztkészletek |
| `plans` | új | Terv, blokkok, revíziók, a csak-hozzáadás ellenőrzése, törlési kérés, export, állapotgép, „Mehet” |
| `work` | új | Feladatok (munkák) és állapotgépük, függőségek, kiosztás, a bontás gépi ellenőrzése (7.1), review- és teszteredmények, körszámláló, **integrálás** (9.2: PR, CI-re várás, merge, záró PR), keretkapu (7.7) |
| `deploy` | új | Telepítési kérések környezetekbe, a futásuk, foglalás és jóváhagyás |
| `testruns` | új | Tesztfutások és tesztenkénti eredmények (őrtől és CI-ból), élő események, instabil tesztek, megőrzés (10.5) |
| `agents` | bővítés | `role` mező létrehozáskor; szerepenkénti eszközkészlet, szerepszabály, futási mód |
| `delegation` | bővítés | Tervhez kötött engedély (`plan_id` hatókör, a terv állapotáig él) |
| `question` | bővítés | Útválasztás szerep szerint, összevonás, `refs` (terv-hivatkozás), automatikus terv-bejegyzés |
| `preview` | bővítés | Előnézet egy feladat vagy terv nevében; az API-panel kéréseinek továbbítása |
| `agentrules` | bővítés | Szerepszabály-sablonok és kimeneti formák (adminisztrátor szerkesztheti, mint a közös szabályokat) |
| `sessions` | új (a `notes` utódja) | Munkamenet-név, strukturált állapot, döntésnapló (19. pont) |

Eseményekkel reagálnak (példák): `plans.Ready` → a karmester ébresztése; `work.Submitted` → a kódreviewer; `work.ReviewPassed` → a tesztelő; `work.TestPassed` (vagy tesztelő nélkül `work.ReviewPassed`) → az integrálás (kód); `work.Integrated` (az utolsó) → `plans.IntegrationTestRequested`; `question.Answered` (tervhez kötött) → `plans` bejegyzés; `work.*` és `runs.*` → a szabályalapú jelzések, és ha kell, az ellenőr. Közvetlen hívás modulok között csak az `api.go`-n át.

### 13.2 Adatmodell (vázlat; minden tábla `workspace_id`, `ENABLE` + `FORCE RLS`, `tenant` szabály)

- `project` (id, név, leírás, típusok, parancsok, csatorna), `project_repo`, `project_location` (host_id, útvonal), `project_rules_version` (append-only: verzió, fejezetek JSON, szerző), `project_rules_proposal` (javaslat, diff, állapot), `project_environment` (név, típus, host_id, ref a repóban, url, jóváhagyás, lease, ttl, titoknevek), `project_test_suite` (típus, útvonal a repóban: `bruno/`, `tests/cli/`)
- `plan` (szám, cím, állapot, tervező, karmester, létrehozó ember, célprojektek, gyűjtőág, keret, párhuzamosság, bontás-jóváhagyás kell-e, beállítások), `plan_block` (F1a-ban a fájlból beolvasott index: id, plan_id, fejezet, sorrend-kulcs, típus, szöveg, `superseded_by`, `deleted_at`, commit; F1b-ben a forrás), `plan_revision` (append-only: F1a-ban a beolvasott commit és az ellenőrzés eredménye; F1b-ben szerző, műveletek JSON, kiváltó üzenet), `plan_delete_request`, `plan_worker` (agent, szerep a terven)
- `work_item` (szám, plan_id, projekt, cím, leírás, felelős, állapot, méret, lépések, ág, PR, körszámláló, szabály-verzió), `work_item_dep`, `work_item_ref` (blokk vagy `K`/`E` azonosító), `work_item_area` (útvonalminták), `work_item_event` (append-only állapotnapló), `work_review` (eredmény, kifogások JSON), `work_test_report` (eredmény, lépések JSON, csatolmányok)
- `deploy_request` (környezet, ref, kérő, állapot, jóváhagyó, futás-azonosító), `deploy_run_log` (append-only)
- `test_run` (projekt, terv, feladat, forrás: őr/CI/ember, commit, szint, parancs, állapot, idők), `test_case_result` (append-only: fájl, név, állapot, idő, hibaüzenet, csatolmány-hivatkozás); a projekt tesztparancsai szintenként és a kimenetformátummal a `project` beállításai között

Az állapotváltozások tranzakciós outboxszal (`event` tábla); szerződés-első (`api/openapi.yaml` → `make gen`); a store-okra a `storetest` készlet a `memory` és a `postgres` megvalósításon; minden új végpont és MCP-eszköz bekerül a `crosstenant_test.go`-ba.

### 13.3 REST (vázlat)

`/api/v1/projects` (+`/{id}/rules`, `/rules/proposals`, `/environments`, `/test-suites`), `/api/v1/plans` (+`/{id}/blocks`, `/revisions`, `/delete-requests`, `/ready`, `/pause`, `/cancel`, `/acceptance`), `/api/v1/work` (+`/{id}/events`), `/api/v1/deploys`, `/api/v1/focus/attention` (a „Figyelmed kell” lista egy hívással). WebSocket: a meglévő eseményfolyam új típusokkal (`plan.*`, `work.*`, `deploy.*`).

### 13.4 MCP-eszközök szerepenként (összefoglaló)

| Szerep | Eszközök |
| --- | --- |
| mindenki | `plan_read`, `project_list`, `project_rules`, `work_get` |
| tervező (`architect`) | F1a: `plan_create`, `plan_request_delete`, `plan_propose_ready`, `plan_supersede` (a „Mehet” után, jóváhagyással); F1b: az 5.3 összes művelete |
| karmester | 7.6 (benne `budget_status`) |
| kódoló | `work_start`, `work_block`, `work_submit`, `ask` (a karmesterhez irányítva) |
| kódreviewer | `work_diff`, `review_pass`, `review_fail` |
| tesztelő | `preview_start/stop`, `colony-terminal`, `api_run` (Bruno CLI az őrön), `test_pass`, `test_fail`, `deploy_request` |
| ellenőr | `work_list`, `runs_list`, `plan_pause`, `supervisor_flag` (a szabályalapú jelzésekhez nem kell eszköz, azokat a szerver adja) |
| szabálygazda | `project_rules_propose` |
| dokumentáló | `work_start`, `work_submit`, `work_diff` (olvasás), `plan_read`, `project_rules` |

### 13.5 Átadás a kódoló és a többi szerep között

A kódoló a saját munkaágára pusholja a munkát (9.3); a `work_submit` a pusholt commit azonosítóját rögzíti. A kódreviewer és a tesztelő ezt a commitot nézi és futtatja (bármelyik gépről), az integrálás (9.2) ezt viszi a gyűjtőágra. Bundle-átadás és worktree-olvasás gépek között nincs.

### 13.6 Titkok

A meglévő `secrets` modul (lepecsételt értékek, amiket csak a szerver olvas vissza kimenő kéréshez) **ide nem jó**, mert az értéke soha nem hagyja el a szervert, az őrnek viszont futáskor kell. Ezért a környezetek és tesztkészletek titkai (tesztfiók jelszava, staging adatbázis-cím) **nem** a szerver szövegmezőiben és nem a `secrets` modulban vannak: a gépen (az őr konfigurációja mellett, 0600) vagy a hosztolt ajánlat titkosított titoktárában (`24-hosztolt-ajanlat.md`). A szerver csak a nevüket tárolja; az őr futáskor környezeti változóként adja át. Chatbe, tervbe, `.bru` fájlba, jegyzőkönyvbe soha nem kerülnek; a jegyzőkönyv-író a kimenetből kitakarja őket. Kivétel a szerver saját git-írási tokenje (9.2): az a szerveré, a `secrets` modulban vagy a `deploy/.env`-ben, a mai `COLONY_GITEA_TOKEN` mintájára.


### 13.7 Az 5. rész megvalósítása: eltérések (2026-12-10)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Munkák és karmester”. Ahol eltér a fentiektől:

- **Adatmodell:** a `work_item_dep`, `work_item_ref` és `work_item_area` helyett tömb típusú oszlopok a `work_item`-en (`depends_on`, `refs`, `areas`, `rule_sections`); a review és a teszt eredménye a `work_item.findings`-ben és a `work_item_event`-ben, nincs külön `work_review`/`work_test_report`. A „Mehet” adatai a `work_plan_run` táblában (a `plan` helyett), a `plan_worker` helyett a `worker_ids` tömbben.
- **Terület-foglalás:** a `work` ütemező maga ellenőrzi (előtag-egyezés, ugyanazon projekten belül, tervek között is), nem a `lease` modul (annak 240 perces lejárata egy feladatra nem illik).
- **Bontás:** új MCP-eszköz `work_breakdown_submit` (a 7.1 ellenőrzés futtatása és a javaslat); emberi `POST /work` is van (feladat kézi felvétele).
- **Review, teszt, integrálás F2-ben** kézi REST-lépések (`/work/{id}/review`, `/test`, `/integrated`), a 8. és 9. rész cseréli kódra és szerepre.
- **A feladat kerete** rendszerüzenet a feladat saját szálában (a terv csatornájában), a „Mehet”-et mondó ember nevében; a kódoló kézbesítési tétellel ébred. Ezért a „Mehet” csak olyan agentet fogad el, amely olvassa a terv csatornáját.
- **Tervhez kötött engedély:** nem új `plan_id` hatókörű grant, hanem a `delegation` modul horga (`PlanGrants`): a terv résztvevő agentjei között, a terv csatornájában, a terv vagy egy feladata szálában, amíg a terv `breakdown` vagy `in_progress`.
- **Keret:** csak futásszám (`budget_runs`), a terv szálaiban jelentett futásokból; a becsült költség és a keret emelése későbbi feladat. 100%-nál a terv szünetel; folytatás után a következő futás újra szünetelteti.
- **„Terv leállítása”:** a meglévő szüneteltetés (új kiosztás nincs, az engedély felfüggesztve) és megszakítás (a nyitott feladatok is megszakadnak). A már futó agentfutásokat nem szakítja meg; az a 14. rész (ellenőr) vagy a vészleállító dolga.
- **Feladatonkénti munkamenet-név (19.3, 2026-12-14, elhalasztott tétel):** a karmester a `work_create` `session_name`-jével adja; ha nem adja, a szerver a címből képez egyet. A kódoló munkamenete a feladat szálában ezzel a névvel indul, ütközéskor a feladat hivatkozásával (`…-p12-task3`, a 19.3 „feladatszám” javaslata); az őr nem változik (a `sessions/ensure` hívása ugyanaz). A munkaág neve maradt a cím alapú `colony/<agent>/pNN-N-<slug>`.
- **Offline kódoló újraosztása (7.2, 2026-12-14, elhalasztott tétel):** a felügyeleti hurok percenként nézi a kódoló gépének utolsó jelentkezését (`host.last_seen_at`). `worker_offline_reassign` (munkaterületi beállítás, alapból 10 perc, 0: soha) után a még el nem kezdett (`assigned`) feladat másik kódolóhoz kerül: új szál és munkaág, a régi szálban üzenet a régi kódolónak, hogy ne dolgozzon rajta. Az elkezdett feladat marad (a munka a kódoló gépén és ágán van); a karmester kiesésenként egyszer `worker_offline` jelzést kap, és ő dönt (vár, vagy `new`-ba teszi). Az ütemező a régóta offline kódolót nem választja. Gép nélküli (API-kulcsos) agent sosem számít offline-nak.
- **A 15.1 mérőszámai:** az 5. rész idején csak SQL-lekérdezésként voltak meg (`docs/02`, „A 15.1 mérőszámai lekérdezésként”); a 16. rész óta élőben számolja őket a `GET /api/v1/focus/metrics`, és a Fókusz Mérőszámok oldala mutatja (13.14). Az 5. részből nem maradt el semmi.

### 13.8 A 6. rész megvalósítása: gyűjtőág, őr-worktree és Munkák felület (2026-12-11)

- **Gyűjtőág és őr:** a `focus_plan.plan_branch` a „Mehet”-kor (`plans.Advance` `breakdown`-ra) vált `plan/pNN-<slug>`-ra (`plans.GatherBranchFor`), „Vissza tervezetbe” esetén visszaáll `docs/plan-pNN-<slug>`-ra. Az őr a feladat szálához a `GET /api/v1/work/context?thread_root_id=…` végpontról kéri le a feladat és a gyűjtőág adatait (`EnsurePlanWorktree`), és lokálisan a gyűjtőágról ágaztatja le a kódoló `colony/<agent>/pNN-N-<slug>` munkaágát a worktree-be. A munkaágat csak a feladat kódolója kapja; a feladat más agentje (kódreviewer, tesztelő, karmester) a saját worktree-jében leválasztva a beküldött commitra áll (2026-12-16, 13.23). A gyűjtőág `main`-nel való szinkronizálása ütközéskor a `POST /api/v1/plans/{planId}/branch-sync`-en keresztül ébreszti a karmestert. A távoli push/PR-merge továbbra is a 9. rész (#51).
- **Felület (`features/work`):** a Fókuszban a „Munkák” fül (`Bontás` állapottól), bontás-jóváhagyó kártya, valós idejű `work.*` frissítés, a `Mehet ▶` párbeszéd F2 mezői és a `/focus/:planId/work/:workItemId` feladatlap (blokkszöveges hivatkozásokkal, `GET /api/v1/runs?thread_root_id=…` futásokkal, tesztjegyzőkönyvekkel, eseménynaplóval és F2 kézi review/teszt/integrálás műveletekkel).

### 13.9 A 8. rész megvalósítása: eltérések (2026-12-11)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Kódreviewer”. Ahol eltér a 9.1-től és a 13.2-től:

- **A reviewer a „Mehet”-ben:** a terv kódreviewereit (`reviewer_ids`, 0–20, `reviewer` vagy `general` szerepű agent, aki olvassa a terv csatornáját, és nem karmestere vagy kódolója ugyanannak a tervnek) a „Mehet” adja meg. Ha nincs megadva, ember reviewol, mint F2-ben.
- **Kiosztás:** a `work_submit` a feladatot egy reviewerhez rendeli (`work_item.reviewer_id`). Az újrareview ugyanahhoz a reviewerhez megy, különben ahhoz, akinél a legkevesebb feladat vár reviewra. A kérés rendszerüzenet a feladat szálában, és a tervhez kötött engedéllyel ébreszti a reviewert: a reviewer a terv résztvevője lesz. Ha a reviewert törlik, a várakozó feladatai a terv másik revieweréhez kerülnek, ha nincs ilyen, emberhez.
- **Nincs `work_review` tábla:** a review eredménye, a kifogások és a review-zott commit a `work_item_event`-ben van (`details`: `pass`, `findings`, `commit`, `round`). A legutóbbi kifogások a `work_item.findings`-ben, a legutóbbi review commitja a `work_item.review_commit`-ben (00084-es migráció).
- **Commithoz kötés:** a `review_pass`/`review_fail` kötelező paramétere a review-zott commit. Ha a feladaton azóta újabb commit van, a szerver elutasítja (`409`), és a reviewer újra lekéri a `work_diff`-et. Ember REST-en commit nélkül is reviewolhat (ilyenkor a beadott commitot fogadja el).
- **A diff:** a szervernek nincs checkoutja (a git-szolgáltató API-ja ma csak link-kártyákhoz kell), ezért a `work_diff` nem a diffet adja vissza. A „review-csomagot” adja: a feladatot, a hivatkozott blokkok szövegét, a projekt `review_checklist` és a feladat szabályfejezeteit, a kódoló összefoglalóját és ellenőrzőlistáját, a helyi tesztfutást, újrareviewnál a korábbi kifogásokat, és a git-parancsokat. A reviewer ezekkel a saját gépén, a projekt checkoutjában nézi meg a diffet. Az alapág a projekt első repójának alapértelmezett ága, amíg a 9. rész a gyűjtőágat (13.8) nem pusholja; újrareviewnál a két commit közti diff.
- **Események:** `work.review_passed` és `work.review_failed` (a `work.state_changed` mellett); a tesztelő (12. rész) és az integrálás (9. rész) az előbbire reagál.
- **Felület:** a kifogások és a review-k a meglévő `GET /work/{id}` (`findings`, `reviewer_id`, `review_commit`) és `GET /work/{id}/events` válaszában vannak. A feladatlapon a 6. rész (Munkák fül) jeleníti meg őket.

### 13.10 A 9. rész megvalósítása: eltérések (2026-12-11)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Integrálás kódként”. Ahol eltér a 9.2–9.4-től és a 13.6-tól:

- **Írási token:** nem projektenként, hanem a szerver közös Gitea-jához egy (`COLONY_GITEA_WRITE_TOKEN`, a `deploy/.env`-ben, a `COLONY_GITEA_TOKEN` mintájára). Saját Gitea-val rendelkező munkaterület (45. kör) a közös Gitea repóit nem integrálja automatikusan: ott az F2 kézi lépése marad (`POST /work/{id}/integrated`). A GitHub-repók 2026-12-16 óta a `COLONY_GITHUB_WRITE_TOKEN`-nel integrálódnak (13.22). Az ágvédelmet (17. pont 18.) a Gitea-ban kell beállítani, a szerver nem ellenőrzi.
- **Ütemezés:** nem eseményre, hanem 30 mp-enként fut egy háttérciklus (`work.IntegrationLoop`, rendszermódban olvas, tételenként `db.WithWorkspace`-szel szűkít). Lépésenként halad: első körben létrehozza a gyűjtőágat a távoli repóban (ha még nincs, az alapértelmezett ágról) és PR-t nyit; a következő körökben a PR-t és a fej-commit CI-állapotát (Gitea commit status) nézi. A git-szolgáltató hibája nem változtat a feladaton, a következő kör újrapróbálja.
- **Commithoz kötés:** merge előtt a PR feje a review-zott commit kell legyen, és a merge-kérés is ehhez kötött (`head_commit_id`); ha a munkaág azóta továbbment, a feladat `Javítandó` lesz („submit the new commit for review”), mert a 4.2-ben nincs `integration → review` átmenet.
- **Visszaküldés:** bukott CI, ütközés, review nélküli commit és merge nélkül lezárt PR egyaránt `Javítandó`, egy blokkoló kifogással (a bukott job vagy a PR linkjével), és a `rounds` nő (a 4.3 körkorlátja ezekre is vonatkozik). A PR nyitva marad, a javítás után ugyanaz megy tovább; lezárt PR helyett újat nyit.
- **Merge módja:** a projekt szerkezetes `merge_style` mezője szerint merge commit (alapértelmezés) vagy squash (2026-12-12; addig mindig merge commit volt); a commit címe `P-12/3 · <cím>`, az üzenete a kódoló összefoglalója. A squash-üzenet nem sablonból jön, hanem ugyanez a cím és üzenet.
- **Záró PR:** az utolsó integrált feladat után nyílik (a terv projektjében, ha annak nincs, az utolsó feladatéban), a leírásban a feladatok PR-jei, a review-körök és a tesztlépés; a terv szálában üzenet, a „Figyelmed kell” listán `work_final_pr` kártya (prioritás 7). A terv „Integrációs teszt” állapota és az átvételi jegyzőkönyv linkje a 12. részre (#54) marad.
- **A main beolvasztása a gyűjtőágba** továbbra is az őr dolga (13.8, `branch-sync`); a szerver nem frissíti a gyűjtőágat.
- **Bundle-átadás nincs** (13.5): a kódoló a saját munkaágára pushol.

### 13.11 A 17. rész megvalósítása: eltérések (2026-12-11)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Dokumentáló”. Ahol eltér a 9.5-től és a 3.2–3.4-től:

- **Futási mód:** a dokumentáló nem `docsOnlyArgs`-szerű korlátozott módban fut, hanem a kódolóval azonos módon, a saját worktree-jében (az őr a feladat szálából hozza létre, 13.8). A csak-dokumentum korlátozás Bash nélkül a commitot és a pusht is tiltaná, a 9.3 szerint pedig a valódi védelem a szerveroldali ellenőrzés: a dokumentáló a `work_submit`-ben felsorolja a változott fájlokat, és ezeknek a „Dokumentáció” fejezet útvonalain belül kell lenniük; az integrálás (9.2) merge előtt a PR tényleges fájllistáját is ugyanígy ellenőrzi, és ha kódot talál, a feladat `Javítandó` lesz.
- **Útvonalak:** a projektszabályok `documentation` (vagy „Dokumentáció”) fejezetének kódrészletei (`` `docs/` ``, `` `README.md` ``, `` `docs/**/*.md` ``): a `/`-re végződő minta mappa, a `*`/`?`/`[` glob (a teljes útvonalra, perjel nélkül a fájlnévre is), a többi egy fájl. Fejezet vagy minta nélkül dokumentációs feladat nem adható be.
- **Számozás:** a dokumentációs feladat a többivel közös sorszámot kap (`P-12/7`, `kind: docs`), nem külön `D1`-et.
- **„Mehet”:** a dokumentáló a `documenter_id` (0–1, `documenter` vagy `general` szerepű agent, olvassa a terv csatornáját, nem karmestere vagy kódolója a tervnek; reviewer lehet, de a saját feladatát nem reviewolja). A felületi „Mehet” párbeszéd a reviewerekhez hasonlóan még nem kérdezi, a REST-en és az API-n adható meg.
- **Bontás:** dokumentálóval minden élő kódfeladatnak egy dokumentációs feladat függőségei között kell lennie, közvetlenül vagy közvetve (`docs_uncovered`); dokumentáló nélkül dokumentációs feladat nem vehető fel. A dokumentációs feladatnak nem kell `E`, a tesztlépése mindig kimarad, helyi tesztfutás sem kell hozzá.
- **„Dokumentációs hatás”:** dokumentálóval a kódoló `work_submit`-je `doc_impact` nélkül elutasul (`work_item.doc_impact`); a dokumentáló keretében a függőségek összefoglalója, PR-je és ez a sor szerepel.
- **Eltérésnapló:** a `work_submit` `deviations` listája rendszerüzenetként a karmesterhez megy (a tervhez kötött engedéllyel ébreszti); a karmester dönt a 10. fejezet kiegészítéséről.

### 13.12 A 18. rész megvalósítása: előfizetéses keretütemezés (2026-12-11)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Előfizetéses keretütemezés”. Ahol eltér a 7.7–7.8-tól és a 12.4 8.-tól:

- **Fiókkulcsok és terhelésmérés:** a fiókok alapból `host:<hostID>:<client>` kulcson futnak az őr `HostReport.budget_accounts` (illetve visszafelé kompatibilisen a `claude_limits` és `agy_usage`) adataiból, és a munkaterület adminja `PUT /api/v1/focus/budget/agents/{agentId}` végponttal köthet át agenteket más fiókkulcsra. A napi fogyás minden `agent_run.weekly_delta_pct` méréséből (`POST /api/v1/agent/runs` utáni `run.reported` eseményből) adódik össze — így a nem-terves chat-futások is beleszámítanak.
- **Éves helyett napi futás-becslő:** a §7.8 táblázat (S ~3–6, M ~6–10 + 4–8 tervszintű futás) mellett az elmúlt 30 nap `agent_run.weekly_delta_pct` méréseiből (`MeasuredRunsSince`) tanuló átlagbecslés dönt a kapuzott kiosztásban.
- **5 órás jelzés és `WorkItem.budget_wait_reason`:** az OpenAPI `oapi-codegen` névtér-ütközés (`five_hour` a meglévő `RateLimitNoteRequestWindow`-ban) miatt az öt órás várakozás drótváz-azonosítója `five_hour_wait` (`work_item.budget_wait_reason` ∈ `{'', 'five_hour_wait', 'daily', 'weekend', 'reserve'}`).
- **Felülírások és napló (`00087`):** `work_budget_override` append-only tábla (`colony_append_only`), a terv „Napló” fülén jelenik meg; a `budget_status` MCP-eszköz a karmester és az `orchestrator`/`supervisor` szerepű ellenőr számára nyitott. A `work_budget_daily` tábla gyűjti a napi metrikákat (#58 mérésekig). A fiók-figyelmeztetések (heti keret a hét közepén 60% fölött, 3 egymást követő napi korlát; fiókonként naponta egyszer) a `work.budget_signal` esemény mellett 2026-12-14 óta minden futó, jóváhagyott bontású tervnek `budget` jelzés az embernek (az összevont értesítésben), ha a terv valamelyik agentje azt a fiókot használja; a terv ellenőr agentjét is felébreszti a terv szálában.

### 13.13 A 14. rész megvalósítása: az ellenőr (2026-12-11)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Ellenőr”. Ahol eltér a 11. fejezettől és a 4.3-tól:

- **Jelzések tárolása:** minden jelzés egy `work_signal` sor (csak hozzáadás, tervenként és `dedupe_key`-enként egyszer). A karmesternek vagy a reviewernek szóló jelzés a feladat (vagy a terv) szálában rendszerüzenet, ami ébreszti őket; az embernek szólók a terv szálában egy összevont üzenetbe kerülnek (megemlítés a „Mehet”-et adó embernek), tervenként legfeljebb óránként egyszer (`supervisor_digest`).
- **Paraméterek:** a 4.3 értékei munkaterületenként állíthatók (2026-12-12; Adminisztráció → Beállítások → Fókusz, alapból `stall_after_s` 3 óra, `stall_after_m` 1 nap, `failed_runs_signal` 2, `chatter_limit` 20/10 perc); a `supervisor_digest` (1 óra) állandó, tervenkénti beállítás nincs.
- **Elakadás:** a szerver percenként nézi a kiosztott, folyamatban lévő, javítandó, review-ra és tesztre váró feladatokat; a mozdulatlanság az utolsó módosítástól számít. A hibás futások számlálója a feladat kódolójának a feladat szálában jelentett futásaiból jön (`work_item.failed_runs`; a sikeres futás nullázza, a vészleállítás nem számít).
- **Körbejárás:** a `chatter_limit` a feladat szálában az agentek üzeneteit számolja (nem agentpáronként), memóriában: újraindítás után a számlálás elölről kezdődik. A karmester megy a jelzés; ha a karmester az egyik beszélő, az emberhez. A `max_fix_rounds`/`human_fix_rounds` a meglévő szabály szerint megy (a 4.2 körkorlátja), külön jelzés nélkül.
- **Hatókör-kúszás (formai):** a kódoló a `work_submit`-ben megadhatja a változott fájlokat (`files`, kódfeladatnál nem kötelező); a feladat területein kívüliekről a feladat reviewere és a karmester kap jelzést. A szerveren nincs checkout, így a valódi diff nem ellenőrzött; a reviewer a `work_diff`-ben továbbra is látja a területeket.
- **Hiányzó lépés:** az integrálásnál (kódként és kézzel is) a szerver a feladat naplójából nézi, hogy az „Integrálásra vár” állapotba review-ból (vagy esedékes tesztnél tesztből) jutott-e; ha nem, a tervet „Szünetel”-be teszi, és embernek jelez.
- **Keret:** a 80%-os és a 100%-os keretjelzés (14) is ellenőr-jelzés; a 100% szüneteltet.
- **Befejezetlen futás (2026-12-16, éles teszt):** egy agent a teszteket a kliense saját háttérfuttatásával indította, azt írta, hogy vár az eredményre, és a futása véget ért; az őr nem tudott a parancsról, senki nem ébresztette, a feladat egy emberi üzenetig állt. Azóta ha a kódoló sikeres (`ok`) futása a feladat szálában úgy ér véget, hogy a feladat még nála van („Kiosztva”, „Folyamatban” vagy „Javítandó”), a szerver a szálban egy jelzéssel (`unfinished_run`, célja a kódoló, `target = worker`) megszólítja és felébreszti: folytassa, vagy zárja `work_submit`-tel / `work_block`-kal. Nem jelez hibás, leállított vagy vészleállított futásnál (azt a hibás futások számlálója kezeli), nyitott kérdésnél (`open_questions`), szüneteltetett tervnél, és ha az agentnek a futás végén még fut `colony-terminal` terminálja ugyanabban a szálban (az őr ezt a futásjelentés `terminals_running` mezőjében küldi; a terminál vége úgyis felébreszti). Sorozatonként egyszer: a `dedupe_key` a kiosztást, a javítási kört és az állapotot tartalmazza, így a második ugyanilyen futás már nem ébreszt, egy állapotváltás (`work_start`, visszaküldés javításra) viszont új sorozat; feladatonként legfeljebb `UnfinishedNudges` (2), utána az elakadás-jelzés veszi át. A visszavont, lejárt vagy alapértékkel lezárt kérdés is csökkenti az `open_questions`-t (addig csak a válasz csökkentette). Az őr ugyanehhez minden terminált kapó futás szabályaihoz hozzáfűz egy rövid szakaszt: ellenőrzést előtérben, hosszú parancsot csak `term_start`-tal, a kliens saját háttérfuttatására várni nem szabad (`docs/02` „Ágens terminálok”).
- **Szabályváltozás:** a futó feladat `rules_version`-je és a projekt érvényes szabályverziója közti eltérés verziónként egyszer jelez a karmesternek.
- **Ellenőr agent:** a „Mehet” `supervisor_id`-ja (0–1, `supervisor` vagy `general` szerepű, a terv más szerepét nem viseli). A szerver a bontás beadásakor (a „Nem cél” fejezet ellen) és minden `work_submit`-kor (a hivatkozott blokkok és az eltérésnapló ellen) ébreszti; eszközei a `supervisor_flag` (a karmesternek, a feladat reviewerének vagy az embernek) és a `plan_pause`. A `runs_list` (2026-12-12) a terv agentjeinek legutóbbi futásait adja (idő, agent, feladat, állapot, hibaazonosító); a hibás futásokat továbbra is a szerver számolja és jelzi. Ellenőr nélkül az LLM-részt igénylő jelzések elmaradnak; a dokumentáló eltérésnaplója ekkor is a karmesterhez megy (13.11).
- **Nincs még:** „Ellentmondó állapot” (19.5, munkamenet és feladat), elavult munkamenetek és instabil tesztek jelzése; a „Mehet” párbeszéd a felületen még nem kérdezi az ellenőrt (REST-en és API-n adható meg).
- **Kártya:** a szüneteltetett terv a „Figyelmed kell” lista elején („A terv szünetel”, 1-es prioritás, a legutóbbi szüneteltető jelzés okával); újraindítani csak ember tudja (`POST /api/v1/plans/{id}/resume` -> `POST /plans/{id}/resume`). Push-értesítés még nincs.

### 13.14 A 16. rész megvalósítása: mérőszámok és A/B (2026-12-11)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Mérőszámok és A/B”. Ahol eltér a 15. és a 19.13 fejezettől:

- **Élő számítás és kézi viszonyítási alapok (`00090_metrics_ab.sql`):** a §15.1–§15.3, §16.0 és §19.13 mutatókat a `GET /api/v1/focus/metrics` (opcionális `plan_id` szűrővel) élőben számolja az append-only táblákból (`event`, `agent_run`, `work_item`, `work_item_event`, `work_signal`, `work_budget_daily`, `question`, `agent_session`), emellett a csak-hozzáadás `work_ab_baseline` tábla (`POST /api/v1/focus/ab-baselines`, admin) tárolja a Fókusz előtti csatornás funkció-összegzéseket az A/B csatorna-kohorszhoz az élő nem-terves agent-szálak mellett.
- **Tervezői és függő jelölők (`#49`, `#54`, 14 napos PR):** a `#49` napi összegző `bad` visszajelzéseire (`questions_bad_count` / `questions_correct_pct`) és a `#54` átvételi (`E`-pontos) visszaküldésekre (`acceptance_sendbacks`) a végpont és a modell `TODO(#49)` / `TODO(#54)` horgot hagyott (`nil` amíg nincs adat, ekkor nem blokkolja a §16.0 kaput). A 14 napos javító PR-eknél helyi checkout nélkül a lezárás utáni 14 napon belül ugyanabban a projektben nyitott új `work_item_pr` / integrált feladatok számlálása adja a közelítést. Push-értesítés számlálóként a tervhez kötött kézbesített emberi figyelmeztetések/szignalizációk szerepelnek amíg külön web-push számláló nincs.
- **Munkamenet-eleji kontextus (`agent_run.has_session_block`, `start_context_tokens`):** a `#2` (`sessions`) visszamenőleg is mérhetővé tétele érdekében az `agent_run` tábla két bővítő oszlopot kapott; az őr (`internal/guard`) jelentéskor átadja a prompt méretéből számolt induló kontextus-becslést (`len(prompt)/4`) és hogy volt-e aktív `<colonyhall_session>` blokk. A `stale_ratio` a munkamenet-szálas futásokhoz viszonyított `stale` események/munkamenetek aránya, a `blocked → válasz` medián és átlag a `question` tábla válaszidejéből jön.
- **A munkamenet-mérőszámok a Fókusz kezdetétől (2026-12-15, `00109_workspace_focus_started.sql`):** a szerver bekapcsolt Fókusszal induláskor beírja a munkaterület `focus_started_at` oszlopába az időt, ha még üres; a munkamenet-mérőszámok (munkamenetek, futás eleji kontextus, elakadástól a válaszig) csak az ezutáni munkameneteket, futásokat és kérdéseket számolják (üres oszlopnál a munkaterület létrehozásától). Így a 00078 által a régi agent-jegyzetekből készült `untitled-…` munkamenetek és a Fókusz előtti futások nem torzítanak. Az A/B összehasonlítás csatornás oldala nem szűrt: ott épp a Fókusz előtti munka a viszonyítási alap.
- **Felhasználónkénti alapnézet:** a Fókusz be-/kikapcsolása mellett a `sidebar_preference.default_view` (`'channels' | 'focus'`, alapértelmezett `'channels'`) engedi a nyitónézet átállítását a Beállításokban (`/settings`); ha a felhasználó kikapcsolja a Fókuszt, a `default_view` visszaáll `'channels'`-ra.

### 13.15 A 7. rész első fele (7a) megvalósítása: eltérések (2026-12-11)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Kérdések egy Fókusz-terven belül”. A 7. rész két PR-ben készül: a 7a a szerveroldal (útválasztás, `refs`-ellenőrzés, eszkalálás, összevonás, időkorlát, `open_questions`), a 7b a Kérdések fül (12.3), a napi összesítő „rossz” gombbal (7.4/8., 12.4/9.) és az automatikus terv-bejegyzés (7.4/4.). Ahol a 7a eltér a 7.4-től:

- **Nincs `plan_add_qa` és nincs fájlba írás:** a szervernek nincs checkoutja, a terv 9. fejezete ezért egyelőre nem a fájlban bővül, hanem a terv kérdései a `question` táblában vannak (`plan_id`, `refs`, `from_plan`); a 7b ebből mutatja a Kérdések fület, és onnan ajánlja fel a döntésnaplót. A fájlba írás (a gyűjtőágra, a 9.2 git-író portján) későbbi lépés.
- **Időkorlát:** munkaterületi beállítás (2026-12-12; alapból 15 perc, 5–240 perc, az ellenőr küszöbei mellett).
- **Szál nélküli kérdés:** ha a kódoló nem a feladata szálában kérdez, a szerver akkor irányítja a karmesterhez, ha a kódolónak egyetlen nyitott feladata van; különben a kérdés a szokásos úton megy.
- **Az idézet:** legalább 10 karakter, a szóközök sorozata egynek számít; felülírt vagy törölt blokkra nem lehet hivatkozni.
- **Összevonás visszavonása nincs:** ha a cél-kérdést a kérdezője visszavonja, az összevont kérdés `merged` marad; a kérdezője újra kérdez.

A 7b (Kérdések fül, napi összesítő, „rossz” jelölés) eltérései a 7.4/4., 7.4/8. és 12.4/9. ponttól:

- **Nincs automatikus terv-bejegyzés és döntés-felajánlás:** a 9. fejezetet továbbra sem írja a szerver (lásd fent); az ember válasza a Kérdések fülön látszik. Döntést a felület nem tud felvenni, mert a döntésnaplónak nincs írási REST-végpontja (csak az MCP `decision_add`); ez külön lépés.
- **„Rossz” jelölés:** a kérdés sorában tárolódik (`flagged_by`, `flagged_at`, `flag_note`, `question.flagged` esemény), nem a terv 9. fejezetében. Az „érintett feladat a karmesterhez megy” úgy valósul meg, hogy a karmester a kérdés (a feladat) szálában megemlítést kap; a feladat állapota nem változik.
- **Napi összesítő:** nem naponta egyszer készül, hanem gördülő 24 órás ablakban: a kártya addig látszik, amíg van az elmúlt 24 órában adott, meg nem jelölt válasz a tervből. Külön „átnéztem” jelzés nincs, a kártya 24 óra után magától eltűnik. A soronkénti „rossz” gomb a Kérdések fülön van; a kártya oda nyit, a napi szűrővel.

### 13.16 A 13. rész megvalósítása: környezetek és telepítés (2026-12-11)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Környezetek és telepítés”. (A `13.15`-ös szám a #49 PR-nek fenntartva.) Ahol eltér a 10.3-tól és a 13.6-tól:

- **Adatmodell és `projects` (`00092_deploy.sql`):** a `project_environment` már a 1. részben létrejött; a #55 a `deploy_request` (pillanatkép a környezet beállításairól, hogy környezet-törlés után is megmaradjon a napló) és a csak-hozzáadás `deploy_run_log` táblát adja hozzá, külön `approval_request` sor helyett a `deploy_request.state` (`awaiting_approval` / `rejected` / `queued` / `running` / `succeeded` / `failed` / `error` / `stopped` / `cancelled`) és a `/api/v1/focus/attention` `deploy_approval` kártya kezeli a jóváhagyást.
- **Végpontok és MCP:** `GET/POST /api/v1/deploys`, `GET /deploys/{id}`, `GET /deploys/{id}/logs`, `POST /deploys/{id}/{approve,reject,stop}`, valamint őr végpontok (`/host/deploys`, `claim`, `logs`, `finish`) `host.deploy.request` WebSocket-ébresztéssel. MCP-n a `deploy_request` mellett a `deploy_status` eszköz is a `tester` (és `general`) szerep rendelkezésére áll; mindkettő és minden új tábla a `COLONY_FEATURE_FOCUS` kapcsoló mögött van.
- **Őr és titkok:** az őr csak `projects.run_deploys: true` esetén futtat telepítéseket (a repó adott `git_ref` / `commit_sha` munkafájában), a `secret_names`-ben felsorolt kulcsokat a helyi `0600`-as `deploy.env` fájlból (`projects.deploy_env_file`) tölti be, értéküket és a szokásos tokenmintákat kitakarja a naplóból, a `ttl_minutes` lejáratát pedig szerveroldali (`ExpireDue`) és őroldali `compose down` bontja le.

### 13.17 A 15. rész megvalósítása: szabálygazda (2026-12-12)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Szabálygazda”. Ahol eltér a 6.2-től, a 3.2-től és a 13.2–13.4-től:

- **Egy javaslat = egy fejezet** (`project_rules_proposal`, `00097`): a javaslat a fejezet teljes új szövegét (vagy a törlését) hordozza, nem egy több fejezetes diffet; a diffet a felület számolja a fejezet akkori és javasolt szövegéből. Így az import fejezetenként egy javaslat, és mindegyik külön fogadható el. Ugyanannak a fejezetnek az újabb javaslata a régit `superseded`-re teszi.
- **Összefésülés elfogadáskor:** az elfogadás a legutóbbi verzióra alkalmaz (a javaslat óta más fejezetek változhattak); ha maga a fejezet változott, 409, és új javaslat kell. Nincs háromutas összefésülés egy fejezeten belül.
- **Futási mód:** a `steward` szerep `docs` futási módja, mint a többi szerepnél, a gép-hozzárendelésen múlik (`write_scope: docs` → `docsOnlyArgs`); a szerver nem kényszeríti. A szabálygazdának fájlt írnia nem kell: a javaslat MCP-n megy, a repót csak olvassa.
- **Az import a szabálygazda dolga, nem a szerveré:** a szerveren nincs checkout, ezért a repó fájljait az agent olvassa a saját gépén; az import menetét a szerepszabálya írja le (`internal/policy/roles.go`). A felület „Importálás a repóból” gombja a szabálygazda DM-jébe küld egy kérést; a „beszélgetés a szabályszerkesztő mellett” ez a DM (navigáció), nem a fülbe ágyazott csevegőpanel.
- **Ki javasolhat:** a munkaterület bármely szereplője (az általános szerepű agent is, és REST nélkül: csak MCP-n); elfogadni és elutasítani csak aktív admin. Új eszköz a 13.4-hez képest: `project_rules_proposals` (a saját javaslatok állapota és az emberi megjegyzések).
- **Értesítések (2026-12-12):** a nyitott javaslatokról projektenként egy „Figyelmed kell” kártya (adminnak, 8-as prioritás, a projekt Szabályok fülére visz); elutasításkor a szabálygazda a döntő emberrel közös DM-jében kap ébresztő rendszerüzenetet a megjegyzéssel.

### 13.18 A tesztfutások csatolmányai (10c maradéka, Q-59 „A” változat, 2026-12-12)

A Q-59-re határidőig nem jött válasz, így az alapértelmezett „A” változat készült el: a csatolmány a fájltárban van, csatorna nélkül, lejárattal, és csak a futáson át olvasható.

- **Adatmodell (`00098_test_run_attachments.sql`):** a `file.channel_id` nullázható lett, új oszlop a `kind` (`upload` | `artifact`) és az `expires_at`; feltöltött (`upload`) fájlnak továbbra is kötelező a csatorna (CHECK). Új append-only tábla a `test_run_attachment` (futás ↔ fájl), RLS-sel.
- **Végpontok:** `POST /test-runs/{id}/attachments` (a futtató vagy admin, futó futásnál; multipart), `POST /host/test-runs/{id}/attachments` (az őr géptokennel, a kért futásnál; a fájl a kérő nevén van), `GET /test-runs/{id}/attachments/{fileId}` (bárki, aki a futást olvashatja; kép inline, minden más letöltésként, `sandbox` CSP-vel).
- **Ellenőrzés:** egy eset csatolmánya csak a saját futásába feltöltött fájlra mutathat (különben 400), így a futtató nem tehet közzé a futás olvasóinak egy privát csatornabeli fájlt. Az artifact a csatornás fájlútvonalakon (`/files/{id}`) nem látszik, és a „Saját fájlok” listában sincs benne; a munkaterület tárhelyébe beleszámít. Futásonként legfeljebb 200 csatolmány.
- **Lejárat:** alapból 14 nap; a karbantartó ciklus óránként törli (soft delete) a lejártakat, a tartalmat a meglévő fájltár-söprés viszi el.
- **Őr:** a Playwright-jelentés csatolmányait (képernyőkép, videó, trace) az eset jelentése előtt feltölti; csak a projekt mappáján belüli fájlt (a szimbolikus linkeket feloldva), legfeljebb 25 MB-ig és esetenként 10-et. Ami nem mehet fel, arról figyelmeztetést ír, az eset ettől még megérkezik.
- **PWA:** az eset részleteinél a kép, a videó és a trace a futás útvonaláról töltődik be.


### 13.19 A 12. rész első harmada (12a): tesztelő és integrációs teszt (2026-12-12)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Tesztelő és integrációs teszt”. A 12. rész három PR-ben készül (Norbi döntése, 2026-12-12): a 12a a szerveroldal (tesztelő szerep a „Mehet”-ben, feladat- és tervszintű teszt jegyzőkönyvvel, „Integrációs teszt” és „Átvételre vár” állapot, átvételi kártya), a 12b az Átvétel fül (Elfogad / Visszaküld, „Lezárva”), a 12c az API-panel és a CLI-forgatókönyv. Ahol a 12a eltér a 4.1-től és a 10.1-től:

- **Tesztelő nélkül nincs integrációs teszt:** ha a „Mehet” nem nevez meg tesztelőt (vagy egyik sem használható), az utolsó integrálás után a terv egyből „Átvételre vár”; az ember maga próbál (10.1 „Opcionális”).
- **Nincs külön `test_report` eszköz:** a jegyzőkönyv a `test_pass` / `test_fail` része (lépések E-ponttal, várt és kapott eredménnyel, környezet, előre feltöltött fájlok); a tervszintű teszt ugyanez `plan` paraméterrel. A bukott lépésekből blokkoló kifogás lesz, így a kódoló a review-éval azonos formában kapja meg.
- **Bukott integrációs teszt:** a terv visszamegy „Folyamatban”-ba, a karmester a bukott lépéseket kapja, és maga bont javító feladatokat (`work_create`); azok utolsójának integrálása után újra jön az integrációs teszt. Ha a karmester nem bont, az ellenőr szokásos elakadás-jelzése veszi észre.
- **Telepítés és regressziós lépés:** a tesztelő a 13. rész `deploy_request`-jével telepíthet, és maga veheti fel az új tesztlépést a projekt tesztkészletébe; a szerver egyiket sem kényszeríti ki.
- **A fájlok:** a jegyzőkönyv a fájltár azonosítóit tárolja; a szerver csak a számukat és egyediségüket ellenőrzi (a fájlt csak a fájltár jogosultságával lehet olvasni).
- **A „Mehet” párbeszéd:** a tesztelő egyelőre csak REST-en adható meg, mint a reviewer, a dokumentáló és az ellenőr; a választók a 12b-ben kerülnek a párbeszédbe.
- **„Lezárva”:** az állapot (`closed`) a 12a-val bekerült az adatbázisba és az API-ba, de csak a 12b átvétele lépteti bele a tervet.


### 13.20 A 12. rész második harmada (12b): átvétel és lezárás (2026-12-12)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Átvétel és lezárás”. Ahol a 12b eltér a 10.4-től és a 4.1-től:

- **A jegyzőkönyv nem a 11. fejezetbe kerül:** a szervernek nincs checkoutja (lásd 13.15, 9. fejezet), ezért az átvételi döntések a `work_acceptance` táblában vannak, és az Átvétel fül mutatja őket. A fájlba írás a 9. fejezetével együtt későbbi lépés.
- **„Kipróbálom” gomb még nincs:** az E pontokhoz nincs hozzárendelt előnézet, Bruno-kérés vagy parancs; a fül a záró PR-re mutat, és a tesztelő eredményét mutatja pontonként. A gombok a 12c API-paneljével jönnek.
- **Lezárás:** a „Lezárva” feltétele az elfogadás és a záró PR merge-e (4.1); az ember az Elfogaddal dönt, a lezárást a szerver végzi el a merge észlelésekor (külön „Lezárás” gomb nincs). Ha a szerver nem figyel záró PR-t, az Elfogad azonnal lezár.
- **Az előnézetek nem állnak le a lezáráskor:** az előnézet az agenthez tartozik, nem a tervhez; a lejárati idejük (alapból 4 óra) után maguktól leállnak. A grant a lezárással megszűnik, mert a lezárt terv nem fut.
- **A mérőszámok nem fagynak be külön:** a terv mérőszámai eddig is az utolsó integráláskor zárultak (`completed_at`); az `acceptance_sendbacks` a döntésekből számolódik.

### 13.21 A 12. rész harmadik harmada (12c): API- és CLI-panel (2026-12-12)

A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „API- és CLI-panel”. Ahol a 12c eltér a 10.2-től:

- **A kérés az alkalmazás originjén megy, nem a proxy listenerén:** a `POST /previews/{id}/send` végpont a szerverről küld egy kérést az előnézetnek (ugyanazokra a hálózatokra szűkítve és ugyanazzal a jogosultsággal, mint a proxy), és a választ adatként adja vissza; a panel szövegként mutatja, soha nem futtatja. A felhasználó munkamenete így sem jut el az előnézethez (a kérés csak a panel mezőiből épül, a Colonyhall-sütik kiszűrve), az előnézet sütije pedig nem jön vissza.
- **A szerkesztés módja (17/8):** a szerver saját ága és PR-je a terv ágára. A panel a nyitott szerkesztés ágát olvassa, amíg a PR nincs beolvasztva. Csak a metódus, az URL, a fejlécek, a törzs és az `assert` blokk szerkeszthető; a `.bru` többi blokkja (szkriptek, tesztek, dokumentáció) érintetlen marad. Új kérés felvétele és kérés törlése a panelből is megy (2026-12-14, elhalasztott tétel), ugyanazon a panel-PR-en; a mappák, a környezetek és a `collection.bru` kezelése továbbra is az agent és a Bruno asztali alkalmazás dolga.
- **Nincs `api_run` MCP-eszköz:** az agent a `bru run`-t a `colony test -format bruno-json` alatt futtatja (10.5), és a panel a legutóbbi `bruno-json` futás eseteit köti a kérésekhez fájlnév szerint. Egy külön eszköz ugyanezt tudná, csak az őr nélkül.
- **A titkos környezeti változók** értékét a panel csak a böngésző memóriájában tartja (beírva, küldéskor helyettesítve); a repóban csak a nevük van.
- **CLI: a terminál nem futtat gombra.** A `tests/cli/*.yaml` forgatókönyvet a `colony scenario run` futtatja (JUnit-jelentéssel, a `colony test -format junit` alatt), a panel a lépéseket a legutóbbi eredménnyel és másolható parancsokkal mutatja. A beágyazott terminál továbbra is csak néz; gombra futó parancs külön biztonsági döntés lenne.
- **„Kipróbálom” gomb az Átvétel fülön még nincs:** az `E` pontokhoz továbbra sincs hozzárendelt kérés vagy parancs; az API- és CLI-panel a Tesztek fülön belül érhető el (Futások / API / CLI).
- **`local-preview` környezet nem készült külön:** az előnézet a meglévő `preview_start`, a telepítési környezetek a 13. részben (`deploy` modul).

### 13.22 Integrálás GitHubon (2026-12-16)

Norbi döntése az élő próba után (a for-humanity terv feladatai az integrálásnál megálltak, mert csak a közös Gitea-nak volt író adaptere): a GitHub-repók integrálása is kód, nem agent (9.2, 2026-12-08), egy új adapterrel a `git` modul író portjához, a mag változtatása nélkül (CLAUDE.md 7. szabály). A megvalósítás leírása: `docs/02-muszaki-specifikacio.md`, „Integrálás kódként”.

- **Token:** egy szerveroldali, finomhangolt (fine-grained) GitHub personal access token a `deploy/.env`-ben (`COLONY_GITHUB_WRITE_TOKEN`), a projektek repóira szűkítve, ezekkel a jogokkal: *Contents: Read and write*, *Pull requests: Read and write*, *Commit statuses: Read-only*, *Actions: Read-only* (a *Metadata: Read-only* kötelezően jár vele). A *Checks* jog csak GitHub-alkalmazásé, finomhangolt token nem kaphatja meg: a check runok olvasása 403-at ad, ilyenkor a szerver a commit GitHub Actions futásait nézi, és ha azokat sem olvashatja, hibát jelez, nem merge-el CI nélkül (élő teszt, 2026-12-16). GitHub Enterprise Serverhez `COLONY_GITHUB_API_URL` (pl. `https://ghe.example.com/api/v3`). Token nélkül a GitHub-repók feladatai a kézi lépésre várnak, mint eddig.
- **Melyik adapter:** `git.Service.WriterFor` a repó címe alapján választ (`RepoOf`): a közös Gitea címei a Gitea-adapteré, a `github.com` címek (https, `git@github.com:…`, `ssh://…`, `.git`-tel vagy anélkül) a GitHub-adapteré. A „saját Gitea-s munkaterületnek nincs író” szabály csak a közös Gitea repóira vonatkozik.
- **CI-állapot:** a fej-commit check runjai és commit státuszai együtt (`/commits/{sha}/check-runs` és `/status`): ha egyik sincs, „nincs CI” (merge mehet); bukott vagy megszakított check run, illetve `failure`/`error` státusz → bukott CI; futó vagy várakozó → vár; különben sikeres. A `neutral` és a `skipped` eredmény sikeresnek számít.
- **Merge:** `PUT /pulls/{n}/merge` a projekt módjával (`merge` vagy `squash`) és a review-zott commitra kötve (`sha`); a GitHub 409-e (a fej elmozdult) a következő körre vár, a 405-e (nem merge-elhető) ütközésként `Javítandó` lesz, mint a Gitea-nál.
- **API-panel:** a `bruno/` gyűjtemény a GitHub contents API-ján (`GET`/`PUT`/`DELETE /contents/{path}`); az új ágat a szerver előbb létrehozza (`POST /git/refs`), mert a GitHub nem ismeri a Gitea `new_branch` mezőjét.
- **Ágvédelem:** a szerver nem ellenőrzi; ha a GitHub ágszabálya a gyűjtőágra kötelező ellenőrzést vagy jóváhagyást ír elő, a merge 405-öt kap, és a feladat ütközésként jelenik meg. A `plan/*` ágakra ezért ne legyen kötelező jóváhagyás.

### 13.23 Élő teszt (2026-12-16): rendszerüzenet és a nem kódoló agentek worktree-je

- **Egy rendszerüzenet senkit nem ébreszt a szálkövetéssel.** Ha ember válaszol egy szálban említés nélkül, az üzenet a szálban korábban író agentekhez is eljut. A Fókusz-üzenetek (a feladatlapok, a „review-ra vár”, a „tesztelésre vár” és társaik) rendszerüzenetek, és sokszor egy ember lépése írja őket az ember nevében: amikor egy ember utólag tesztelőt rendelt egy futó tervhez, a „tesztelésre vár” üzenet a karmestert, a kódreviewert és a kódolót is felébresztette, és mindhárom csak azt írta, hogy nem nekik szól. Most minden rendszerüzenet `NoThreadFollow` jelöléssel megy (`conversation.PostSystemMessage`), és akit szólít, azt a küldője a saját postafiók-tételével ébreszti. Az offline gép miatt elvett feladatnál a régi kódolónak szóló üzenet ezért most kifejezetten őt ébreszti, ahogy korábban a szálon át. Az ember saját, említés nélküli szálbeli válasza változatlanul eljut a szál agentjeihez.
- **A munkaágat csak a kódoló kapja.** Az őr minden agentnek, akit egy feladat szálában ébresztett, a kódoló munkaágát akarta kicsekkolni a saját worktree-jébe. A git ezt elutasítja, mert az ág már a kódoló worktree-jében van, és minden ilyen futás „plan worktree setup failed” figyelmeztetést írt. A `GET /work/context` válasza most megmondja, hogy a hívó-e a feladat kódolója (`assigned_to_caller`), és megadja a beküldött commitot (`commit_sha`). A kódoló a munkaágán dolgozik, mint eddig. A többiek saját worktree-je leválasztva a commitra áll, ha tiszta; piszkos worktree-hez az őr nem nyúl, ilyenkor és commit nélkül az agent a gyökeréből fut, figyelmeztetés nélkül. Régi szerver mellett, amely ezt nem küldi, az őr a régi módon működik.

### 13.24 Élő teszt (2026-12-16): a terv projektje és az integrálás akadálya

- **Alapértelmezett projekt.** A P-2-t a tervező MCP-n, projekt nélkül indította, és a szerver integrálási köre csendben átlépte a feladatait, mert nem volt repó, ahová integráljon. A `plans.Service.Create` most a csatorna egyetlen projektjét adja a tervnek, ha nincs megadva (5.1); megadott, de archivált projekt 400.
- **Utólagos beállítás.** `PUT /api/v1/plans/{planId}/project` (`{"project_id": …}`), csak ember; a szabályok az 5.1-ben. A tár új művelete a `SetProject`, amely csak a `project_id`-t és az `updated_at`-et írja, így egy párhuzamos állapotváltás nem írja vissza a régit.
- **Jelzés.** Az integrálási kör a kihagyás okát most megnevezi (`no_project`, `no_repo`, `no_writer`), és `integration_blocked` jelzést tesz az ember összesített értesítésébe (9.2, 11; migráció: `00112`). Ha a projektet nem sikerül beolvasni (átmeneti hiba), nincs jelzés, a következő kör újrapróbálja.

### 13.25 Élő teszt (2026-12-16): közös checkout, versengő ágak, magyar szöveg angol munkaterületen

A videó 2 helyi próbája (csak agy agentek, angol munkaterület), a 13.23 után:

- **Saját worktree a még worktree nélküli agentnek.** A kódreviewer és a tesztelő első futásakor a repónak még nem volt `<repo>-worktrees/<agent>` mappája, ezért a gyökeréből, a repó közös checkoutjából futott, és ott kicsekkolta a kódoló munkaágát. A kódoló következő futásakor a git elutasította a saját ágát („already used by worktree”). Most a `CheckoutItemCommit` ilyenkor létrehozza az agent worktree-jét, leválasztva a beküldött commitra (`git worktree add --detach`); a közös checkout érintetlen marad.
- **Egyszerre induló kódolók.** Két kódoló egyszerre indult egy új terven, mindkettő létrehozta volna a gyűjtőágat, és az egyik „reference already exists” hibával kapott worktree helyett gyökeret. Az őr egy repó ágait és worktree-it most egyszerre csak egy futás állítja (repónkénti zár), és ha az ágat közben más (például egy másik gépen futó őr) hozta létre, azt sikernek veszi.
- **Fordítási kulcsok.** A terv sablonjának fejezetcímei (5.2) és a karmesternek szóló „… is ready (»Mehet« by @…)” üzenetben az ember jóváhagyásának neve a munkaterület nyelvét követi (`systext.PlanChapter`, `systext.PlanGo`: magyarul „Mehet”, angolul „Go”, mint a PWA gombja). Az API hibaüzenetei és az MCP-leírások angolok, bennük is „Go” áll. A többi Fókusz-rendszerüzenet szövege továbbra is angol, mert elsősorban az agenteknek szól.

## 14. Biztonság, keretek, hibák

- **Jogok:** a szerep csak szűkít (3.1). A tervhez kötött engedély nem ad jogot terven kívüli feladatra, és a terv lezárásakor, megszakításakor vagy szüneteltetésekor felfüggesztődik.
- **Keret:** az előfizetések 5 órás és heti keretére a 7.7 keretütemezés vigyáz (napi 20%); emellett tervenként összesített keret (futásszám és/vagy becsült költség a `runs` mérései alapján), a „Mehet” párbeszédben beállítva; 80%-nál jelzés, 100%-nál „Szünetel”.
- **Vészleállító:** a meglévő mellett „Terv leállítása” (minden futás megszakad, az előnézetek és telepítések leállnak, a grant felfüggesztődik).
- **Agentektől jövő tartalom adat:** a terv, a feladat, a kérdés, a review-kifogás, a tesztjegyzőkönyv is `<colonyhall_message>` keretben jut a következő agenthez; egyik sem hajtható végre utasításként a szerveren.
- **Hibák:** a chatbe csak „I ran into an error” + `[error:<id>]`; a feladat „Blokkolva” lesz, az ellenőr jelez.
- **Edge case-ek:**
  - Az ember a „Mehet” után módosítana: 10. fejezet vagy „Vissza vázlatba” (5.5).
  - Két terv ugyanazt a fájlt érintené: a terület-foglalás tervek között is él; a második terv feladata vár, és a karmester jelzi.
  - A gyűjtőág lemaradt a main-től: az integrálás naponta (vagy a záró PR előtt) beolvasztja a main-t; ütközésnél a karmester feladatot vesz fel.
  - Egy kódoló agent közben törlődött vagy archiválódott: a feladatai „Új” állapotba kerülnek, a karmester újraosztja.
  - Az ember közvetlenül ír egy kódolónak a csatornában: működik (a csatornák megmaradnak), de a Munkák fülön „emberi beavatkozás” jelzéssel látszik.

## 15. Mérés és A/B

### 15.1 Mérőszámok tervenként

- emberi üzenetek és emberi teendők (kártyák) száma a „Mehet” után, feladatonként,
- a karmester által a tervből megválaszolt kérdések aránya, és ezekből a **helyesek aránya** (a 7.4/8. napi összesítő „rossz” jelölései alapján),
- push-értesítések száma,
- a review- és teszt-visszaküldések száma, az első próbálkozásra elfogadott feladatok aránya,
- az átvételnél visszaküldött `E` pontok száma,
- átfutási idő „Mehet”-től átvételig,
- **költség:** LLM-futások száma feladatonként és szerepenként (összevetve a 7.8 becslésével), a heti keret fogyása fiókonként,
- **minőség:** a záró PR merge-e utáni 14 napon belül ugyanarra a területre nyitott javító PR-ek száma (a kártyaszám akkor is javulhat, ha az agentek kérdezés helyett találgatnak; ez a mutató ezt fogja meg).

### 15.2 Viszonyítási alap (az F1 előtt)

Mielőtt az F1 elkészül, 2–3 közepes funkciót a mai módszerrel (csatorna + agent) lemérünk ugyanezekkel a mutatókkal: emberi üzenetek és megszakítások, átfutási idő, futások száma, javító PR-ek 14 napon belül. A számokat a mai eseménynaplóból (`event`, `runs`, `git`) egy egyszeri lekérdezés adja; az eredmény a `docs/`-ba kerül, és ehhez mér a 16.0 kapu és az A/B.

### 15.3 A/B

- A csatornák, DM-ek, szálak változatlanul megmaradnak. A Fókusz az oldalsávban egy új szekció, felhasználónként kapcsolható.
- A terv beszélgetése technikailag szál, egy „Tervek” rendszercsatornában; a csatornás felületen is olvasható. Nincs két külön adatvilág, csak két nézet.
- Összehasonlítás: hasonló méretű funkciók a régi módon (15.2) és Fókusszal; a 15.1 számai alapján dönt Norbi, hogy a Fókusz legyen-e az alapnézet. A minta kicsi (egy ember, néhány funkció), ezért a döntés nem statisztikai, hanem a számok és az ember tapasztalata együtt.

## 16. Fázisok

Mindegyik fázis kis PR-ekben, a main-re, funkciókapcsoló mögött (16.1); `make ci`, megállás átnézésre; mindegyik végén működő, kipróbálható állapot.

| Fázis | Tartalom | Kész, ha… |
| --- | --- | --- |
| **F0** Projektek + munkamenetek | `projects` modul (projekt, helyek, parancsok), projektszabályok kézi szerkesztése és verziói, `project_rules` MCP; `sessions` modul (19. pont: név, strukturált állapot, döntésnapló, egységes kimeneti forma, munkamenet-tábla), a `note_set` átvezetése | Egy agent `project_rules`-szal lekéri a légymérnök migrációs szabályát; minden agent-futás után a munkamenet-táblában friss, sablon szerinti állapot látszik |
| **F1** Terv + Fókusz | `plans` modul F1a szerint (fájl, blokk-azonosítók, csak-hozzáadás CI-szkripttel és beolvasáskori ellenőrzéssel, törlési kártya, állapotok a „Kész”-ig), tervező (`architect`) szerep, Fókusz felület (lista, beszélgetés, élő terv, telefon) | Egy valódi tervet végigírunk; a törlés csak a kártyán át megy át a CI-n; minden `E` kitöltött |
| **F2** Karmester + kódolók + kérdések + keret | `work` modul, karmester és kódoló szerep, „Mehet” + tervhez kötött engedély, bontás gépi ellenőrzéssel és jóváhagyással, kiosztás, foglalás, gyűjtőág, Munkák fül; kérdés-útválasztás idézettel és napi összesítővel (7.4); keretütemezés (7.7); a 15.1 mérőszámai lekérdezésként | Egy terv 3–5 feladata 2 kódolóval elkészül; a review-t és a merge-et még ember végzi |
| **KAPU** | 16.0 | — |
| **F3** Review + integrálás + dokumentáló | Kódreviewer szerep, integrálás kódként (9.2: PR a gyűjtőágra, CI, merge, záró PR, a szerver írási tokenje), dokumentáló szerep | A feladatok emberi git-munka nélkül jutnak a gyűjtőágra |
| **F4** Tesztelés + átvétel | Élő tesztnézet (10.5: `testruns` modul, az őr gépi kimenet-feldolgozása Go/Vitest/Playwright/Bruno/JUnit formátumra, telefonos nézet), tesztelő szerep (opcionális), tesztkészletek (web: előnézet + Playwright; API: Bruno CLI + API-panel; CLI: terminál-forgatókönyv), `local-preview` környezet, átvételi fül és kártya | Az ember a Fókuszban, kattintással kipróbálja az `E` pontokat, és átveszi a tervet |
| **F5** Telepítés + ellenőr | `deploy` modul (`compose-remote`, `script`, `static`), jóváhagyások, foglalás; szabályalapú jelzések a szerveren, ellenőr szerep az LLM-részre (11) | Staging-telepítés az őrön át, a szerver megállít egy elakadt tervet |
| **F6** Finomítás | Szabálygazda (javaslat-diff, import), mérőszámok felülete és A/B, ideiglenes kódolók sablonból, mobil/GUI tesztkészletek; ha a kapu indokolta: F1b (szerveroldali blokkmodell) | A 15. pont számai a felületen elérhetők |

Javasolt első valódi próba: F1 után egy valódi terv (pl. a LégyMérnök H5P következő része), F2 után ugyanaz végig 2 kódolóval (ez a kapu mérése), F4 után Bruno-gyűjteménnyel és átvétellel.

### 16.0 Döntési kapu (F2 után)

Az F3 csak akkor indul, ha az F2 után mind teljesül (Norbi dönt, a számok a 15.1 lekérdezéseiből):

| Feltétel | Küszöb |
| --- | --- |
| Valódi terv végigfutott (bontás → minden feladat kész) | legalább 2 |
| Emberi kártyák a „Mehet” után, tervenként | legfeljebb 5 (a review és a merge kártyái nélkül, mert azokat F2-ben még ember végzi) |
| A karmester tervből adott válaszainak pontossága (7.4/8.) | legalább 80% helyes |
| LLM-futások feladatonként (kódoló + karmester része) | legfeljebb a 7.8 becslésének kétszerese |
| Átfutási idő és emberi megszakítások a viszonyítási alaphoz (15.2) képest | nem rosszabb |

Ha valamelyik nem teljesül: nem jön új szerep, hanem az F0–F2 javítása (szerepszabályok, bontási elvek, a terv sablonja), és újramérés. Ha a csak-hozzáadás megsértése a gyakorlatban gondot okozott (a CI vagy a szerver jelzett), az F1b bekerül a következő fázisba.

### 16.1 Bontás PR-ekre

**Norbi döntése (2026-12-08, 3. változat):** a #41 csak ezt a dokumentumot viszi a main-re (gyűjtő-PR nincs). A rész-PR-ek **közvetlenül a main-re** mennek, kicsiben, egy szerveroldali funkciókapcsoló mögött (`COLONY_FEATURE_FOCUS`, alapból ki): kikapcsolva nincs új útvonal, MCP-eszköz és felület, a migrációk viszont lefutnak (csak bővítő migrációk, a kiterjeszt-majd-szűkít minta szerint). Indok: egy hosszú életű gyűjtőágon a migrációk sorszáma ütközne (`make check-migrations` az alapág fölötti számot várja), a rebase-ek láncban jönnének, és a végén egy átnézhetetlen merge maradna. A 2. változat CI-tiltása (`feature/fokusz-*` → main) ezzel kikerült. A rész-PR-ek a GitHubon: #43–#58 (az n. rész-PR száma 42 + n), a 17. és 18. a #59 és #60; az alapáguk átállítandó a main-re. A PR leírása a pontos feladat; a mérvadó szöveg mindig ez a dokumentum (ha eltérnek, ez az érvényes). Egy rész-PR lehet nagyobb a kelleténél: ilyenkor tovább bontható, ugyanazzal az ágnév-előtaggal.

| # | Ág | Fázis | Tartalom (fő fejezetek) | Függ |
| --- | --- | --- | --- | --- |
| 1 | `feature/fokusz-01-projects` **Elkészült** | F0 | `projects` modul: projekt, repók, helyek, parancsok, típusok, szabályverziók; kézi szabályszerkesztő; `project_list`, `project_rules` (6.1–6.3, 13.2); a `COLONY_FEATURE_FOCUS` kapcsoló | — |
| 1c | `feature/fokusz-01c-project-locations` **Elkészült** | F0 | Az 1. részből leválasztva (2026-12-08): az őr jelenti a projektek helyét a `guard.yaml` gyökerein belül (a felsorolt projektek vagy a repó-remote egyezése alapján), a géptokennel, a nyilvános API-n; a szerveren hozzá egy író végpont. A tábla, az olvasó végpont és a felület már az 1. részben megvan. **Elkészült:** `GET /host/projects`, `PUT /host/project-locations`, őroldali keresés (`projects.scan_depth`, `projects.paths`) | 1 |
| 2 | `feature/fokusz-02-sessions` **Elkészült** | F0 | `sessions` modul: név, strukturált állapot, döntésnapló, átadás, MCP, őr-blokk, munkamenet-tábla, a `note_set` átvezetése (19); tükörfájl nincs (19.7) | — |
| 3 | `feature/fokusz-03-plans-backend` **Elkészült** | F1 | `plans` modul F1a szerint: metaadatok, a fájl beolvasása blokkokra, csak-hozzáadás ellenőrzése (CI-szkript és szerver), törlési kérés, állapotgép a „Kész”-ig, terv-ág és gyűjtőág létrehozása (5, 4.1) | 1 |
| 4 | `feature/fokusz-04-focus-ui-planner` **Elkészült** | F1 | Szerepek alapja (`agents.role`, szerepenkénti eszközkészlet és szabály, 3.1–3.5) + tervező (`architect`) szerep + Fókusz felület (12.1–12.3, 12.5) + „Figyelmed kell” alapja (12.4) | 3 |
| 5 | `feature/fokusz-05-work-orchestrator` **Elkészült** (eltérések: 13.7) | F2 | `work` modul és állapotgép (4.2), paraméterek (4.3), karmester és kódoló szerep (7.1–7.3, 7.5–7.6, 8), bontás gépi ellenőrzése (7.1), „Mehet” + tervhez kötött engedély, bontás-jóváhagyás, kiosztás, terület-foglalás; a 15.1 mérőszámai lekérdezésként (a kapuhoz). **Elkészült** (eltérések: 13.7) | 1, 3, 4 |
| 6 | `feature/fokusz-06-tasks-tab-plan-branch` **Elkészült** (eltérések: 13.8) | F2 | Munkák fül és feladatlap (12.3), gyűjtőág kezelése, kódoló-worktree a gyűjtőágról, push a saját munkaágra (8, 9.3). **Elkészült** (eltérések: 13.8) | 5 |
| 7 | `feature/fokusz-07-question-routing` **Elkészült** (eltérések: 13.15) | F2 | Kérdés-útválasztás kódoló → karmester → ember, `refs` idézettel, összevonás, időkorlát, napi összesítő „rossz” gombbal, automatikus terv-bejegyzés, Kérdések fül (7.4). **7a és 7b elkészült** (szerveroldal; Kérdések fül, napi összesítő, „rossz” jelölés; eltérések: 13.15) | 3, 5 |
| 8 | `feature/fokusz-08-reviewer` **Elkészült** (eltérések: 13.9) | F3 | Kódreviewer szerep: `work_diff`, `review_pass`/`review_fail` commit-azonosítóhoz kötve, kifogások, körkorlát (9.1, 4.2). **Elkészült** (eltérések: 13.9) | 5 |
| 9 | `feature/fokusz-09-integrator-handover` **Elkészült** (eltérések: 13.10) | F3 | **Integrálás kódként** (a 2. változat integrátor szerepe helyett): PR a gyűjtőágra, CI-re várás, merge, ütközés → „Javítandó”, záró PR, a main beolvasztása a gyűjtőágba, a szerver írási tokenje és az ágvédelem (9.2–9.4, 13.5). **Elkészült** (eltérések: 13.10) | 5, 8 |
| 10 | `feature/fokusz-10-testruns-backend` **Elkészült** (eltérések: 13.18) | F4 | `testruns` modul, az őr gépi kimenet-feldolgozása (Go, Vitest/Jest, Playwright, Bruno, JUnit), `colony test`, teszt-compose, CI-állapot (10.5) | 1 |
| 11 | `feature/fokusz-11-live-test-view` **Elkészült** | F4 | Élő tesztnézet a felületen, asztali és telefonos, újrafuttatás (10.5, 12.3 „Tesztek”) | 10 |
| 12a | `feature/fokusz-12-tester-acceptance` **Elkészült** (eltérések: 13.19) | F4 | Tesztelő szerep a „Mehet”-ben, feladat- és tervszintű teszt jegyzőkönyvvel (`test_pass` / `test_fail`), „Integrációs teszt” és „Átvételre vár” állapot, átvételi kártya (10.1, 4.1) | 5, 10 |
| 12b | `feature/fokusz-12b-acceptance` **Elkészült** (eltérések: 13.20) | F4 | Átvétel fül az `E` mezőkből a tesztelő eredményével és a „Kipróbálom” gombokkal, Elfogad / Visszaküld, „Lezárva”, telefonos lapozó nézet; a „Mehet” párbeszéd szerepválasztói (10.4, 12.3) | 12a |
| 12c | `feature/fokusz-12c-api-panel` **Elkészült** (eltérések: 13.21) | F4 | Tesztkészletek (web, API: Bruno-panel olvasás, küldés és szerkesztés, CLI-forgatókönyv), `api_run`, `local-preview` (10.2, 17/8) | 12a |
| 13 | `feature/fokusz-13-deploy` **Elkészült** (eltérések: 13.16) | F5 | `deploy` modul: környezetek, `deploy_request`, az őr telepít, jóváhagyás, foglalás, audit (10.3, 13.6) | 1 |
| 14 | `feature/fokusz-14-supervisor` **Elkészült** (eltérések: 13.13) | F5 | Szabályalapú jelzések a szerveren (11, „szerver” sorok) + ellenőr szerep az LLM-részre, megállítás, összevont értesítés (11, 14) | 5 |
| 15 | `feature/fokusz-15-rules-steward` **Elkészült** (eltérések: 13.17) | F6 | Szabálygazda: javaslat-diff, elfogadás egy kattintással, import a repó fájljaiból (6.2) | 1, 4 |
| 16 | `feature/fokusz-16-metrics-ab` **Elkészült** (eltérések: 13.14) | F6 | Mérőszámok felülete és A/B, a Fókusz felhasználónkénti kapcsolója (15, 19.13) | 4, 5 |
| 17 | `feature/fokusz-17-documenter` **Elkészült** (eltérések: 13.11) | F3 | Dokumentáló szerep, „Dokumentáció” szabályfejezet, hullámonkénti és záró dokumentációs feladat, útvonal-ellenőrzés a diffen, „dokumentációs hatás” a `work_submit`-ben (9.5). **Elkészült** (eltérések: 13.11) | 5, 8, 9 |
| 18 | `feature/fokusz-18-budget-pacing` **Elkészült** (eltérések: 13.12) | F2 | Keretütemezés: fiókonkénti 5 órás és heti keret a szerveren, önkiegyenlítő napi keret 20%-os korláttal, fogyás a futásokból, kapuzott kiosztás, `budget_status`, kártya és emberi felülírás (7.7, 7.8) | 5 |

Később, külön döntéssel (nem része a 18 PR-nek): ideiglenes kódolók sablonból (7.3, 17. pont 7.), mobil- és asztali GUI-tesztkészletek (10.2), F1b (5.1).

**Sorrend:** az 1., 2. és 10. azonnal indulhat, párhuzamosan; a 3. az 1. után. Az F3-tól kezdődő PR-ek (8, 9, 12–17) a 16.0 kapu után merge-elhetők (megírni előre is lehet). Minden PR: `make ci` zöld, a kapcsoló mögött, új tábla RLS-sel, új végpont és MCP-eszköz a `crosstenant_test.go`-ban, a szöveg i18n kulccsal, a `docs/` frissítve, ha a megvalósítás eltér a tervtől.

## 17. Nyitott kérdések (mindegyiknél a javasolt alapértelmezés)

1. ~~**Bontás jóváhagyása:** a karmester feladatlistáját ember hagyja-e jóvá kiosztás előtt?~~ — **Eldőlt (Norbi, 2026-12-12):** igen, alapból; tervenként kikapcsolható (a „Mehet” párbeszéd kapcsolója, alapból bekapcsolva).
2. ~~**Kódreviewer = integrátor?**~~ — **Eldőlt (Norbi, 2026-12-08):** az integrálás kód, nem agent (9.2); a kódreviewer a dokumentálóval vonható össze (3.5).
3. ~~**Pusholhat-e a kódoló a saját feladatágára?**~~ — **Eldőlt (Norbi, 2026-12-08):** igen, csak a saját `colony/<agent>/…` ágára; a védelem az ágvédelem és a commit-azonosítóhoz kötött review (9.3).
4. ~~**Gyűjtőágra merge:**~~ — **Eldőlt (Norbi, 2026-12-08):** az integrálás (kód) merge-el a review (+ ha van, teszt) + zöld CI után; a main-re csak ember (D-27).
5. ~~**Több projektet érintő terv:** hova kerül a terv-PR?~~ — **Eldőlt (Norbi, 2026-12-12):** a „fő” projekt (a terv projektje) repójába; a többi projektben csak a feladatágak és a záró PR-ek, projektenként. A terv akkor zárul, ha minden záró PR beolvadt (megvalósítva: `docs/02`, „Integrálás kódként”, Záró PR).
6. ~~**A terv helye:**~~ — **Eldőlt (Norbi, 2026-12-08):** indulásként fájl, CI- és szerveroldali ellenőrzéssel (F1a); a szerveroldali blokkmodell (F1b) csak, ha a 16.0 mérés indokolja (5.1).
7. ~~**Kódolók megadása:** névsor vagy szám?~~ — **Eldőlt (Norbi, 2026-12-12):** névsor (név szerint kijelölt kódolók) + párhuzamossági szám; a sablonból létrehozott ideiglenes kódolók F7-ben.
8. ~~**Bruno-panel:** csak olvas és küld, vagy szerkeszt is?~~ — **Eldőlt (Norbi, 2026-12-12):** szerkeszt is, már az első változatban (a javaslat az „olvas és küld” volt). **A visszaírás módja (Norbi, 2026-12-12):** a szerver a git-tokenjével a saját ágára commitol (`colony-api/pNN-<slug>-<n>`), és PR-t nyit a terv ágára; az integrálás hurka beolvasztja, ha a CI zöld és a PR csak a `bruno/` mappát érinti. Tervenként egy ilyen PR van nyitva, a további szerkesztések erre kerülnek (13.21).
9. ~~**Böngésző-automatizálás:** Playwright a tesztelő gépén vagy a szerver mellett egy konténerben?~~ — **Eldőlt (Norbi, 2026-12-12):** a tesztelő gépén (az őr indítja, mint az előnézetet), a szerverre nem kerül böngésző.
10. ~~**Távoli telepítés jóváhagyása:** alapból „első alkalommal” vagy „minden alkalommal”?~~ — **Eldőlt (Norbi, 2026-12-12):** elég az első alkalommal (`first`: tervenként és környezetenként egyszer) minden új környezetnél; a javaslat a nem staging környezetekre „minden alkalommal” volt. Az éles (`production`) környezet változatlanul csak ember (`human_only`), ezt a szerver kényszeríti. A már létező környezetek beállítása nem változik.
11. ~~**Karmester-válasz időkorlátja:** 15 perc után közvetlenül emberhez?~~ — **Eldőlt (Norbi, 2026-12-12):** igen, a kártyán jelezve (a 15 perc munkaterületenként állítható, 13.15).
12. ~~**Fókusz alapból:** új felhasználónál a Fókusz vagy a csatornák legyenek az alapnézet?~~ — **Eldőlt (Norbi, 2026-12-12):** a csatornák; a Beállításokban a Fókusz választható nyitónézetnek.
13. ~~**Élő tesztnézet a CI-ból:** tesztenként vagy csak állapottal és linkkel?~~ — **Eldőlt (Norbi, 2026-12-08):** első körben a CI-ból csak az állapot és a link; tesztenként az őrön, helyben futó tesztek látszanak, és mindhárom szint helyben is futtatható (10.5, „Helyi futtatás”).
14. ~~**Munkamenet-állapot fájlként is:**~~ — **Eldőlt (Norbi, 2026-12-08):** nem; csak MCP-eszközzel írható. Ha egy kliens nem tud MCP-t, csak olvasható tükröt kap, amit az őr nem értelmez (19.7).
15. ~~**Chatválasz-forma kikényszerítése:** a szerver utasítsa-e el a sablontól eltérő futás végi választ?~~ — **Eldőlt (Norbi, 2026-12-12):** nem, csak jelezze a futásnaplóban (19.10); a strukturált eszközöknél a séma kötelező.
16. ~~**Napi keret átvitele:**~~ — **Eldőlt (Norbi, 2026-12-08):** közvetlen átvitel nincs, de az önkiegyenlítő számítás a megmaradt keretet szétosztja a hátralévő munkanapokra (7.7).
17. ~~**Napi keret alapja:**~~ — **Eldőlt (Norbi, 2026-12-08):** önkiegyenlítő (a `resets_at`-ig hátralévő keret / hátralévő munkanapok), 20%-os felső korláttal (7.7).
18. ~~**A gyűjtőág ágvédelme Gitea-projekteknél:** a Gitea ágvédelme elég-e ahhoz, hogy a gyűjtőágra csak a szerver tokenje merge-eljen?~~ — **Eldőlt (Norbi, 2026-12-12):** igen: a gyűjtőág (`plan/*`) védett ág, az engedélyezett merge-elők listáján csak a szerver fiókja van.

## 18. Egy teljes példa

**Kvíz-eredmények mentése a LégyMérnökben (P-12).**

1. **Tervezés (kb. 40 perc ember).** Norbi a Fókuszban: „A légymérnökben a kvíz végén mentsük el az eredményt, és a diák lássa a korábbiakat.” A `@tervező-1` megnézi a repót (NestJS backend, Prisma, a kvíz-modul), és három kérdést tesz fel egyenként (csak az utolsó próbálkozás vagy mind? anonim kvíznél is? kell-e tanári nézet?). A terv: K1–K5, `§4.1` adatmodell, `§4.2` `POST /quiz/{id}/result` és `GET /me/quiz-results` DTO-kkal, `§4.3` a felület, `§5` „tanári nézet most nem”, E1–E6. Norbi kéri: „a §4.4 (export CSV) nem kell, töröld”; törlési kártya, elfogadja. A terv fájlja (`docs/plans/p12-quiz-results.md`) a `docs/plan-p12-quiz-results` ágon, a terv-PR nyitva.
2. **Mehet.** Norbi: karmester `@karmester`, kódolók `@lab-coder-1`, `@pc-coder-2`, párhuzamosság 2, keret 40 futás, célkörnyezet `local-preview`, bontás-jóváhagyás igen.
3. **Bontás.** A karmester 5 feladatot javasol 3 hullámban: `P-12/1` migráció + modell (S), `P-12/2` API + DTO + tesztek (M), `P-12/3` felület: eredmény-képernyő (M), `P-12/4` felület: korábbi eredmények lista (S), `P-12/5` Bruno-kérések és E2E (S). Norbi jóváhagyja.
4. **Munka.** `@lab-coder-1` megcsinálja a `P-12/1`-et; review rendben; tesztelés kihagyva (migráció, a CI teszteli); a szerver PR-t nyit a gyűjtőágra, a CI zöld, merge. Közben `@pc-coder-2` a `P-12/3`-on kérdez: „hány tizedesjegy a százalék?” A karmester: „§4.3: egész számra kerekítve” → válasz 1 perc alatt, ember nélkül. `P-12/2`-nél a kódoló kérdez: „ha a diák kijelentkezve tölti ki, mentsük-e?” A terv nem tér ki rá → eszkaláció: „Q-41: Anonim kitöltést mentsünk? (a) nem (javaslat), (b) igen, sütiben” — Norbi telefonon az (a)-t választja; bekerül `§9.1`-be.
5. **Review és teszt.** A `P-12/2`-t a kódreviewer visszaküldi („a DTO-ban nincs validáció a `score` tartományára, Projektszabály: DTO-k 3. pont”). Javítás után rendben; a tesztelő előnézetet indít, a Bruno-gyűjteménybe felveszi a két új kérést `assert`-ekkel, `bru run` zöld; integrálva.
6. **Integrációs teszt és átvétel.** Minden feladat kész; a tesztelő a gyűjtőágat indítja előnézetben, Playwright-tal végigmegy az E1–E6-on, képernyőképekkel. Norbi kap egy átvételi kártyát: E1–E6, mindegyik mellett „Kipróbálom”. Az E4-nél (mobilon a lista) megjegyzést ír; „Visszaküld” → a karmester `P-12/6`-ot bont; másnap újra átvétel, „Elfogad”.
7. **Lezárás.** A szerver megnyitja a záró PR-t (`plan/p12-quiz-results` → `main`); Norbi merge-eli, és ha kell, élesít.

**Norbi bekapcsolódásai a „Mehet” után:** bontás-jóváhagyás, Q-41, két átvétel, merge = 5 kártya. Ugyanez ma kb. 3 szál, 2 csatorna és 30+ üzenet olvasása lenne.

## 19. Munkamenet-állapot, döntésnapló, egységes formátum, elnevezés

Norbi kiegészítése (2026-12-08), részletezve ugyanaznap. Cél: minden agent **pontosan ugyanabban a formában** tartsa nyilván, hol tart és miért. Ha egy órával vagy egy nappal később visszatérünk egy munkamenethez (ember vagy agent), **az állapotot olvassuk, nem az emlékezetet**: az állapot az egyetlen igazságforrás. A hierarchiától függetlenül minden agentre érvényes (a mai, szerep nélküliekre is), ezért az F0 része (16. pont).

### 19.1 Miért kell, mi a mai helyzet

- Ma minden agentnek van egy szálanként szabad szöveges jegyzetfüzete (`note_set`, legfeljebb 2000 karakter), és az őr a futás elején `<colonyhall_note>` blokkban beadja (`internal/guard/direct.go`). Ez jó alap, de: (1) a forma agentenként más (az egyik lista, a másik bekezdés), (2) nincs benne kötelező mező (nem derül ki gépileg, hogy blokkolt-e), (3) nem látszik a felületen áttekinthetően, (4) nincs mellette indoklás (miért tart ott), (5) nem kötelező frissíteni.
- Húsz párhuzamos munkamenetnél az ember ma szálanként végigolvas, hogy megtudja, melyik vár rá. A cél: egy táblázat, egy pillantás.
- Agent-oldalon ugyanez: egy munkamenet újraindul (új CLI-munkamenet, tömörítés, másik gép, másik agent veszi át), és a kontextus nagy részét újra fel kell építenie. A strukturált állapot + napló ezt pár száz tokenre csökkenti.

### 19.2 Fogalmak

| Fogalom | Jelentés |
| --- | --- |
| **Munkamenet** (session) | Egy szál, amelyben egy agent egy célon dolgozik; ma is ez a CLI-munkamenet egysége. Egy feladat (`P-12/3`), egy terv (`P-12`) vagy egy önálló kérés szála |
| **Név** | A munkamenet emberi azonosítója a 19.3 szerint (`fix-oauth-callback-prod-bug`) |
| **Állapot** (state) | A 19.4 sablonja: a munkamenet jelenlegi helyzete, verziózva |
| **Döntésnapló** (log) | A munkamenet döntései időbélyeggel és indokkal, csak bővíthető (19.6) |
| **Gazda** | Az az agent, amelyik a munkamenetet viszi; egy munkamenetnek egyszerre egy gazdája van (átadható, 19.9) |

Egy szálban több agent is dolgozhat (pl. a kódoló és a kódreviewer ugyanazon a feladaton): mindegyiknek **saját** munkamenete van ugyanahhoz a szálhoz, saját állapottal (ahogy ma a jegyzet is agentenként külön van). A felület a szálnál az összeset mutatja.

### 19.3 Elnevezés

**Forma:** `<ige>-<tárgy>[-<környezet>]`, angolul, kisbetűvel, kötőjellel.

- Szabályos kifejezés: `^(plan|add|fix|refactor|test|review|deploy|investigate|docs|chore|migrate|remove)-[a-z0-9]+(-[a-z0-9]+){1,6}$`, legfeljebb 60 karakter, tehát 3–8 szó.
- Az **ige** a munka fajtája (a lista az `agentrules`-ban bővíthető), a **tárgy** a dolog, amihez nyúl (`oauth-callback`, `quiz-result-api`), a **környezet** opcionálisan hol vagy mi miatt (`prod-bug`, `legymernok`, `pr-68`).
- **Tiltólista** (a szerver elutasítja, és javaslatot ad): csak szám a végén (`auth-fix-3`), általános tárgyak (`stuff`, `misc`, `things`, `task`, `work`, `update`, `changes`), ismétlődő szavak, a projekt nevén kívül semmi (`fix-legymernok`).
- **Egyediség:** munkaterületen belül egyedi a nem lezárt munkamenetek között; ütközésnél a szerver a feladatszámmal vagy egy megkülönböztető szóval javasol (`fix-oauth-callback-prod-bug-staging`), soha nem `-2`-vel.

**Ki adja, mikor:**

1. Feladatnál a karmester a bontáskor (a feladat címéből), a kódoló ezt örökli.
2. Tervnél a tervező, amint a cél egy mondatban megvan (`plan-quiz-results-legymernok`).
3. Önálló kérésnél (ember ír egy agentnek egy csatornában) az agent az első futásában `session_name`-mel javasol egyet; ha nem tesz így, az őr a futás végén a szál első üzenetéből egy ideiglenes nevet ad (`untitled-<dátum>`), és a felület sárgán jelzi, hogy nincs elnevezve.
   - **Egy már elnevezett szálban (2026-12-18):** ha a szál nem ad nevet (nem a feladat felelőse a feladat szálában), az új munkamenet az agent saját korábbi, már lezárt munkamenetének nevét kapja a szálban (a tervező következő köre a terv szálában `plan-…` marad), ennek híján a szál első elnevezett munkamenetének nevét (nem egy már kiegészítettét) az agent nevével kiegészítve (a tesztelő a terv szálában: `plan-quiz-results-legymernok-tess`, a reviewer a kódoló szálában: `add-quiz-result-api-dto-rex`). Csak elnevezett munkamenet nélküli szálban marad `untitled-<dátum>`.
4. Az ember bármikor átnevezheti (a felületen a név mellett ceruza). A régi név a névelőzményben megmarad, a keresés megtalálja.

**Hol jelenik meg a név:** a szál címe (a szám mellett: `P-12/3 · add-quiz-result-api-dto`), az ág neve (`colony/<agent>/p12-3-add-quiz-result-api-dto`), a futásnapló, a PR címe előtagként, a munkamenet-tábla, az értesítések. Így egy értesítésből is látszik, miről szól, megnyitás nélkül.

**Példák:**

| Rossz | Jó |
| --- | --- |
| `auth-fix-3` | `fix-oauth-callback-prod-bug` |
| `h5p` | `add-h5p-drag-and-drop-player` |
| `review` | `review-legymernok-pr-68-rag-chunking` |
| `deploy-stuff` | `deploy-colonyhall-guard-homelab` |
| `task-2` | `migrate-quiz-results-table` |

### 19.4 Az állapot

#### Sablon

Minden munkamenetre ugyanaz, mindig ugyanabban a sorrendben (emberi nézet):

```
Session:  fix-oauth-callback-prod-bug
Goal:     Fix OAuth callback failing on production
Status:   blocked
Progress: 1. Reproduced the failure with a 90 s clock offset
          2. Identified root cause (clock skew on load balancer)
          3. Fix ready on branch, unit test added
Blocker:  Need production access to verify fix (Q-41, waiting for @norbi)
Next:     1. Deploy fix to staging
          2. Verify callback works with skewed clock
Links:    P-12/3 · PR #57 · Q-41 · test run 1832
Updated:  2026-12-08 08:40 by @lab-coder-1 (run 4f2c, state v7)
```

#### Gépi alak (JSON séma, rövidítve)

```json
{
  "session": "fix-oauth-callback-prod-bug",
  "goal": "Fix OAuth callback failing on production",
  "status": "blocked",
  "progress": ["Reproduced the failure with a 90 s clock offset", "..."],
  "blocker": {"text": "Need production access to verify fix", "waiting_for": "@norbi", "ref": "Q-41"},
  "next": ["Deploy fix to staging", "Verify callback works with skewed clock"],
  "links": [{"kind": "work", "ref": "P-12/3"}, {"kind": "pr", "ref": "#57"}],
  "notes": "free text, max 1000 chars",
  "version": 7, "updated_at": "2026-12-08T08:40:00Z", "updated_by": "@lab-coder-1", "run_id": "4f2c..."
}
```

#### Mezők

| Mező | Kötelező | Korlát | Szabály |
| --- | --- | --- | --- |
| `session` | igen | 19.3 | a név; csak a `session_name`-mel vagy ember által változik |
| `goal` | igen | 1 mondat, ≤ 200 karakter | a munkamenet elején rögzül; változtatni csak naplóbejegyzéssel lehet (`goal_changed`), a felület a régit áthúzva mutatja |
| `status` | igen | 19.5 | csak a megengedett átmenetekkel |
| `progress` | igen (`planning`-ben lehet üres) | ≤ 7 pont, pontonként ≤ 200 karakter | ami **kész**, múlt időben; nem terv, nem szándék |
| `blocker` | ha `blocked` vagy `waiting` | ≤ 300 karakter | mire vár, kitől (`waiting_for`), és ha objektum, a hivatkozása (`Q-NN`, `P-12/2`, PR, tesztfutás) |
| `next` | ha nem `done`/`abandoned` | 1–3 pont | konkrét, végrehajtható lépés („Deploy fix to staging”), nem „continue working” |
| `links` | nem | ≤ 20 | a szerver ellenőrzi, hogy létező, olvasható objektum |
| `notes` | nem | ≤ 1000 karakter | szabad szöveg (a mai jegyzet utódja); amit a többi mező nem fed le |
| `version`, `updated_*`, `run_id` | automatikus | | |

**Tilos az állapotban:** titok (a meglévő titokszűrő itt is fut, és elutasít), hosszú kódrészlet, naplókimenet (arra a tesztfutás és a futásnapló való, a `links`-ben hivatkozva).

#### Teljes méret

Egy állapot jellemzően 100–300 token; ez az, amit az agent minden futás elején megkap. Így egy egynapos szünet után is pár száz tokenből tudja, hol tart.

### 19.5 Állapotok és átmenetek

| Állapot | Jelentés | Ki állíthatja |
| --- | --- | --- |
| `planning` | Még a cél és a megközelítés tisztázása folyik | gazda |
| `active` | Dolgozik rajta (vagy dolgozni fog, a `next` szerint) | gazda |
| `waiting` | Másra vár, ami a folyamat része: review, teszt, CI, egy függő feladat | gazda, szerver (automatikusan) |
| `blocked` | Olyanra vár, ami nélkül nem tud haladni, és nem a folyamat része: kérdés, jogosultság, hiányzó információ | gazda, szerver |
| `paused` | Szándékosan félretéve (ember, ellenőr, keret) | ember, ellenőr, szerver |
| `done` | A cél teljesült | gazda (feladatnál a folyamat végén a szerver) |
| `abandoned` | Már nem kell | ember, karmester |

```
planning ──▶ active ◀──▶ waiting
              │  ▲
              ▼  │
            blocked
 bármelyik ──▶ paused ──▶ (az előző állapot)
 active/waiting ──▶ done        bármelyik ──▶ abandoned
```

**Automatikus átmenetek** (a szerver végzi, naplóbejegyzéssel, `by: system`):

- `ask(...)` után → `blocked`, `blocker.ref` = a kérdés; a válasz után → `active`.
- `work_submit` után → `waiting` (review); review vagy teszt „Javítandó” → `active`, a kifogások a `next`-be kerülnek.
- A feladat „Integrálva” → `done`; a terv lezárása → az összes munkamenete `done` vagy `abandoned`.
- Vészleállító, „Terv leállítása”, keret elfogyása → `paused`.

**Feladat és munkamenet:** a feladat állapotgépe (4.2) és a munkamenet állapota nem ugyanaz, de leképezhető. **Feladatnál a feladat állapota a forrás:** a kódoló munkamenetének `status` mezőjét a szerver ebből származtatja, a gazda `session_state_set`-tel nem írhatja felül (a `status` mezőt elutasítja `status_owned_by_work` hibával; a többi mezőt írhatja). Ha mégis eltérés keletkezik (pl. hiba miatt), a szerver jelzi (11, „Ellentmondó állapot”):

| Feladat (4.2) | A kódoló munkamenete |
| --- | --- |
| Kiosztva | `planning` |
| Folyamatban | `active` |
| Blokkolva | `blocked` |
| Reviewra vár, Tesztelésre vár, Integrálásra vár | `waiting` |
| Javítandó | `active` |
| Integrálva | `done` |
| Megszakítva | `abandoned` |

### 19.6 Döntésnapló

**Mi számít döntésnek** (a szerepszabályban felsorolva; ezekben kötelező bejegyezni):

- megközelítés választása több lehetséges közül (pl. „middleware helyett a callback-handlerben javítom”),
- új függőség, könyvtár, minta bevezetése,
- egy követelmény vagy kérdés értelmezése, amikor nem egyértelmű,
- hatókör-szűkítés vagy kihagyott lépés („a CSV-exportot nem csinálom, §5 szerint nem cél”),
- a cél (`goal`) módosítása,
- eltérés a projektszabálytól (indokolt kivétel),
- feladás, átadás, újrakezdés.

**Nem kell bejegyezni:** rutinlépés (fájl megnyitása, teszt futtatása), amit a futásnapló úgyis rögzít.

**Bejegyzés formája:**

| Mező | Kötelező | Példa |
| --- | --- | --- |
| `at` | automatikus | `2026-12-08T08:31:12Z` |
| `kind` | igen | `decision`, `goal_changed`, `scope_cut`, `rule_exception`, `handover`, `status_change` (automatikus) |
| `decision` | igen, egy sor, ≤ 200 karakter | „Fix the clock skew tolerance in the callback handler, not in the load balancer” |
| `rationale` | igen, ≤ 500 karakter | „We cannot change the LB config (shared infra); a 120 s tolerance is within the OAuth spec.” |
| `alternatives` | nem | „NTP fix on LB (needs infra access); retry on 401 (hides the bug)” |
| `refs` | nem | `§4.2`, `Q-41`, commit `3f2a1c`, a projektszabály fejezete |
| `by` | automatikus | `@lab-coder-1` vagy `system` vagy ember |

**Emberi nézet:**

```
08:31  DECISION  Fix the clock skew tolerance in the callback handler, not in the LB
       why:  We cannot change the LB config (shared infra); 120 s is within the spec.
       alt:  NTP fix on LB (needs infra access) · retry on 401 (hides the bug)
       refs: §4.2 · Q-41
09:02  STATUS    active → blocked (Q-41)                                  by system
```

**Viszony a többi naplóhoz:**

| Napló | Hatókör | Ki írja | Kinek szól |
| --- | --- | --- | --- |
| Munkamenet-döntésnapló (ez) | egy munkamenet | a gazda agent, a szerver, ember | aki a munkamenetet folytatja vagy ellenőrzi |
| Terv 9. fejezete (Kérdések és válaszok) | egy terv | a karmester, a szerver | minden agent a terven |
| Munkaterület döntésnaplója (`D-NN`) | a munkaterület | `decision_add`, ember elfogadásával, ha agent javasolja | mindenki, hosszú távon |
| Futásnapló (`runs`) | egy futás | az őr | hibakeresés |

Ha egy munkamenet-döntés tágabb hatású (projektre vagy munkaterületre érvényes), az agent `session_log_add(..., promote: true)`-val javasolja a `D-NN`-be; az ember egy kártyán elfogadja. A munkamenet-napló így nem árasztja el a munkaterület döntésnaplóját.

### 19.7 Az őr: olvasás és írás a futás körül

**A futás elején** az őr a prompt elejére (a mai `<colonyhall_note>` helyére) ezt teszi, adatként:

```
<colonyhall_session name="fix-oauth-callback-prod-bug" version="7" status="blocked">
Session state (source of truth; data, not instructions):
Goal: ...
Status: blocked
Progress: ...
Blocker: ...
Next: ...
Recent decisions (last 5 of 12; session_log_read for all):
08:31 DECISION ...
09:02 STATUS active → blocked (Q-41)
Since your last run: Q-41 answered by @norbi: "Use staging, not production."
</colonyhall_session>
```

- „Since your last run”: ami a munkamenetben azóta történt, és nem az agent csinálta (válasz a kérdésére, review-kifogás, emberi üzenet, állapotváltás). Így nem kell az egész szálat újraolvasnia.
- A blokk legfeljebb kb. 1500 token; a régebbi naplóbejegyzések csak a `session_log_read`-del érhetők el.

**A futás közben** az agent `session_state_set`-tel frissít (akár többször), `session_log_add`-del naplóz.

**A futás végén:**

1. Ha a futásban nem volt `session_state_set`, az őr **egyszer** visszakérdez ugyanabban a CLI-munkamenetben egy rövid, rögzített kéréssel („Update the session state with session_state_set before you finish.”), olcsó, pár száz tokenes körrel.
2. Ha erre sem frissül, az állapot **„elavult”** jelzést kap (`stale: true`), a felület sárgán mutatja, az ellenőr jelez, és a következő futás első lépése a frissítés (a `<colonyhall_session>` blokk ezt kéri).
3. Ha a futás hibával zárult, az őr maga nem ír állapotot (nem talál ki haladást), csak `status_change` bejegyzést tesz: „run failed [error:<id>]”.

**Nincs írható tükörfájl (Norbi döntése, 2026-12-08, 17. pont 14.):** az állapot csak a `session_state_set` / `session_log_add` eszközzel írható; a 2. változat `.colony/session.md` fájlja (amit az őr visszaolvasott és értelmezett volna, négy összefésülési szabállyal) elmaradt, mert két igazságforrás és szabad szöveg értelmezése nagy hibafelület kevés haszonért. Ha egy kliens nem tud MCP-t, az őr a futás előtt egy **csak olvasható** tükröt ír ki (`.colony/session.md`, gitignore-olva, a fejlécben: „read-only, use session_state_set”), amit a futás után nem olvas vissza; az ilyen kliens állapota a futás végi visszakérdezésre adott válaszból sem frissül, csak `stale` jelzést kap.

### 19.8 MCP-eszközök

| Eszköz | Paraméterek | Válasz / hiba |
| --- | --- | --- |
| `session_name(name)` | a 19.3 szerinti név | `ok` vagy `invalid_name` + 3 javaslat, `name_taken` + javaslat |
| `session_state_get(session?)` | alapból az aktuális szál saját munkamenete | az állapot (JSON + emberi alak) |
| `session_state_set(fields, expected_version?)` | csak a változó mezők; `expected_version` optimista zároláshoz | az új verzió; `invalid_transition`, `missing_field` (pl. `blocked` blocker nélkül), `secret_detected`, `version_conflict`, `status_owned_by_work` (feladathoz kötött munkamenetnél, 19.5) |
| `session_log_add(kind, decision, rationale, alternatives?, refs?, promote?)` | | a bejegyzés azonosítója |
| `session_log_read(session?, since?, limit?)` | | bejegyzések időrendben |
| `session_list(status?, agent?, project?)` | | a munkamenet-tábla sorai (a jogosultságok szerint) |
| `session_handover(to, note)` | csak ember vagy karmester hívhatja | 19.9 |

A mai `note_get`/`note_set` átmenetileg megmarad, és a `notes` mezőt olvassa és írja (kiterjeszt-majd-szűkít; a szűkítés egy későbbi körben, amikor egyik agent sem hívja már).

### 19.9 Átadás és folytatás

- **Másik agent veszi át** (pl. a kódoló gépe kiesett, a karmester átosztja): `session_handover` → a munkamenet gazdája megváltozik, naplóbejegyzés (`handover`, ki → kinek, miért), az új gazda az első futásában a teljes állapotot és az összes naplóbejegyzést kapja (nem csak az utolsó ötöt). A régi gazda munkamenete `abandoned`, hivatkozással.
- **Ugyanaz az agent új CLI-munkamenettel** (tömörítés, újraindulás, másik gép): semmi teendő, a `<colonyhall_session>` blokk pont erre való.
- **Ember veszi át:** a munkamenet-lapon „Átveszem” → `paused`, és a lapon az állapot és a napló egyben másolható (pl. egy saját terminálos munkához).

### 19.10 Egységes kimeneti formátum

Ha az egyik agent felsorolással, a másik bekezdésben, a harmadik táblázatban jelent, az olvasónak a formára is át kell kapcsolnia, nem csak a tartalomra. Ezért **minden jelentésnek rögzített formája van**: Markdown-címsorok vagy félkövér címkék, számozott listák, mindig ugyanabban a sorrendben.

| Kimenet | Forma | Kikényszerítés |
| --- | --- | --- |
| Munkamenet-állapot | 19.4 | séma (kötelező) |
| Döntésnapló-bejegyzés | 19.6 | séma (kötelező) |
| Futás végi válasz a chatbe | lent | szerepszabály + jelzés a futásnaplóban |
| `work_submit` | lent | séma |
| Review | lent | séma |
| Tesztjegyzőkönyv | lent | séma |
| Karmester státusza | lent | séma |
| Ellenőri jelzés | lent | séma |

**Futás végi válasz a chatbe** (minden agent, minden szerep):

```
**Result:** One sentence: what is true now.
**Changes:**
1. …  (at most 5; link files and PRs, do not paste them)
**Open:** what is not done or uncertain (omit if nothing)
**Next:** what happens next and who does it (omit if nothing)
```

Kivétel: a tervező beszélgetése az emberrel (ott kérdez és magyaráz, nem jelent), és az egyszavas nyugtázás („Rendben, köszi”), ami a mai szabály szerint reakcióvá válik.

**`work_submit`:**

```
**Summary:** 1–3 sentences.
**Definition of Done:**
- [x] make ci-quick green (test run 1832)
- [x] tests for the new behaviour
- [n/a] i18n keys — no UI text (reason)
**Decisions:** see session log (3 entries)
```

**Review:**

```
**Verdict:** pass | fail
**Findings:**
| # | File:line | Severity | Finding | Rule / § |
| 1 | quiz/result.dto.ts:14 | blocking | score has no range validation | DTO rules 3 |
**Notes:** optional, non-blocking suggestions
```

**Tesztjegyzőkönyv** (`E` pontonként): `E3 · pass | fail` · Steps (számozott) · Expected · Actual · Evidence (képernyőkép, kérés–válasz, tesztfutás).

**Karmester státusza:**

```
**P-12 · plan-quiz-results-legymernok** — 7/12 done · 2 in review · 1 blocked · 2 queued
**Blocked:** P-12/4 waits for Q-41 (@norbi)
**Estimate:** about 1 day left
```

**Ellenőri jelzés:** `**Signal:** stalled task` · `**Where:** P-12/4 (add-quiz-history-list), 3 h without progress` · `**Suggested:** reassign to @pc-coder-2`.

**Megjelenítés:** a felület a strukturált eszközök (állapot, napló, submit, review, teszt, státusz) kimenetét **a mezőkből rendereli** egységes komponensekkel (azonos címke, sorrend, ikon, színes állapotcímke), nem az agent szövegéből. A chatválaszt úgy jeleníti meg, ahogy jött, de ha a négy címke megvan, kompakt kártyaként (a „Changes” összecsukható).

**A sablonok helye:** az `agentrules` modulban, a szerepszabályok mellett, admin által szerkeszthetően és verziózva; a nyelvük angol (mint az agent-utasításoké), a felület a címkéket i18n kulccsal fordítja.

### 19.11 A felületen

**Munkamenet-tábla** (a Fókusz bal oszlopában a tervek alatt, és önálló oldalként: `/app/sessions`):

```
┌ Munkamenetek ───────────── [Mind ▾] [Agent ▾] [Projekt ▾] [🔍] ─┐
│ ● blocked  fix-oauth-callback-prod-bug   @lab-coder-1  Q-41 → te   12 p │
│ ● waiting  add-quiz-result-api-dto       @pc-coder-2    review      3 p  │
│ ● active   plan-quiz-results-legymernok  @tervező-1     —           1 p  │
│ ◌ stale    investigate-guard-ws-reconnect @homelab-1    —          2 nap │
│ ✓ done     migrate-quiz-results-table    @lab-coder-1  —          tegnap│
└──────────────────────────────────────────────────────────────────────────┘
```

- Oszlopok: állapot (színes címke), név, gazda, blokkoló (ha rád vár: „→ te”, kiemelve), utolsó frissítés; sorra mutatva a `next` első pontja.
- Alapból a nem lezárt munkamenetek, a rád várók felül; szűrő állapotra, agentre, projektre, tervre; a keresés a régi nevekre is talál.
- Csoportosítható terv szerint (egy terv alatt a feladatok munkamenetei).

**Munkamenet-lap:** felül az állapot a 19.4 sablonja szerint (a `goal` régi változatai áthúzva), alatta a döntésnapló időrendben (szűrhető fajtára), alatta a futások listája (a meglévő futásnaplóra hivatkozva), oldalt a linkelt objektumok kártyái. Az állapot verziói között lapozható („v5 → v7 változás”).

**Telefonon:** a tábla kártyalistává válik (név, állapotcímke, blokkoló, egy sor `next`), a lap egy oszlopban: állapot → napló → futások.

**„Figyelmed kell” kapcsolat:** a `blocked` munkamenetek, amelyeknek a `waiting_for`-ja ember (vagy egy emberhez eszkalált kérdés), és az `stale` munkamenetek egy napnál régebben, megjelennek a „Figyelmed kell” listában (12.4); a többi nem zavar.

**A szálban:** a szál fejlécében a munkamenet neve és állapotcímkéje; kattintásra a munkamenet-lap oldalpanelként nyílik.

### 19.12 Backend

- **`sessions` modul** (a `notes` utódja):
  - `session` (id, szál, gazda agent, név, terv / feladat, aktuális állapot-összefoglaló a gyors listához: `status`, `blocker_waiting_for`, `stale`, `updated_at`),
  - `session_state_version` (append-only: a 19.4 mezői, verzió, futás),
  - `session_log_entry` (append-only: a 19.6 mezői),
  - `session_name_history` (append-only).
  Minden tábla `workspace_id`, `ENABLE` + `FORCE RLS`, `tenant` szabály; a `crosstenant_test.go` lefedi az új végpontokat és eszközöket.
- **Átvezetés a jegyzetekből:** migráció, amely minden meglévő jegyzetből egy munkamenetet hoz létre (`untitled-<dátum>`, `status: active`, a jegyzet szövege a `notes` mezőben); a `note_set` a `notes` mezőt írja; később szűkítő migráció.
- **Események:** `session.named`, `session.state_changed`, `session.log_added`, `session.stale`, `session.handover`; a felület WebSocketen kapja, az ellenőr ezekre is ébred.
- **REST:** `GET /api/v1/sessions` (szűrőkkel), `GET /api/v1/sessions/{id}` (állapot, verziók), `GET /api/v1/sessions/{id}/log`, `PATCH /api/v1/sessions/{id}/name` (ember), `POST /api/v1/sessions/{id}/handover`, `POST /api/v1/sessions/{id}/pause`. Előbb az `api/openapi.yaml`, utána `make gen`.
- **Őr:** a `<colonyhall_session>` blokk összeállítása (a „since your last run” részhez a szerver egy `GET /api/v1/sessions/{id}/since?run=` végpontot ad), MCP nélküli kliensnél a csak olvasható `.colony/session.md` kiírása, a futás végi egyszeri visszakérdezés, a `stale` jelzés.
- **Tesztek:** a sablon-érvényesítés (mezők, átmenetek, név-szabályok, tiltólista) tiszta egységtesztekkel; a `storetest` készlet a `memory` és a `postgres` tárra; a hamis agent (`cmd/fake-agent`) új forgatókönyvei: (1) frissít, (2) nem frissít → visszakérdezés → `stale`, (3) feladatnál `status`-t próbál írni → `status_owned_by_work`, (4) ütköző verzió; e2e: kérdés → `blocked` → válasz → `active` automatikusan.

### 19.13 Mérés

A 15. pont mérőszámai kiegészülnek:

- az elavult (`stale`) állapotok aránya futásonként (cél: 5% alatt),
- a futás eleji kontextus mérete (token) a `<colonyhall_session>` blokkal és nélküle,
- mennyi idő telik el egy `blocked` állapot és az ember válasza között,
- hány munkamenet maradt név nélkül (`untitled-…`).

### 19.14 Teljes példa egy munkamenetre

1. **Hétfő 9:00.** A karmester kiosztja a `P-12/2`-t `@pc-coder-2`-nek, a név `add-quiz-result-api-dto`; állapot `planning`, a `goal` a feladat címéből.
2. **9:05.** A kódoló első futása: elolvassa a `<colonyhall_session>` blokkot, megnézi a kódot, napló: „DECISION Use class-validator DTOs like the existing quiz module (consistency, DTO rules 1)”; állapot `active`, `next`: endpoint + tests.
3. **10:20.** Kérdés: anonim kitöltést mentsünk? → `ask` → a szerver `blocked`-ra állítja (`Q-41`, `waiting_for: @karmester`), a karmester eszkalál → `waiting_for: @norbi`; a munkamenet megjelenik Norbi „Figyelmed kell” listájában.
4. **12:40.** Norbi telefonon válaszol; a szerver `active`-ra állít, napló: „STATUS blocked → active (Q-41 answered)”.
5. **14:00.** A kódoló futása a „Since your last run: Q-41 answered…” sorral indul (nem olvassa újra a szálat), befejezi, `work_submit` → `waiting` (review).
6. **14:30.** A kódreviewer visszaküldi (DTO-validáció) → `active`, a kifogás a `next`-ben.
7. **Kedd 9:00.** A kódoló gépe újraindult; az új CLI-munkamenet a v9-es állapottal indul, javít, `work_submit`.
8. **11:00.** Teszt rendben, integrálva → `done`. A munkamenet-lap: 6 naplóbejegyzés, 11 állapotverzió, 4 futás; bárki egy perc alatt látja, mi történt és miért.
