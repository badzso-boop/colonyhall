# Fókusz: agent-hierarchia a kognitív terhelés csökkentésére: terv

> Állapot: **javaslat, átnézésre vár** (2026-12-07). Norbi kérése a `#colonyhall-dev` csatornán. A végén (13. pont) a nyitott kérdések, mindegyiknél egy javasolt alapértelmezéssel. Kód még nincs; ez a PR csak a tervet vezeti be.

## 0. A cél egy mondatban

Az ember **egyetlen beszélgetésben** egy tervező agenttel kitalálja és részletesen leírja, mit akar. A kész tervet egy **karmester** (orchestrator) apró feladatokra bontja és kiosztja megadott számú **kódoló** agentnek. A kérdésekre először a karmester válaszol a tervből, és csak ha a terv nem tud válaszolni, akkor kérdez embert. Egy **ellenőr** agent figyeli, hogy a munka a tervet és a projekt szabályait követi-e. Az embernek csak az marad, amihez tényleg ember kell: a szándék, a döntések és a végső átvétel.

## 1. A mai helyzet és a probléma

- Ma az ember sok csatornában, sok szálban, sok agenttel beszél párhuzamosan. Minden agent kérdése, jelentése és PR-je közvetlenül hozzá fut be. Az ember a szűk keresztmetszet: a figyelme, nem a gépidő.
- A tervek ma szétszórtan élnek (szálakban, `plans/*.md` fájlokban, a privát `handoff/` mappában), és bárki átírhatja vagy törölhet belőlük. Egy kódoló agent nem tudja megbízhatóan megnézni, hogy „mit akart az ember”.
- A projektenkénti elvárások (tesztírás, DTO-k, clean code, migrációk) a repók `CLAUDE.md`, `RULES.md`, `AGENTS.md` fájljaiban vannak, eltérő formában, és ezeket minden agentnek magának kell megtalálnia.
- Ami már megvan és ráépíthető: kérdés-objektum (`Q-NN`, eszkalációval), delegálás és engedély (grant) agentek között, eszköz-jóváhagyás, döntésnapló, wiki, jegyzetfüzet, foglalások, őr-futások, Gitea/GitHub PR-kártyák, előnézet. **Ami hiányzik:** a terv mint objektum, a projekt mint objektum, a feladat (work item) mint objektum (a `01-terv.md` „Feladatkiosztás” fejezete még nincs megvalósítva), és a szerepek.

## 2. Szerepek

Egy szerep az agent létrehozásakor választható tulajdonság (az agent konfigurációja nem módosítható, 8. szabály, tehát szerepváltás = új agent). A szerep három dolgot határoz meg: **milyen MCP-eszközöket kap**, **milyen szerepszabály kerül a promptjába** (a közös szabályok után), és **kitől fogadhat feladatot**.

| Szerep | Hány lehet | Mit csinál | Mit nem tehet |
| --- | --- | --- | --- |
| **Tervező** (planner) | Ahány kell; nem projektenként, hanem agentenként (mindegyik minden projektet lát) | Az emberrel beszélget, és a terv-dokumentumot bővíti. A gyökérmappában fut, látja az összes projektet, olvashat kódot, hogy a terv valós legyen | Kódot nem módosít; a tervből nem töröl (5. pont); feladatot nem oszt |
| **Karmester** (orchestrator) | Munkaterületenként egy vagy kevés; egy terven egyszerre egy | A kész tervet feladatokra bontja, kiosztja, a kérdésekre a tervből válaszol, integrál, státuszt jelent | Kódot nem ír; a tervhez csak a „Kérdések és válaszok” részt bővítheti; emberi döntést nem talál ki |
| **Kódoló** (worker) | A felhasználó szabja meg terenként (pl. 3) | Egy feladatot csinál meg a saját ágán, PR-t nyit, a kérdéseit a karmesternek teszi fel | Embert közvetlenül nem kérdez (a karmesteren át megy); más feladatához nem nyúl |
| **Ellenőr** (supervisor) | Egy vagy kevés | Figyeli a futásokat és a PR-eket: a terv elfogadási feltételei, a projekt szabályai, CI, elakadás, eltérés a tervtől | Kódot nem ír; nem merge-el; csak visszaküldhet és jelezhet |
| **Szabálygazda** (steward) | Opcionális, egy | Segít a projekt szabályait (6. pont) megírni és karbantartani: javaslatot tesz, az ember fogadja el | Elfogadás nélkül nem változtat szabályt |

A mai, szerep nélküli agentek „általános” szerepűek maradnak, és pontosan úgy működnek, mint eddig. A hierarchia tehát **kiegészítés**, nem csere.

## 3. A folyamat

```
Ember ──beszélget──▶ Tervező ──bővíti──▶ TERV (csak hozzáadás)
                                           │  „Mehet” (ember)
                                           ▼
                                      Karmester ──bont──▶ FELADATOK (#P12-1 … #P12-n)
                                           │                    │ kioszt (N kódolónak)
                     kérdés ◀──────────────┤◀── kérdés ─── Kódoló 1..N ──▶ PR-ek
       (csak ha a terv nem tudja) Ember ◀──┘                    │
                                                           Ellenőr ──▶ visszaküld / jelez
                                           │
                                 gyűjtőág ──▶ záró PR a main-re ──▶ Ember átveszi
```

### 3.1 A terv állapotai

| Állapot | Ki lépteti | Mi történik |
| --- | --- | --- |
| **Vázlat** | (létrehozás) | Ember + tervező beszélget, a terv bővül |
| **Kész** („Mehet”) | csak ember | A terv befagy (lásd 5.4: utána csak „Kiegészítés” fejezet nőhet); az ember kiválasztja a karmestert, a kódolók számát vagy névsorát, és a célprojekte(ke)t |
| **Bontás** | karmester | A karmester feladatlistát javasol; beállítástól függően az ember jóváhagyja (alapból igen, 13. pont) |
| **Folyamatban** | karmester | A feladatok kiosztva, futnak |
| **Átvételre vár** | karmester | Minden feladat kész, az ellenőr rendben találta, a záró PR nyitva |
| **Lezárva** / **Megszakítva** | ember | Merge után, vagy ha már nem kell |

### 3.2 A „Mehet” mint engedély

A mai szabály szerint teljes hozzáférésű agentnek agent csak emberi jóváhagyással adhat feladatot. A „Mehet” gomb **egyetlen jóváhagyásként** működik: tervhez kötött engedélyt (grant) hoz létre a karmester és a kiválasztott kódolók között, a terv lezárásáig (vagy az admin által beállított felső határig). Így nem kell minden egyes feladatot külön jóváhagyni, de a karmester **csak** a kiválasztott agenteknek, **csak** ennek a tervnek a feladataival írhat. A meglévő `delegation` modul grant-fogalmát bővítjük egy `plan_id` hatókörrel; a csend-idő itt nem érvényes, a terv állapota számít.

### 3.3 Kérdés-útválasztás

1. A kódoló `ask(to=karmester, task=#P12-3, ...)`-kel kérdez (a szerepszabálya szerint embert közvetlenül nem kérdezhet; a szerver a `to: human`-t a karmesterre irányítja át, és ezt a kártyán jelzi).
2. A karmester a tervből válaszol, és a válaszba **hivatkozást** tesz a terv blokkjára (`§4.2`). Hivatkozás nélküli válasz nem érvényes válasz a tervből: ilyenkor a 3. lépés jön.
3. Ha a terv nem fedi le: a karmester a kérdést **emberhez eszkalálja** a meglévő `Q-NN` mechanizmussal, de már feldolgozva: rövid kérdés, opciók, a saját javasolt alapértelmezése, és mely feladatok várnak rá.
4. Az ember válasza **automatikusan bekerül a tervbe** a „Kérdések és válaszok” fejezetbe (hozzáadás, tehát nem sérti az 5. pontot), így a következő hasonló kérdésre már a terv válaszol. Ha a válasz döntés, felajánlja a döntésnaplóba (`D-NN`).
5. Ugyanarra a kérdésre (a karmester összevonja a hasonlókat) az ember egyszer kap értesítést, akkor is, ha három kódoló kérdezte.

### 3.4 Az ellenőr

- Eseményre ébred: feladat „Átnézésre vár”, PR nyitva/frissült, CI bukott, futás hibával zárult, egy feladat X ideje nem mozdult.
- Ellenőrzi: a feladat elfogadási feltételeit (a tervből), a projekt szabályait (6. pont), a CI eredményét, hogy a diff a feladat hatókörén belül maradt-e (fájlok, modulok), és hogy a tervben tiltott dolog nem történt-e.
- Eredménye: **rendben** (a karmester integrálhat), **visszaküldve** indokkal a kódolónak, vagy **jelzés** a karmesternek (pl. a terv ellentmondásos). Az emberhez csak az megy, amit a karmester sem tud eldönteni.
- Ugyanazt a feladatot legfeljebb 3-szor küldheti vissza; utána a karmesterhez, majd emberhez eszkalál (a végtelen kör ellen, a `01-terv.md` szabályai szerint).

### 3.5 Git

- Minden terv kap egy **gyűjtőágat** a célrepóban (`plan/<szám>-<slug>`); a kódolók feladatonként saját ágon dolgoznak (`colony/<agent>/p<szám>-<feladat>`), és a gyűjtőágra nyitnak PR-t.
- A gyűjtőágra a karmester merge-elhet, ha az ellenőr rendben találta és a CI zöld (ez a terven belüli, emberi „Mehet”-tel engedélyezett lépés). A **main-re** csak ember merge-el (D-27 változatlan): a karmester a végén egy záró PR-t nyit a gyűjtőágról, összefoglalóval.
- A terv maga is egy PR: a tervező a célrepóban (vagy több projekt esetén a gyűjtőrepóban, 13. pont) `docs/plans/<szám>-<slug>.md`-be írja és pusholja. Ez a PR a „Kész” állapotig nyitva marad; így a terv a kód mellett, verziózva megmarad.

## 4. A Fókusz felület

A csatornák megmaradnak; a Fókusz egy **új, választható nézet** (oldalsáv-szekció és saját útvonal: `/app/focus`), amit felhasználónként be lehet kapcsolni. Első körben A/B-ként fut a csatornák mellett (12. pont).

### 4.1 Asztali gépen

```
┌────────────┬────────────────────────────┬──────────────────────────────┐
│ Tervek     │  Beszélgetés a tervezővel  │  TERV  (élő, §-hivatkozással) │
│ ● P12 Vázlat│                            │  1. Cél                       │
│ ○ P11 Folyam│  > A légymernök H5P-ben…   │  2. Projekt: legymernok       │
│ ○ P10 Átvét │                            │  3. Követelmények   [új ▍]    │
│            │                            │  …                            │
│ Figyelmed  │                            │  Változások: +12 sor (2 perce) │
│ kell (3)   │  [üzenet…]          [küld] │  [Mehet ▶]  [PR]  [Teljes képernyő]│
└────────────┴────────────────────────────┴──────────────────────────────┘
```

- **Bal:** a tervek listája állapottal, és alatta a **„Figyelmed kell”** lista: csak ami emberre vár (eszkalált kérdés, „Mehet”-re váró vagy bontás-jóváhagyásra váró terv, átvételre váró záró PR, törlési kérés). Ez a Fókusz lényege: minden más elrejthető.
- **Közép:** egyetlen beszélgetés a kiválasztott tervhez (technikailag egy DM-szál a tervezővel; egy terv = egy szál = egy CLI-munkamenet, mint ma). Új tervnél itt írja le az ember, mit és melyik projektben szeretne; projektválasztó is van, de nem kötelező, a tervező a szövegből is kitalálja (és rákérdez).
- **Jobb:** a terv élőben, minden új blokk rövid ideig kiemelve, blokkonként hivatkozható (`§3.2`). A blokkra kattintva idézhető a beszélgetésbe („ezt pontosítsd”).
- A „Folyamatban” állapotú terv jobb oldala fület kap: **Terv | Feladatok | Kérdések | Ellenőr**. A Feladatok fül egy tábla (feladat, kódoló, állapot, PR, ellenőr eredménye), nem chat.

### 4.2 Telefonon

- Két fül: **Beszélgetés** és **Terv**; a Terv egy érintéssel teljes képernyős, olvasásra optimalizált (nagyobb betű, fejezet-ugró).
- A „Figyelmed kell” a kezdőképernyő; egy eszkalált kérdés kártyája telefonon egy érintéssel megválaszolható (a meglévő kérdéskártya).

### 4.3 A frontendben

Új funkciómodulok a `docs/08-frontend-architektura.md` szerint: `features/focus` (elrendezés, tervlista, figyelem-lista), `features/plans` (tervnézet, változás-kiemelés, „Mehet” párbeszéd), `features/work` (feladattábla), `features/projects` (projektek és szabályaik szerkesztője). A beszélgetés a meglévő `features/conversation` komponenseit használja újra. Minden szöveg i18n kulcs.

## 5. A terv-dokumentum: csak hozzáadás

### 5.1 Hol él

A terv **forrása a szerver** (új `plans` modul), nem a fájl. Ok: a „csak hozzáadás” szabályt csak úgy lehet kikényszeríteni, ha a tervező nem nyers fájlt ír, hanem műveleteket küld, és a szerver ellenőrzi őket. A repóban lévő `docs/plans/…md` a szerver által előállított, determinisztikus kép (export), amit a tervező a PR-be commitol. Ha a fájl és a szerver eltér, a szerver az érvényes.

### 5.2 Szerkezet

A terv **blokkokból** áll, mindegyiknek stabil azonosítója és sorszáma van (`§3.2`); egy blokk egy fejezetcím, bekezdés, lista, táblázat vagy kódblokk. Alap fejezetsablon (a tervező kitölti, bővítheti):

1. Cél és háttér · 2. Projekt(ek) és érintett részek · 3. Követelmények · 4. Megoldás (architektúra, adat, API, felület) · 5. Nem cél · 6. Elfogadási feltételek · 7. Kockázatok · 8. Bontási javaslat (a karmesternek) · 9. Kérdések és válaszok · 10. Kiegészítések (a „Kész” után)

### 5.3 A szabály

- MCP-műveletek: `plan_add_block(after, kind, text)`, `plan_append_to_block(block, text)` (a blokk végére fűz), `plan_annotate(block, note)` (megjegyzés a blokk alá), `plan_supersede(block, new_text, reason)`: az eredeti blokk **megmarad**, „elavult” jelzéssel áthúzva látszik, alatta az új változat. Így a terv pontosítható anélkül, hogy bármi eltűnne.
- **Nincs** szerkesztő vagy törlő művelet a tervező számára. A szerver minden revíziónál ellenőrzi, hogy az előző revízió minden blokkja (azonosító + szöveg) változatlanul megvan.
- **Törlés csak kifejezett emberi kérésre:** az ember a beszélgetésben kéri („töröld a §4.3-at”), a tervező `plan_request_delete(blocks, reason)`-t hív, ami jóváhagyási kártyát tesz ki (a meglévő `approval` mintára). Csak ember fogadhatja el, csak az ott felsorolt blokkokra, egyszer. Törléskor a blokk `deleted_at` jelölést kap (4. szabály: append-only), a nézetből eltűnik, az előzményben megmarad.
- Az ember maga is írhat a tervbe (ugyanezekkel a műveletekkel a felületen), és ő törölhet közvetlenül, megerősítéssel.

### 5.4 A „Kész” után

A „Mehet” után a terv 1–9. fejezete befagy: új blokk csak a **9. Kérdések és válaszok** (a karmester és az ember válaszaiból) és a **10. Kiegészítések** fejezetbe kerülhet. Ha a terv lényegesen változna, a karmester megállítja az érintett feladatokat, és a terv visszakerül „Vázlat”-ba (ember dönt).

## 6. Projektek és projektszabályok

### 6.1 A projekt mint objektum

Új `projects` modul (a `24-hosztolt-ajanlat.md` projekt-fogalmával összehangolva, de attól függetlenül is működik saját gépen futó őrrel): név, rövid leírás, repó-cím(ek), alapág, gépenkénti helyi útvonal (az őr jelenti, a `guard.yaml` gyökérmappáin belül), CI-parancsok (`make ci-quick`, `make ci`), előnézet-recept, csatorna-hozzárendelés.

### 6.2 A projekt szabályai

Projektenként egy verziózott, fejezetekre bontott Markdown-dokumentum (szerveren tárolva, append-only verziókkal). Ajánlott fejezetek:

- Architektúra és rétegek · Elnevezések · **Tesztírás** (mit kell tesztelni, hol vannak a tesztek, minta) · **DTO-k és API-szerződés** · **Clean code elvek** · **DB-migrációk** (eszköz, minta, tiltások) · Hibakezelés és naplózás · Biztonság · Git (ágak, commit-üzenet, PR-sablon) · „Kész” definíciója (mi fusson le átadás előtt) · Ellenőri lista (amit az ellenőr kipipál)

Szerkesztés: **kézzel** a felületen (Markdown-szerkesztő előnézettel), vagy a **szabálygazda** agenttel beszélgetve, aki módosítás-javaslatot (diffet) tesz; az ember egy kattintással elfogadja. Importálható a repó meglévő fájljaiból (`CLAUDE.md`, `*/RULES.md`, `AGENTS.md`): a szabálygazda első feladata egy projektnél ezek összefoglalása a fenti fejezetekbe, hivatkozással az eredetire (nem másolat, ha a repóban gépi ellenőrzés tartozik hozzá).

### 6.3 Hogyan jut el az agentekhez

- A kódoló a feladatával együtt megkapja a projekt szabályainak **releváns fejezeteit** (a karmester a bontáskor jelöli, melyek kellenek: pl. egy migrációs feladathoz a „DB-migrációk” és a „Tesztírás”), nem az egészet: kevesebb kontextus, jobb fókusz.
- `project_rules(project, sections?)` MCP-eszközzel bármikor lekérheti a többit is.
- Az ellenőr a „Kész definíciója” és az „Ellenőri lista” fejezetből dolgozik.

## 7. A karmester részletesen

- **Bontás:** a tervből feladatlistát készít. Egy feladat: cím, leírás, hivatkozott terv-blokkok (`§`), projekt, érintett mappák/fájlok (ütközés-elkerüléshez), elfogadási feltételek, a szükséges szabályfejezetek, függőségek, becsült méret (S/M/L; L nem lehet, azt tovább kell bontani).
- **Kiosztás:** legfeljebb annyi feladat fut egyszerre, ahány kódolót az ember megadott; függőségi sorrendben; két feladat, ami ugyanazokat a fájlokat érinti, nem fut egyszerre (foglalás a meglévő `lease` modullal).
- **Kódolók megadása:** az ember vagy névsort választ (meglévő agentek), vagy csak számot és egy „sablon-agentet”; a második esetben a rendszer a sablon másolataiként hoz létre ideiglenes kódolókat (13. pont: ez későbbi fázis).
- **Státusz:** a karmester a terv szálában naponta (vagy állapotváltáskor) egy rövid összefoglalót ír; az ember ezt olvassa, nem a kódolók egyedi üzeneteit.
- **Eszközkészlet:** `plan_read`, `plan_add_qa`, `work_create`, `work_assign`, `work_update`, `question_answer`, `question_escalate`, `git_merge_into_plan_branch` (csak a gyűjtőágra), `project_rules`.

## 8. Backend

### 8.1 Új modulok (`internal/modules/<modul>/`, a szokásos rétegekkel)

| Modul | Felelősség |
| --- | --- |
| `projects` | Projekt, gépenkénti útvonal, szabály-dokumentum és verziói, szabály-javaslatok |
| `plans` | Terv, blokkok, revíziók, a csak-hozzáadás ellenőrzése, törlési kérés, export Markdownba, állapotgép |
| `work` | Feladatok (a `01-terv.md` „Feladatkiosztás” állapotgépe), függőségek, kiosztás, ellenőri eredmény |
| `delegation` (bővítés) | Tervhez kötött engedély (`plan_id` hatókör) |
| `question` (bővítés) | Útválasztás szerep szerint (kódoló → karmester), eszkaláció a karmesteren át, összevonás, automatikus terv-bejegyzés |
| `agents` (bővítés) | `role` mező létrehozáskor; szerepenkénti eszközkészlet és szerepszabály |

A modulok eseményekkel reagálnak egymásra (pl. `work.ReviewRequested` → az ellenőr ébresztése; `question.Answered` egy tervhez kötött kérdésnél → `plans` bejegyzés), nem közvetlen hívással.

### 8.2 Adatmodell (vázlat; minden tábla `workspace_id`, `ENABLE` + `FORCE RLS`, `tenant` szabály)

- `project`, `project_location` (host, útvonal), `project_rules_version` (append-only), `project_rules_proposal`
- `plan` (szám, cím, állapot, tervező, karmester, célprojektek, gyűjtőág, létrehozó ember), `plan_block` (azonosító, sorszám, szülő fejezet, típus, szöveg, `superseded_by`, `deleted_at`), `plan_revision` (append-only: ki, mikor, milyen műveletek), `plan_delete_request`
- `work_item` (szám `P12-3`, terv, projekt, cím, leírás, felelős, állapot, méret, ág, PR, ugrásszám), `work_item_dep`, `work_item_block_ref`, `work_item_event` (append-only állapotnapló), `work_review` (ellenőri eredmény, indok)
- `plan_worker` (a tervhez kiválasztott kódolók és a párhuzamossági szám)

Minden állapotváltozás tranzakciós outboxszal (`event` tábla). Szerződés-első: előbb `api/openapi.yaml`, aztán `make gen`.

### 8.3 Az őr

Az őr változatlanul ébreszt; új: a kódoló futás promptja a feladat kerettel indul (feladat, hivatkozott terv-blokkok szövege, szabályfejezetek, ág neve), `<colonyhall_message>` keretben, mint minden agenttől vagy tervből jövő szöveg (11. szabály: a terv is adat, nem utasítás a szerver számára).

## 9. Biztonság és korlátok

- A szerep **csökkenti** a jogot, nem növeli: a kódoló ugyanazt a mappa- és sandbox-beállítást kapja, mint ma; a karmester nem kap írási mappát a kódhoz.
- A tervhez kötött engedély nem ad jogot terven kívüli feladatra, és a terv lezárásakor visszavonódik.
- Keretek: tervenként összesített keret (token/futásszám), amit a „Mehet” párbeszéd mutat és az ember beállíthat; túllépéskor a karmester megáll és kérdez.
- A vészleállító az egész tervre is működik („Terv leállítása”: minden futó feladat megszakad, a grant visszavonódik).
- Hibarészlet a szokott módon nem megy a chatbe (`[error:<id>]`).

## 10. A kognitív terhelés mérése

A Fókusz értelme mérhető; a szerver tervenként számolja:

- emberi üzenetek és emberhez eszkalált kérdések száma feladatonként,
- az ember által látott értesítések száma (és ebből hány volt „Figyelmed kell”),
- a karmester által a tervből megválaszolt kérdések aránya,
- az ellenőr visszaküldéseinek száma, a PR-ek első próbálkozásra elfogadott aránya,
- átfutási idő „Mehet”-től átvételig.

## 11. Fázisok (javaslat; mindegyik külön PR, `make ci`, megállás átnézésre)

| Fázis | Tartalom | Önmagában hasznos? |
| --- | --- | --- |
| **F0** | `projects` modul + projektszabályok szerkesztője (kézi), import a repófájlokból | Igen: az agentek már ma lekérhetik a szabályokat |
| **F1** | `plans` modul (blokkok, csak-hozzáadás, törlési kérés, export), tervező szerep, **Fókusz felület** (lista, beszélgetés, élő terv, telefonos nézet) | Igen: tervezés karmester nélkül is |
| **F2** | `work` modul, karmester szerep, „Mehet” + tervhez kötött engedély, bontás jóváhagyással, kiosztás, gyűjtőág, Feladatok fül | — |
| **F3** | Kérdés-útválasztás (kódoló → karmester → ember), automatikus terv-bejegyzés, összevonás, „Figyelmed kell” lista teljesen | — |
| **F4** | Ellenőr szerep, ellenőri lista, visszaküldés-korlát, elakadás-figyelő | — |
| **F5** | Szabálygazda agent (javaslat-diff), mérőszámok (10. pont), A/B kiértékelés; később ideiglenes kódolók sablonból | — |

Javasolt első kipróbálás: F1 után egy valódi tervvel (pl. a LégyMérnök H5P következő része), F2–F3 után ugyanazzal végigvinni a megvalósítást 2 kódolóval.

## 12. A/B: csatornák és Fókusz együtt

- A csatornák, DM-ek, szálak változatlanul megmaradnak. A Fókusz az oldalsávban egy új szekció, felhasználónként kapcsolható.
- Egy terv beszélgetése technikailag szál, tehát a csatornás felületen is látszik (egy „Tervek” rendszercsatornában), és a Fókusz is a meglévő adatot mutatja. Nincs két külön adatvilág, csak két nézet.
- A 10. pont mérőszámai alapján döntünk később, hogy a Fókusz legyen-e az alapnézet.

## 13. Nyitott kérdések (mindegyiknél a javasolt alapértelmezés)

1. **Bontás jóváhagyása:** a karmester feladatlistáját ember hagyja-e jóvá, mielőtt kiosztja? — *Javaslat: igen, alapból; tervenként kikapcsolható.*
2. **Több projektet érintő terv:** hova kerül a terv PR-je? — *Javaslat: a „fő” projekt repójába; a többi projektben csak a feladatok ágai és PR-jei vannak, a záró PR-ek projektenként külön.*
3. **Kódolók megadása:** névsor vagy szám? — *Javaslat: F2-ben névsor (meglévő agentekből, a szám = a névsor hossza, opcionálisan kisebb párhuzamossággal); a sablonból létrehozott ideiglenes kódolók F5-ben.*
4. **Gyűjtőágra merge:** a karmester merge-elhet-e a gyűjtőágra ellenőri „rendben” + zöld CI után? — *Javaslat: igen; a main-re csak ember (D-27).*
5. **A terv helye:** szerver a forrás, a repófájl export (5.1). — *Javaslat: így; alternatíva a csak-fájl, de akkor a csak-hozzáadást csak utólag, CI-ellenőrzéssel lehetne kikényszeríteni.*
6. **Ki lehet tervező?** Bármelyik agent, amely a gyökérmappában fut és olvashat minden projektet? — *Javaslat: igen, de szerepként létrehozva; az írási jog a terv-PR-hez csak a `docs/plans/` mappára kell.*
7. **Karmester-kérdés eszkalációs ideje:** ha a karmester X percig nem válaszol a kódolónak, menjen-e közvetlenül emberhez? — *Javaslat: 15 perc után igen, a kártyán jelezve.*
8. **Fókusz alapból:** új felhasználónál a Fókusz vagy a csatornák legyenek az alapnézet? — *Javaslat: a csatornák, amíg a 10. pont mérései nem döntenek.*
