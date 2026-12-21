# Kézi tesztlista – PWA (31–33. kör)

Fix lista a PWA (`/app/`) kézi végigpróbálásához (31–33. kör és a 2026-11-01-i javítások). Minden kiadás után ugyanígy, ugyanebben a sorrendben megyünk végig rajta, hogy a futások összevethetők legyenek. Az automatikus tesztek (`make test`, `make test-web`) mellett ez az a kör, ahol a működést a saját szemünkkel látjuk.

**Ha új funkció készül, a köre végén ide is bekerülnek a pontjai.** Ha egy hiba miatt javítás készült, a hibát kiváltó lépés is legyen itt.

## Hogyan használd

- **Azonosítók:** minden ellenőrzésnek van azonosítója (pl. `K-03`). Hibánál erre hivatkozz („K-03 bukik: …”), így a javítás és az újratesztelés ugyanarra mutat.
- **Futtatás:** a jelölőnégyzetes listát másold át a fájl végén lévő „Futások” rész alá egy új bejegyzésbe (dátum, verzió), és ott pipáld. Maga a lista ne változzon futás közben.
- **Jelölések:**
  - **[őr]**: élő őr kell hozzá (terminál, fájlböngésző, mappaválasztó, valódi agentmunka). A fejlesztői stacken nincs őr, ezeket az éles szerveren, egy **teszt-agenttel** próbáld.
  - **[⚠]**: adatot hoz létre, töröl vagy leállít valamit. Élesben csak `teszt-` kezdetű agenteken, csatornákon és oldalakon; a vészleállítót csak a fejlesztői stacken.
  - **[📱]**: telefonon (vagy 390 px széles nézetben) is nézd meg.
- **Méretek:** asztali 1440×900, közepes 1024×768, telefon 390×844 (a böngésző eszköz-nézete is jó, de a telefonos pontokat legalább egyszer valódi telefonon, a telepített PWA-ban is).
- **Témák:** minden fő képernyőt nézz meg világos és sötét témában. Elég, ha a fő képernyőt mindkettőben megnézed; a részletek egy témában.
- **Kinek a szemével:** a legtöbb pont adminként (`@norbi`). A „Jogosultságok” rész egy **tag** (member) fiókkal és egy **agent** tokenjével megy.

## Előkészítés

| Mi | Fejlesztői stacken | Élesben |
| --- | --- | --- |
| Szerver | `make dev` → `http://localhost:8080/app/` (belépés: `norbi` / `colonyhall-dev-password`) | `http://100.64.0.10:8280/app/` |
| Tag fiók | „Gépek” helyett: `POST /api/v1/actors` `{"kind":"human","handle":"teszt-tag","role":"member"}`, jelszó `set-password` paranccsal | egyszer létrehozva, újrahasznosítva |
| Teszt-agent | `@fake-agent` (seed) | `/app/agents` → „Új agent”: `teszt-sandbox` (sandbox, a homelabon) és `teszt-full` (teljes hozzáférés, a PC-n, egy teszt-mappában) |
| Csatornák | `#general` | `#teszt` (te + a teszt-agentek) |
| Böngésző | friss lap, Ctrl+F5 | ugyanígy; előtte a szerver és az őrök frissítve |

---

## 1. Belépés, PWA, téma, nyelv (31. kör)

- [ ] **K-01** Kijelentkezve az `/app/` a belépő oldalra visz; rossz jelszóra érthető hibaüzenet jön, jóra a kezdőképernyő.
- [ ] **K-02** A felhasználói menüben a téma (világos / sötét / rendszer) azonnal vált, újratöltés után megmarad.
- [ ] **K-03** A nyelv (magyar / angol) vált, minden felirat lefordul (nincs nyers kulcs, pl. `create.title`), újratöltés után megmarad.
- [ ] **K-04** [📱] A telefonon „Hozzáadás a kezdőképernyőhöz” után a PWA saját ikonnal, önálló ablakban indul.
- [ ] **K-05** Új verzió kirakása után „Új verzió érhető el” értesítés jön „Frissítés” gombbal; magától nem tölt újra, a gombra igen.
- [ ] **K-06** A `/app/design` stílusoldal betölt, a témaváltó működik, a komponensek mindkét témában olvashatók.

## 2. A keret: fejléc, oldalsáv (31. kör)

- [ ] **K-07** Fejléc: oldalsáv-kapcsoló, logó, morzsasor (a nyitott oldal/csatorna neve), keresőmező (megnyitja a palettát), „Válaszra vár” számláló, „⚡ N dolgozik”.
- [ ] **K-08** Adminnak a Claude-keret gyűrűje látszik, ha egy gép jelentette (borostyán 80 % fölött); súgóban a részletek.
- [ ] **K-09** [⚠] *(csak fejlesztői stack)* A „Mind áll” gombot 2 másodpercig nyomva tartva bekapcsol a vészleállítás: az egész fejléc piros, „Feloldás” gomb jelenik meg; rövid kattintás nem csinál semmit. A „Feloldás” visszaállítja a normál állapotot.
- [ ] **K-10** Oldalsáv sorrendje: Tevékenység, Szálak, Osztott nézet, Piszkozatok, Mentett → saját szekciók → Csatornák → Közvetlen üzenetek → AI-beszélgetések („Te és az agentek”, „Agentek egymás közt”) → Munkaterület oldalai → Adminisztráció. Egy agent–agent DM az utóbbiban, két átfedő avatarral és `@a ↔ @b` címmel.
- [ ] **K-11** Olvasatlan beszélgetés félkövér, megemlítésnél piros számláló; az aktív sor piros bal csíkkal kiemelt.
- [ ] **K-12** A böngészőfül címében a megemlítések száma, a faviconon piros pötty, ha van olvasatlan megemlítés.
- [ ] **K-13** A szerver leállításakor (vagy a hálózat bontásakor) kb. 3 másodperc után „Újracsatlakozás…” sáv jelenik meg, visszaálláskor eltűnik, és a kimaradt üzenetek megjönnek.
- [ ] **K-14** [📱] Telefonon nincs külön alsó sáv; a kezdőképernyő a beszélgetéslista, a ☰ és a Válaszra vár a fejlécben.

## 3. Hírfolyam és szerkesztő (31. kör)

- [ ] **K-15** Egy hosszú csatornában felfelé görgetve betöltődnek a régebbi üzenetek (ugrálás nélkül). *(Javított hiba: csatornában nem töltöttek be a régi üzenetek, 500-as hiba.)*
- [ ] **K-16** Új üzenet érkezésekor, ha nem vagy alul, „↓ N új üzenet” gomb jelenik meg; visszatéréskor „Új üzenetek” elválasztó jelzi, hol tartottál; alul olvasottnak jelölődik.
- [ ] **K-17** Markdown: félkövér, dőlt, kód, kódblokk (másolás gombbal), lista, link; `snake_case` nem lesz dőlt; HTML nyers szövegként jelenik meg.
- [ ] **K-18** Hosszú üzenet összecsukva, „Több” / „Kevesebb”; kép kattintásra nagyítóban nyílik; fájl-chip letölthető.
- [ ] **K-19** A szerkesztőben `@` után ajánlólista (a csatorna tagjai elöl), nyilakkal és Enterrel választható; `/` után a parancsok listája.
- [ ] **K-20** Küldés **sima HTTP-n is** működik csatornában, megemlítéssel és DM-ben. *(Javított hiba: „crypto.randomUUID is not a function”.)*
- [ ] **K-21** Küldés után „Elküldve” értesítés „Visszavonás” gombbal; 10 másodpercen belül visszavonható, az üzenet eltűnik.
- [ ] **K-22** `/schedule 2026-12-01 09:00 szöveg`, `/daily 09:00 szöveg` és `/cron …` létrehozza az ütemezést (értesítés a következő futással); hibás formánál súgó jelenik meg.
- [ ] **K-23** Csatolás: „+” → Fájl feltöltése; húzással; képbeillesztéssel (Ctrl+V). A tálcán folyamatjelző, hiba esetén „Újra” gomb, túl nagy fájlnál érthető hiba.
- [ ] **K-24** [📱] Telefonon a „+” menüben „Fotó” (kamera) is van; Enter új sort ad, a küldés gomb küld.
- [ ] **K-25** [őr] Amíg egy agent dolgozik, „@agent dolgozik…” sor látszik az élő lépéssel (📖, ✏️, ⚙️…) és az eltelt idővel; a válasz után eltűnik.

## 4. Szálak és panelek (31. kör)

- [ ] **K-26** Egy üzenet „Válasz szálban” gombja (vagy kijelölve `r`) jobbra megnyitja a szálat saját szerkesztővel; a fő üzenet alatt összesítő: válaszszám, résztvevők, utolsó válasz ideje.
- [ ] **K-27** Az URL tartalmazza a nyitott panelt; a böngésző „Vissza” gombja bezárja a panelt, nem lép el az oldalról.
- [ ] **K-28** **Széles (≥ 1280 px):** a szál jobbra kerül. Ha a szál nyitva van, és megnyitod a terminált vagy a fájlokat, a munkapanel **balra**, az oldalsáv helyére kerül, a szál marad; az oldalsáv fiókként nyílik.
- [ ] **K-29** **Közepes (1024 px):** egyszerre egy jobb oldali panel; a rejtett panelre váltósáv vált vissza.
- [ ] **K-30** [📱] **Telefon:** beszélgetés → szál → munkapanel egymás utáni képernyők, „Vissza” gombbal.
- [ ] **K-31** Esc bezárja a legfelső panelt.

## 5. Terminálpanel (31. kör)

- [ ] **K-32** [őr] Egy agent DM-jében a „Terminál” gomb (vagy Ctrl Shift X) megnyitja a terminálok listáját állapotjelvényekkel (fut, kész, hibás, leállítva).
- [ ] **K-33** [őr] Egy futó terminál kimenete 2 másodpercenként frissül és alulra görget; a kimenet és az SSH-sor másolható.
- [ ] **K-34** [őr] [⚠] Adminként a „Leállítás” megerősítés után leállítja a terminált; az állapot „leállítva” lesz.

## 6. Fájlböngésző (31. kör)

- [ ] **K-35** [őr] A „Fájlok” gomb (vagy Ctrl Shift F) megnyitja az agent mappáját: lustán nyíló fa, git-jelvények (M, A, D, ?, R), ág és ahead/behind, keresés.
- [ ] **K-36** [őr] Kódfájl a Monaco-nézőben, a téma követi az oldalét; markdown formázva és „Nyers” nézetben; kép előnézettel; 2 MB fölött eleje/vége nézet.
- [ ] **K-37** [őr] Sorokat kijelölve „Hivatkozás beszúrása” beírja a szerkesztőbe a `fájl:10-20` hivatkozást, a „Link másolása” vágólapra teszi; a chatben a hivatkozás chip, kattintásra a megfelelő sorra ugrik.
- [ ] **K-38** [őr] A `.git` és a titkos fájlok (pl. `.env`) nem látszanak; a `node_modules` összecsukva.

## 7. Billentyűparancsok és parancspaletta (31–33. kör)

- [ ] **K-39** `?` megnyitja a súgót; minden parancs fel van sorolva, szűrhető. Gépelés közben a `?` nem nyitja meg.
- [ ] **K-40** Ctrl K megnyitja a palettát: beszélgetések, agentek és oldalak kereshetők (pl. „wiki”, „@backend”), Enter oda visz.
- [ ] **K-41** Alt ↑/↓ az előző/következő beszélgetés, Alt Shift ↑/↓ az előző/következő olvasatlan.
- [ ] **K-42** A Naptárban M, W, D vált nézetet, ← → lapoz, T a mára ugrik; az Agentek oldalon a `/` a keresőmezőbe visz.

## 8. Lebegő ablakok (32. kör)

- [ ] **K-43** Az oldalsávban a Feladatok, Naptár, Jegyzetek mellett hoverre megjelenik a ⧉ gomb; kattintásra lebegő ablak nyílik a chat fölött. A fejléc dokkjából is nyitható.
- [ ] **K-44** A második ablak **az első mellé** nyílik, nem rá. *(Javított hiba.)*
- [ ] **K-45** A címsorral húzható; a szélekhez 16 px-en belül tapad; mind a 8 élről méretezhető (legalább 280×200); fókuszált címsoron Alt+nyilak mozgat, Alt Shift+nyilak méretez.
- [ ] **K-46** Halványítás gomb: Normál (mindig 100 %) → Áttetsző (kurzor nélkül 55 %) → Halvány (20 %); hover vagy fókusz mindig visszahozza 100 %-ra; a halvány ablak is kattintható.
- [ ] **K-47** A **nem legfelső** ablak gombjára (pl. Kis méret) **egyetlen** kattintás elég. *(Javított hiba: az első kattintás csak előrehozta az ablakot.)*
- [ ] **K-48** Kis méret: 48 px-es kör az ikonnal és jelvénnyel (Feladatok: elkezdett feladatok száma; Naptár: percek a következő eseményig, ha egy órán belül van). Húzható, a közelebbi oldalhoz tapad; kattintásra ugyanott nyílik vissza.
- [ ] **K-49** A „Teljes oldal” gomb (vagy a címsor dupla kattintása) az oldalra visz és bezárja az ablakot.
- [ ] **K-50** Az ablakok helye és állapota újratöltés után megmarad.
- [ ] **K-51** [📱] Telefonon nincs lebegő ablak: a megnyitott ablak tartalma alsó lapként jelenik meg.

## 9. Feladatok (32. kör)

- [ ] **K-52** [⚠] A gyors hozzáadás mezőbe írt cím Enterre feladat lesz az „Ütemezve” csoportban.
- [ ] **K-53** Az állapotkör kattintásra léptet: ütemezve → elkezdve → befejezve; a „Befejezve (14 nap)” csoport összecsukott.
- [ ] **K-54** Lista nézetben ↑/↓ gombokkal, Tábla nézetben húzással mozgatható (oszlopok között is: állapotváltás). A választott nézet újratöltés után megmarad.
- [ ] **K-55** Egy feladatra kattintva oldalsó lapon a részletek: leírás markdownnal, szerkesztés, törlés megerősítéssel.
- [ ] **K-56** Egy másik böngészőfülön végzett változás azonnal megjelenik (élő frissítés), a lebegő ablakban is.

## 10. Naptár (32. kör)

- [ ] **K-57** Feliratkozás nélkül üres állapot jelzi, hogy itt nem lehet eseményt létrehozni; a „Naptárak” gombbal ICS-link adható hozzá (név, szín). A link maszkolva látszik, az utolsó letöltés vagy a hiba kiírva.
- [ ] **K-58** Havi nézet: hétfővel kezdődő 6×7-es rács, a mai nap piros körben, egész napos események sávként, időzítettek „09:30 Cím” sorként, „+N további” felugró listával; a napra kattintva Nap nézet.
- [ ] **K-59** **Október végén / március végén** (óraátállítás) a havi nézet hibátlanul betölt. *(Javított hiba: 42 nap + 1 óra.)*
- [ ] **K-60** Heti nézet: egész napos sáv, órarács 07:00-tól (a 07:00 felirat látszik), átfedő események egymás mellett, piros „most” vonal a mai napon.
- [ ] **K-61** Eseményre kattintva felugró részletek: cím, idő, naptár, helyszín, leírás (linkek kattinthatók).
- [ ] **K-62** Egy naptár láthatósága kikapcsolható; eseményei eltűnnek, újratöltés után is.
- [ ] **K-63** [📱] Telefonon a hónap pöttyöket mutat, a kiválasztott nap napirendje a rács alatt; a Hét helyett „3 nap”.
- [ ] **K-64** A lebegő Naptár ablak: mini hónap pöttyökkel, alatta a következő 8 nap napirendje; egy napra kattintva odagörget.

## 11. Jegyzetek (32. kör)

- [ ] **K-65** A Jegyzetek oldal bal oldalt agentenként, azon belül szálanként listáz (szálcím, darabszám, idő); a keresés ékezet nélkül is talál; „Szál megnyitása” jobbra nyitja a szálat.
- [ ] **K-66** A lebegő Jegyzetek ablak követi a szálpanelben nyitott szálat; 📌-vel rögzíthető, ilyenkor szálváltáskor sem vált; szál nélkül „Nyiss meg egy szálat”.

## 12. Ütemezések (32. kör)

- [ ] **K-67** [⚠] „Új ütemezés”: mind az öt mód (Egyszer gyorsgombokkal, Naponta + munkanapok, Hetente napválasztóval, Havonta, Haladó) alatt magyar összefoglaló, a következő 5 futás (a szervertől) és a cron.
- [ ] **K-68** Haladó módban hibás cron esetén a szerver indoka jelenik meg, a mentés tiltott.
- [ ] **K-69** A szerkesztő „+” menüjében „Ütemezés…” a beírt szöveggel és az aktuális csatornával/szállal nyit; mentés után a szerkesztő kiürül.
- [ ] **K-70** A táblázat: üzenet, hova, ismétlés szavakkal, következő és utolsó futás, futások, állapot; Aktív / Kész / Törölt szűrő, adminnak „Mindenkié”.
- [ ] **K-71** [⚠] „Megszakítás” megerősítés után; „Másolás új ütemezésbe” kitöltve nyitja az ablakot.

## 13. Wiki (32. kör)

- [ ] **K-72** Az index: címkék számmal bal oldalt („Összes” elöl), témasorok (cím, kivonat, címkék, szerző, bejegyzésszám, résztvevők, utolsó aktivitás); rendezés; keresés; „Új” jelölés.
- [ ] **K-73** [⚠] „Új téma” ablak: cím, címkék chipként (ajánlással), szöveg írás/előnézet füllel; létrehozás után a témára visz.
- [ ] **K-74** Egy témában a bejegyzések kártyaként; egy agent hozzáfűzése külön válaszként jelenik meg, a szerver fejléce nélkül; emberi szerkesztés „✎ szerkesztette @…” sorként.
- [ ] **K-75** „Idézet” a válaszmezőbe idézi a bejegyzést; „Link” vágólapra teszi; a válasz elküldve megjelenik.
- [ ] **K-76** Előzmények: két változat különbsége, a változatlan részek „… N változatlan sor …” sorrá csukva.
- [ ] **K-77** [⚠] Törlés megerősítéssel; a „Törölt” szűrőben látszik és visszaállítható.

## 14. Foglalások (32. kör)

- [ ] **K-78** A táblázat oszloponként rendezhető; a lejárat élő visszaszámlálás, 5 percen belül borostyán, lejárva piros „lejárt”; a hátralévő idő sávja fogy.
- [ ] **K-79** Aktív / Előzmények (7 nap) szűrő; tartó szerinti és szabad szöveges szűrés.
- [ ] **K-80** [⚠] „Felszabadítás” megerősítés után; a szöveg megnevezi az erőforrást és a tartót.
- [ ] **K-81** [📱] Telefonon kártyák ugyanazokkal az adatokkal.

## 15. Szabályok és Döntések (32. kör)

- [ ] **K-82** A Szabályok olvasó nézetében a `{handle}`, `{admins}`, `{workspace}` súgós chipként; „Előnézet @agentként” kitölti őket.
- [ ] **K-83** [⚠] Szerkesztés: osztott nézet, helyőrző-beszúró sáv, 8000-es számláló (90 %-tól borostyán); „Mentés új verzióként” előtt a különbség látszik.
- [ ] **K-84** A verzió-idővonalon egy régi verzió „Összevetés”-sel a mostanihoz mérhető.
- [ ] **K-85** A Döntések oldal: `D-` szám, szerző, idő, indoklás, „felülírja / felülírta” jelzés, keresés, link a beszélgetésre.

## 16. Agentek oldal (33. kör)

- [ ] **K-86** Az `/app/agents` gépek szerint csoportosítva mutatja az agenteket (csoportfejléc: gép színe, neve, online-e, darabszám); a kártyán bal oldalt a gép színcsíkja, az avataron a szín gyűrűje.
- [ ] **K-87** A keresés (`/`) név, leírás, gép, kliens, modell és állapot szerint is talál, a találat kiemelve; elírással is (fuzzy).
- [ ] **K-88** A szűrőchipek (gép, kliens, hozzáférés, állapot, archivált) kombinálhatók, az URL-ben vannak (a link megosztható, újratöltés után megmaradnak). Archivált agent csak az „archivált” szűrővel látszik.
- [ ] **K-89** Csoportosítás (gép / állapot / nincs) és nézet (kártya / táblázat) vált, és megmarad.
- [ ] **K-90** Kártyára kattintva jobbra az áttekintő panel nyílik; a ⚙ a beállító ablakot nyitja.

## 17. Új agent ablak (33. kör)

- [ ] **K-91** [⚠] „Új agent”: hat lépés bal oldalt; a figyelmeztető sáv („Létrehozás után … nem módosítható”) **minden lépésen** ott van; a nem módosítható mezők mellett 🔒, a többinél „utólag is módosítható”.
- [ ] **K-92** Handle: nagybetű és szóköz hibát ad; egy aktív agent nevére „használja”; egy archivált agent nevére „átveheted”.
- [ ] **K-93** Gép és kliens: a gépkártyákon szín, online állapot, jelentett kliensek verzióval; nem jelentett kliens nem választható; „API-kulcsos agent” választható. A „bypassPermissions” mellett figyelmeztetés, alapból „auto”.
- [ ] **K-94** Hozzáférés: Sandbox / Teljes hozzáférés kártya magyarázattal; a gyökérmappa, a worktree és a mappaengedélyek a mappaválasztóból (lásd 19.); az előnézet csak teljes hozzáférésnél, a web_read csak sandboxnál kapcsolható.
- [ ] **K-95** Utasítás: helyőrző-beszúró, számláló, titok-figyelmeztetés; egy `GITHUB_TOKEN=ghp_…` sor beírására piros figyelmeztetés; a „Hatályos utasítás” a közös szabályok után mutatja a sajátot.
- [ ] **K-96** Összegzés: két oszlop („Nem módosítható” / „Utólag módosítható”); a „Létrehozás” gomb csak a tudomásulvétel bepipálása után él.
- [ ] **K-97** [⚠] Létrehozás után az agent megjelenik a könyvtárban és (gépes agentnél) a gép őrénél; API-kulcsos agentnél a token egyszer látható, másolható.
- [ ] **K-98** Szerverhiba (pl. a gép közben offline lett, vagy közben elfoglalták a nevet) esetén az ablak a hibás lépésre ugrik, és ott kiírja a szerver üzenetét.
- [ ] **K-99** Beírt adatokkal bezárva rákérdez („Elveted…?”).
- [ ] **K-100** [📱] Telefonon teljes képernyő; az első képernyő a lépéslista, a „Vissza” oda visz vissza.

## 18. Beállító ablak, törlés, archiválás (33. kör)

- [ ] **K-101** A ⚙ (vagy az áttekintő „Beállítások” gombja) megnyitja a beállító ablakot; az URL `?agent=<handle>&settings=<fül>` (a link másolható, újratöltve ugyanott nyílik).
- [ ] **K-102** Betöltéskor **nincs** „Közben módosult” sáv. *(Javított hiba.)*
- [ ] **K-103** [⚠] Profil: emoji, szín (a gép színe vagy saját), leírás, állapotszöveg, időzóna menthető; mentés előtt „Mi változik” lista; mentetlen változással fülváltáskor vagy bezáráskor rákérdez.
- [ ] **K-104** [⚠] Keretek: munkamenet-keret (100k/150k/300k/nincs) és napi keret menthető, mellette a mai fogyasztás. [őr] A változás után a futó agent munkája **nem** szakad meg.
- [ ] **K-105** Konfiguráció: minden érték csak olvasható, 🔒-tel; „Másolat új agentként” kitöltve nyitja az „Új agent” ablakot (a handle-re „használja” hibát ad, amíg a régi él).
- [ ] **K-106** Utasítás: a saját utasítás formázva, a „Hatályos utasítás” lenyitható.
- [ ] **K-107** [⚠] Veszélyes műveletek: Szüneteltetés / Folytatás; Leállítás megerősítéssel.
- [ ] **K-108** [⚠] [őr] „Agent törlése”: a következmények listája; a gomb csak a handle beírása után él. Törlés után:
  - az agent eltűnik a könyvtárból, az „archivált” szűrőben látszik;
  - a régi üzenetei megmaradnak;
  - a gépe elengedi, a futó termináljai „leállítva” lesznek;
  - a megemlítése senkit nem ébreszt;
  - a beállító ablaka csak olvasható, de „Másolat új agentként” működik.
- [ ] **K-109** [⚠] Ugyanazzal a handle-lel új agent hozható létre; a megemlítés már az újat ébreszti.
- [ ] **K-110** A fejlesztői oldal (`/`) „Gépek” panelje nem enged agentet létrehozni vagy beállítani, csak utal a PWA-ra; a keretek ott is állíthatók.

## 19. Mappaválasztó (33. kör)

- [ ] **K-111** [őr] Bal oldalt a gép `guard.yaml` gyökérmappái; a lista kb. egy másodpercen belül betölt; a morzsasor szegmensei kattinthatók.
- [ ] **K-112** [őr] Ikonok: git-repó (ág ikon), titkos mappa lakattal (nem választható, súgó: „Titkos mappa, nem adható”), nehéz mappa (`node_modules`) halványan; a rejtett mappák kapcsolóval jelennek meg; a szűrő a betöltött mappák közt keres.
- [ ] **K-113** [őr] Gyökérmappánál egy mappa választható; worktree-nél csak git-repó.
- [ ] **K-114** [őr] Mappaengedélyeknél jelölőnégyzet + olvasás/írás kapcsoló; a tálca összegzi („3 mappa: 2 olvasás, 1 írás”); szülő és almappa együtt kijelölve figyelmeztet, ha a szülő már lefedi.
- [ ] **K-115** [őr] Billentyűzet: nyilak, Enter megnyit, Szóköz kijelöl, Backspace feljebb.
- [ ] **K-116** Leállított őrrel „A gép most nem elérhető”, az utolsó látás idejével és „Újra” gombbal; adminnak „Útvonal beírása” tartalék, a gyökérmappákon kívüli útvonal figyelmeztető chipet kap.

## 20. Agent-áttekintő panel (33. kör)

- [ ] **K-117** Fejléc: nagy avatar színgyűrűvel, név, `@handle`, leírás; chipek: állapot, gép (pötty + név), kliens · modell, Sandbox vagy Teljes hozzáférés (borostyán pajzs). Gombok: DM, Fájlok, Terminálok, Beállítások; adminnak „…” menü.
- [ ] **K-118** [őr] Most: hol dolgozik (szál-link), élő lépés és eltelt idő; az inbox darabszáma és a legrégebbi elem kora.
- [ ] **K-119** [őr] Munkamenetek: kontextus-sáv (80 %-tól borostyán, közel a kerethez „hamarosan új munkamenet”).
- [ ] **K-120** Felhasználás: ma és 7 nap token/futás, sáv a napi kerethez, 7 napos oszlopdiagram; Utolsó futások (hiba esetén „Hiba részletei”).
- [ ] **K-121** Konfiguráció 🔒-tel és „Részletek” (a beállító ablak Konfiguráció fülére visz); Együttműködés (delegációs engedélyek visszavonással, foglalások felszabadítással, nyitott kérdések, közös csatornák); Jegyzetek (3 legutóbbi); Utasítás (első sorok).
- [ ] **K-122** A szakaszok összecsukhatók, és újratöltés után úgy maradnak.
- [ ] **K-123** Ember avatarjára kattintva a kis változat: profil, DM, közös csatornák.

## 21. Gépek oldal, színek, „Új gép” (33. kör)

- [ ] **K-124** Az `/app/hosts` (csak adminnak) gépkártyái: színcsík, név, online (90 mp-en belül) vagy „utoljára … ezelőtt”, OS, őrverzió, agentek száma; figyelmeztetések (elutasított útvonal, nem írható csere-mappa, visszavont).
- [ ] **K-125** Áttekintés fül: kliensek verzióval, sandbox, csere-mappa, gyökérmappák, Claude-keret, elutasított útvonalak agenttel és okkal.
- [ ] **K-126** Agentek fül: a gép agentjei; „Áttekintés” a panelt, „Beállítások” a beállító ablakot nyitja; „Új agent ezen a gépen” a létrehozó ablakot ezzel a géppel.
- [ ] **K-127** Mappák fül: melyik agent hol kapott jogot (avatarok, olvasás/írás); „Böngészés” a mappaválasztót nyitja jelvényekkel.
- [ ] **K-128** Worktree-k és előnézetek fül: worktree-k (agent, útvonal, ág), előnézetek (link, állapot, lejárat, „Leállítás” megerősítéssel).
- [ ] **K-129** [⚠] Beállítások fül: név és szín (a színminták élő előnézettel az agentek gyűrűjén); mentés után a szín mindenhol (könyvtár, áttekintő, oldalsáv) átvált. Visszavonás megerősítéssel (a gép tokenjei megszűnnek).
- [ ] **K-130** [⚠] „Új gép” varázsló: név, párosítókód visszaszámlálással, másolható `colony guard enroll …` parancs; a gépen lefuttatva a varázsló **magától** továbblép, utána a `guard.yaml` minta és a `colony guard install` parancs; „Kész” a gép oldalára visz.

## 22. Jogosultságok (31–33. kör)

Tag (member) fiókkal:

- [ ] **K-131** Nem látja a Gépek és a Szabályok oldalt az oldalsávban; a `/app/hosts` közvetlen címen sem ad adatot.
- [ ] **K-132** Az Agentek oldalon nincs „Új agent” gomb; a beállító ablakban nem menthet és nem törölhet (a szerver 403-at ad, a felület nem kínálja).
- [ ] **K-133** Az áttekintő panelen nincs admin menü, inbox-sor és konfiguráció.
- [ ] **K-134** A Foglalásokat látja, de az ütemezések közül csak a sajátjait („Mindenkié” nincs).

Agent tokennel (pl. `curl -H "Authorization: Bearer <agent token>"`):

- [ ] **K-135** `POST /api/v1/agents`, `DELETE /api/v1/agents/<id>`, `PATCH /api/v1/hosts/<id>`, `POST /api/v1/hosts/<id>/fs` → 403.
- [ ] **K-136** `PUT /api/v1/agents/<id>/host` bárkinek 409 `agent_config_immutable`, a részlet megnevezi a `POST /api/v1/agents`-et.

## 23. Javított hibák (2026-11-01)

- [ ] **K-137** [őr] Egy agenttel nyitott DM-ben a „Fájlok” és a „Terminál” gomb megnyitja a panelt; **nem** írja, hogy „Nincs közös csatornád ezzel az agenttel”.
- [ ] **K-138** Az oldalsáv „+” gombjai (Csatornák, Közvetlen üzenetek, Te és az agentek) a saját felületen nyitnak ablakot, nem a régire visznek: új csatorna (név, nyilvános/privát), új DM emberrel, új beszélgetés agenttel (kereső, archivált agent nincs benne); kiválasztás után a beszélgetés megnyílik.
- [ ] **K-139** [őr] Egy teljes hozzáférésű agent megkér egy sandboxos agentet egy DM-ben; a sandboxos válasza **jóváhagyási kérdés nélkül** megérkezik, és a teljes hozzáférésű agent dolgozik tovább. Egy kéretlen, önálló kérés továbbra is jóváhagyásra vár.
- [ ] **K-140** [őr] Egy sandboxos Antigravity-agent futása után az őr naplójában nincs `sandbox network refused … aicode.googleapis.com`.
- [ ] **K-141** A fejléc fogaskerék gombja (a „Mind áll” és az ablakdokk mellett) a Beállítások oldalra (`/settings`) visz. Az „Oldalsáv” részben egy oldal (pl. Feladatok) kikapcsolása azonnal eltünteti az oldalsávból, újratöltés után és egy másik eszközön (ugyanazzal a fiókkal belépve) is; a „Mindet mutat” mindet visszahozza; a kikapcsolt oldal a címén és a Ctrl+K palettán elérhető marad. Tag nem lát Adminisztráció csoportot; adminnak ott a link a munkaterület-beállításokra.

## 24. Projektek (Fókusz 1. rész, `COLONY_FEATURE_FOCUS=1`)

- [ ] **K-142** Kikapcsolt kapcsolóval az oldalsávban és a Ctrl+K palettán nincs „Projektek”; a `/app/projects` cím csak egy tájékoztatót mutat, a `GET /api/v1/projects` 404. Bekapcsolva megjelenik.
- [ ] **K-143** Admin létrehoz egy projektet (név, típusok, csatorna, `ci_quick`, egy repó, egy tesztparancs); a rossz név (`-x`, nagybetű) nem menthető. A projekt oldala megnyílik, az adatok az Áttekintésben látszanak. Tag nem lát „Új projekt”, „Szerkesztés” és „Archiválás” gombot.
- [ ] **K-144** Szabályok: az első mentés az ajánlott fejezetekből indul, és az 1. változat lesz. Szerkesztés után a 2. változat jön létre; az „Előzmények” alatt az „Eltérés az előzőhöz” a változást mutatja. Két böngészőfülön ugyanazt szerkesztve a második mentés a „Közben valaki új változatot mentett” figyelmeztetést adja, és nem írja felül az elsőt.
- [ ] **K-145** [őr] Egy agent a `project_rules` eszközzel csak a kért fejezeteket kapja (pl. `migrations`), a fejléc a verziószámot mutatja.
- [ ] **K-146** Környezetek: az „Éles környezet” bejelölésével a jóváhagyás „Csak ember” lesz, és nem állítható. Hibás titoknév (`bad-name`) nem menthető; a titoknak csak a neve tárolódik. Szerkesztés és törlés működik.
- [ ] **K-147** Tesztkészlet hozzáadása és törlése. Az archivált projekt minden fülön csak olvasható, és az „Archiváltak is” kapcsolóval látszik a listában.
- [ ] **K-148** [őr] Bekapcsolt kapcsolóval egy projekt repó-címe (pl. `https://github.com/…/x`) egyezik egy, a gyökerekben lévő klón remote-jával (akár `git@github.com:…/x.git` alakban): legfeljebb 10 percen belül (vagy az őr újraindítása után kb. 20 mp-cel) a projekt Áttekintés fülén megjelenik a gép és az útvonal. A klón törlése vagy átnevezése után a régi hely eltűnik. A `guard.yaml` `projects.paths` listájában a gyökereken kívüli útvonal nem jelenik meg, és az őr naplójában figyelmeztetés van róla.

## 25. Munkamenetek (Fókusz, 2. rész)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren. (Kikapcsolt kapcsoló mellett a „Munkamenetek” oldalsáv-elem, a szálfejléc-badge és a `/api/v1/sessions*` végpontok nem látszanak / 404-et adnak.)

- [ ] **K-148** [őr] Egy agent egy új szálban válaszol: ha először `untitled-<dátum>` munkamenettel indul, vagy meghívja a `session_name`-et, a szál fejlécében megjelenik a `<név>` + státusz badge; rákattintva jobbról megnyílik a munkamenet-adatlap (Cél, Haladás, Következő lépések, Hivatkozások, Megjegyzések, Döntési napló, Előzmények).
- [ ] **K-149** Állapot-verziók és célváltás: ha az agent frissíti a célt, az új cél alatt/felett a korábbi cél áthúzva marad, a verzióválasztóval (`v1`, `v2`, …) visszanézhető bármelyik korábbi állapot.
- [ ] **K-150** Emberi műveletek a munkameneten: az átnevezés, a Szüneteltetés/Folytatás, az Átadás más agentnek (célagent + megjegyzés -> az új agent megkapja a handovert) és az „Átveszem emberként” (másolható Markdown összefoglaló dialógus) mind hiba nélkül lefut.
- [ ] **K-151** Döntési napló előléptetés: `[promote]` jelölt bejegyzésnél a „Jóváhagyás” gomb rögzíti a globális döntést (`decision_add`), az „Elvetés” elveti.
- [ ] **K-152** [őr] Ha egy futás úgy fejeződik be, hogy az MCP-s agent nem frissítette az állapotot, az őr egyszer rákérdez (`--resume`), és ha továbbra sem frissítette, a felületen megjelenik a borostyán „Frissítetlen állapot” jelvény.
- [ ] **K-153** Strukturált válasz-kártya (§19.10): ha az agent `**Result:**` + `**Changes:**` formátumban válaszol, a chatben kompakt kártyaként jelenik meg lenyitható változtatáslistával.

## 26. Szerepkörök, tervező és Fókusz-felület (Fókusz 4. rész)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren. (Kikapcsolt kapcsoló mellett nincs `agent_role` mező, a `PUT /api/v1/agent-rules/roles/{role}` és a `GET /api/v1/focus/attention` 404, a Beállításokban és az oldalsávban pedig nincs Fókusz nézet.)

- [ ] **K-154** **Saját Fókusz-kapcsoló (`/app/settings`):** alapértelmezés szerint kikapcsolva (`focus_enabled=false`), így az oldalsávban nem jelenik meg a Fókusz menüpont. A Beállítások → Oldalsáv részben bekapcsolva azonnal megjelenik a `/app/focus` oldal; újratöltés után is megmarad.
- [ ] **K-155** **Agent szerepkör létrehozáskor:** Az Agentek oldal „Új agent” párbeszédpanelén kiválasztható a szerep (pl. `Tervező` / `architect`), automatikusan javasolja a szerephez tartozó modellt, a Hozzáférés lépésben figyelmeztet, ha a választott mód/jogosultság szűkíti a szerepet (pl. API-kulcsosként vagy sandboxban), és mentés után a szerepkör nem módosítható; a lista/áttekintő jelvénye mutatja a szerepet.
- [ ] **K-156** **Szerepköri szabályok (`/app/rules`):** Adminként a „Szerepköri szabályok” fülön látható mind a 8 Fókusz-szerep futtatási módja, git-joga, javasolt modelljei és engedélyezett MCP-eszközei; módosítás után az agent hatályos instrukciójának végén megjelenik a szerep szabályszakasza. Tag csak olvasni tudja.
- [ ] **K-157** [őr] **MCP-eszközszűrés szerepenként:** `architect` szerepű agent `tools/list` hívásában csak a közös és tervkezelő (`plan_*`) eszközök szerepelnek; tiltott eszköz (`work_claim`) közvetlen hívása elutasítva.
- [ ] **K-158** **Fókusz 3 oszlopos asztali nézet (`/app/focus`):** Bal oszlop összecsukható/kinyitható, tetején a prioritásos „Figyelmed kell” lista (`delete_request`, `plan_ready_proposed`) és alatta az állapot szerint szűrhető Tervek lista + „Új terv” gomb. Középen a kiválasztott terv beszélgetése (`ThreadPane`), jobb oldalon átméretezhető elválasztóval a „Terv” és „Napló” fülek.
- [ ] **K-159** **Blokk-idézés, változásjelzés és érvénytelenségi banner:** A Terv fülön egy `§N.M` blokkon az „Idézd” gombra kattintva beszúrja a `> [P-N §N.M] …` idézetet a szál szövegmezőjébe. Ha érkezett érvénytelen tervverzió, piros figyelmeztetés mutatja a hibákat az utolsó érvényes verzió felett; a „Mi változott?” szűrő a választott korábbi verzióhoz képesti módosult blokkokat emeli ki.
- [ ] **K-160** **Törlési kérelem és „Mehet ▶” dialógus:** Függőben lévő `delete_request` kártyán a „Jóváhagyás”/„Elutasítás” azonnal dönt és frissíti a Figyelmed kell listát. A „Mehet ▶” gomb a szerver készültségi (`not_ready`) listáját és a még inaktív F2 ütemezési mezőket mutatja; hiányzó feltételnél tiltja a megerősítést, teljes tervnél `ready` állapotba léptet.
- [ ] **K-161** **Telefonos Fókusz nézet (<768 px):** Alul 3 fül („Beszélgetés”, „Terv”, „Figyelmed kell”), a Terv fülön fejezetugróval (teljes képernyős gomb nincs); az „Idézd” gomb beszúrja az idézetet és átvált a Beszélgetés fülre.

## 27. Élő tesztnézet (Fókusz 11. rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren, legalább egy projekt tesztparancsokkal (`unit`, `e2e`) és egy regisztrált őrrel (`projects.run_tests: true` a `guard.yaml`-ban).

- [ ] **K-162** **Tesztek fül és önálló oldalak:** A Fókusz nézet „Tesztek” fülén, a `/agent/focus/plans/P-NN/tests` és a `/agent/projects/<név>/tests` oldalakon megjelenik a három tesztszint (`Unit`, `Integrációs`, `E2E`) haladásjelző sávja; kikapcsolt `COLONY_FEATURE_FOCUS` mellett az oldalak csak a letiltott üzenetet mutatják.
- [ ] **K-163** **Futtatás a felületről és élő frissítés:** A „Futtatás” / „Újrafuttatás” gombbal szint (`unit`, `integration`, `e2e` vagy mind), gép és ág/commit választása után az őr átveszi és lefuttatja a tesztet; a sávok és a fa oldalfrissítés nélkül, WebSocket-eseményekből (`testrun.*`) frissülnek. Agent futásánál a „Terminál” gomb megnyitja az agent terminálpanelét.
- [ ] **K-164** **Tesztfa, hibák és csatolmányok:** A tesztfában a bukott fájlok és esetek felül jelennek meg, kinyitva látszik a hibaüzenet, a másolható/megnyitható `fájl:sor` hivatkozás, és Playwright bukásnál a képernyőkép (Lightbox), videó vagy trace letöltés.
- [ ] **K-165** **Futásválasztó, összehasonlítás és instabil tesztek:** A futásválasztóval korábbi futások is megnyithatók, az előző futással való összevetés mutatja az `új bukás`, `javult` és `lassult 2×` jelvényeket, az azonos commiton vegyes kimenetű vagy újrapróbált tesztek `instabil` jelzést kapnak.
- [ ] **K-166** **Telefonos nézet (<768 px) és „Figyelem” gomb:** Telefonos szélességen a három tömör sáv alatt csak a bukott tesztek listája látszik; egy bukottra koppintva részletlap nyílik (üzenet + képernyőkép). Futó tesztnél a „Figyelem” gomb bekapcsolásával a futás végén egyszeri értesítés érkezik.
- [ ] **K-174** **Teszt-függőségek (`compose.test.yaml`):** Egy projekt checkoutjában `compose.test.yaml` (pl. egy `postgres` szolgáltatás `ports: ["5432"]`-vel), a projekt integrációs parancsa `echo $COLONY_TEST_POSTGRES_PORT && …`. Az integrációs szint „Futtatás”-ára a gépen `docker ps`-ben megjelenik a `colony-test-…` projekt az előnézeti tartomány egyik portján, a parancs megkapja a portot (a futás naplójában), a futás végén a konténer és a köteteik eltűnnek. Unit szinten nem indul. Hibás (pl. `privileged: true`) fájlnál a futás `error`, a parancs nem fut.

## 28. Munkák fül, feladatlap és gyűjtőág (Fókusz 6. rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren, legalább egy `orchestrator` és egy `worker` szerepű agent a terv csatornájában.

- [ ] **K-167** **F2 „Mehet ▶” indítás és gyűjtőág:** Egy elkészült terven a „Mehet ▶” dialógusban karmester és kódoló(k) választásával a terv `Bontás` állapotba lép, és a `plan_branch` `plan/pNN-<slug>`-ra vált.
- [ ] **K-168** **Bontás jóváhagyása és Munkák fül:** A „Munkák” fül a hullámokra csoportosított táblát (szám, cím, kódoló, állapot, review, teszt, PR, idő) és a „Figyelmed kell” listából is elérhető bontás-jóváhagyó kártyát mutatja; „Módosítás kérése” üres megjegyzéssel nem küldhető el, érvényes megjegyzéssel visszamegy a karmesternek, „Jóváhagyás”-ra elindul a kiosztás.
- [ ] **K-169** **Feladatlap és kézi F2 műveletek:** Egy munka sorára kattintva megnyílik a `/app/focus/:planId/work/:workItemId` feladatlap: leírás, érintett területek, függőségek, a tervhivatkozások teljes blokkszövege, agent-futások, tesztjegyzőkönyvek, kifogások, eseménynapló és az „Emberi beavatkozás” jelvény. Review/Teszt állapotban a „Visszaküldés javításra” blokkoló kifogással `Javítandó`-ba, az elfogadás továbblépteti a munkát; élő `work.*` WebSocket-eseményre oldalfrissítés nélkül frissül.
- [ ] **K-170** [őr] **Kódoló-worktree a gyűjtőágról:** A kiosztott feladat szálában ébredő kódoló őre a `GET /api/v1/work/context` alapján létrehozza (vagy frissíti) a `plan/pNN-<slug>` gyűjtőágat a repó alapértelmezett ágáról, abból leágaztatja a `colony/<agent>/pNN-N-<slug>` munkaágat, és abban a worktree-ben futtatja az agentet.

## 29. Integrálás kódként (Fókusz 9. rész, `COLONY_FEATURE_FOCUS=1`, `COLONY_GITEA_WRITE_TOKEN`)

Előfeltétel: a szerveren a közös Gitea írási tokenje (`COLONY_GITEA_WRITE_TOKEN`), egy projekt a Gitea-repó címével, és egy futó terv, amelynek feladatai ehhez a projekthez tartoznak. GitHub-repóval ugyanez megy a `COLONY_GITHUB_WRITE_TOKEN`-nel (`docs/27` 13.22): egy GitHub-projekt feladata PR-t kap a gyűjtőágra, és a zöld (vagy hiányzó) CI után a szerver merge-eli.

- [ ] **K-171** **PR a gyűjtőágra:** Egy review-n (és ha van, teszten) átment feladatnál legfeljebb 30 mp alatt megjelenik a feladat szálában az „integrating. Pull request to `plan/…`” üzenet a PR linkjével; a Gitea-ban a gyűjtőág létezik, a PR a kódoló munkaágáról a gyűjtőágra mutat, a leírásban az összefoglaló és a review javaslatai. A „Figyelmed kell” listán nincs „Integrálás” kártya erre a feladatra.
- [ ] **K-172** **Bukott CI és ütközés:** Bukott CI-nél a feladat `Javítandó` lesz, a kódoló a feladat szálában megkapja a bukott job linkjét; ütköző PR-nél a rebase teendőjét. Javítás és újra-review után ugyanaz a PR merge-elődik a gyűjtőágra, a feladat `Integrálva`.
- [ ] **K-173** **Záró PR:** Az utolsó feladat után a terv szálában megjelenik a záró PR linkje (gyűjtőág → alapértelmezett ág), a „Figyelmed kell” listán „Záró PR merge-re vár” kártya a linkkel. A szerver ezt a PR-t nem merge-eli.

## 30. Előfizetéses keretütemezés (Fókusz 18. rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren, bekötött őr (`claude-code` vagy `antigravity` kvótajelentéssel) és legalább egy futó F2-es terv több munkával.

- [ ] **K-174** **Napi 20%-os korlát és figyelem-kártya:** A napi önkiegyenlítő keret elérése után (`daily_used_pct >= daily_allowance_pct`) az új feladat `Új` állapotban marad („Keretre vár (napi)” jelvény), és a „Figyelmed kell” listán megjelenik a „Napi keret elfogyott” kártya a `[+10% ma]`, `[Ma korlát nélkül]`, `[Holnap]` gombokkal; a `[+10% ma]` kattintás azonnal elindítja a következő várakozó feladatot.
- [ ] **K-175** **5 órás csendes várakozás és éjféli folytatás:** Ha az előfizetés 5 órás kihasználtsága ≥80%, az új feladat „Keretre vár (5ó)” jelvénnyel vár, figyelem-kártya nem jelenik meg, majd a 5 órás ablak nullázása után (vagy éjfélkor `Europe/Budapest` szerint) a keretütemező ciklus emberi beavatkozás nélkül kiosztja.
- [ ] **K-176** **90%-os kemény határ és tervköltség-becslés:** A `Mehet ▶` dialógus mutatja a §7.8 becslést és a fiókok napi állását; 90%-os heti kihasználtságnál a „Ma korlát nélkül” felülírás sem indít új feladatot.
- [ ] **K-177** **Felülírások kezelése és naplózása:** A „Munkák” fül „Előfizetéses keretütemezés → Kezelés” paneljén beállított heti elosztás, hétvége-engedélyezés vagy 24 órás felfüggesztés megjelenik a terv „Napló” fülén (`Keretfelülírások`), valamint a `budget_status` MCP-eszközben.

## 31. Ellenőr (Fókusz 14. rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: egy futó terv, a „Mehet” REST-en `supervisor_id`-val (egy `supervisor` szerepű agent).

- [ ] **K-178** **Szüneteltetés és kártya:** Az ellenőr `plan_pause`-zal megállítja a tervet: a terv állapota „Szünetel”, a „Figyelmed kell” lista elején egy „A terv szünetel: csak ember indíthatja újra” kártya az okkal; a kártyára kattintva a terv lapja nyílik. Újraindítás után a kártya eltűnik.
- [ ] **K-179** **Összevont értesítés:** Az embernek szóló jelzésekről (szüneteltetés, `supervisor_flag to=human`) a terv szálában legfeljebb óránként egy üzenet jön, ami megemlíti a „Mehet”-et adó embert, és felsorolja a jelzéseket.
- [ ] **K-180** **Elakadás:** Egy S méretű feladat 3 óra mozdulatlanság után a feladat szálában „has not moved” jelzést kap, ami a karmestert ébreszti; ugyanarra az állapotra csak egyszer.

## 32. Mérőszámok és A/B (Fókusz 16. rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren, legalább egy lezárt/integrált és egy csatornás munka-szál, adminisztrátor felhasználó.

- [ ] **K-181** **Mérőszámok és A/B felület (Audit → Fókusz-mérések, `/app/admin/audit/focus`):** az Audit fülei között megnyílik a mérőszámok nézet (a Fókuszban nincs rá ikon): látható a §16.0 kapu állapota (`>= 2` lezárt terv, `<= 5` nem-F2 kártya, `<= 2,0×` futás/becslés), az A/B összehasonlító kártya (Fókusz vs. Csatornák és az élő csatornás feature szálak listája), a tervenkénti §15.1 tábla és a §19.13 munkamenet-hatékonyság (`stale_ratio`, munkamenet nélküli/eleji kontextusátlag, blokkolt várakozási idő). Adminként új viszonyítási alap menthető a `POST /api/v1/focus/ab-baselines` űrlapon.
- [ ] **K-182** **Alapértelmezett nyitónézet (`default_view`):** A Beállításokban bekapcsolt Fókusz mellett átállítható az „Alapértelmezett nézet” `Fókusz`-ra; az `/` megnyitása `/app/focus`-ra irányít, és a Fókusz kapcsoló kikapcsolásakor automatikusan `Csatornák`-ra áll vissza.

## 33. Környezetek és telepítés (Fókusz 13. rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren, jóváhagyott gép (őr `projects.run_deploys: true` és opcionális `0600` `deploy.env` titokfájllal), egy projekt `staging` (`first` jóváhagyás, foglalás, TTL, titoknév) és `prod` (`éles`) környezettel, valamint egy `tester` szerepű agent.

- [ ] **K-183** **Ügynöki staging telepítés és jóváhagyás:** A `tester` agent `deploy_request` hívása `staging`-re az első alkalommal `Jóváhagyásra vár` állapotba kerül, és megjelenik a Fókusz „Figyelmed kell” listáján (`Telepítési jóváhagyás`); a „Jóváhagyás” gombra sorba áll, az őr lefuttatja a repóban tárolt parancsot, a naplóban a titkok `[REDACTED]`-ként szerepelnek. Második kérés ugyanarra a tervre már jóváhagyás nélkül elindul.
- [ ] **K-184** **Éles védelem, foglalás és TTL leállítás:** A `tester` agent `prod` környezetre hívott `deploy_request`-je elutasításra kerül (`403`), ember a Projekt → Környezetek „Telepítés” dialógusból azonnal el tudja indítani. Foglalt `lease` esetén `409`-es ütközést ad, TTL lejárat vagy a „Leállítás” gomb után a compose/folyamat leáll.

## 34. Kérdések egy terven belül (Fókusz 7. rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: `COLONY_FEATURE_FOCUS=1`, egy „Folyamatban” állapotú terv karmesterrel és legalább egy kódolóval, ember (nem agent) felhasználó.

- [ ] **K-185** **Kérdések fül:** a futó terv jobb oldali paneljén megjelenik a „Kérdések” fül; soronként a kérdés száma, állapota, ki kérdezte, a válasz, „a tervből” vagy „ember” címke, a hivatkozott blokkok idézete (`§4.2: “…”`) és az eszkalált kérdésnél a karmester összefoglalója. Más terv kérdése nem jelenik meg.
- [ ] **K-186** **Napi összesítő:** ha a karmester az elmúlt napban a tervből válaszolt, a „Figyelmed kell” lista alján megjelenik a „Karmester napi összesítője” kártya a válaszok számával. Rákattintva a Kérdések fül a „Csak a napi összesítő” szűrővel nyílik meg.
- [ ] **K-187** **„Rossz” jelölés:** egy tervből adott válasznál a „Rossz” gomb, utána egy nem kötelező megjegyzés és a „Megjelölöm rossznak” gomb megnyomása után a sorban megjelenik a „@… rossznak jelölte” felirat. A kérdés szálában a karmester megemlítést kap az újragondoláshoz, a kártya számlálója csökken, és a mérőszámok nézetében a karmester-pontosság csökken. Ugyanazt a választ másodszor nem lehet megjelölni, az ember által adott választ pedig egyáltalán nem.

## 35. Szabálygazda (Fókusz 15. rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren, egy projekt repóval és egy géppel, amin a repó megvan; egy „Gazda” (`steward`) szerepű agent ugyanazon a gépen; adminisztrátor felhasználó.

- [ ] **K-190** **Import a repóból:** A projekt Szabályok fülén a „Szabálygazda” sávban az „Importálás a repóból” megnyitja a DM-et a szabálygazdával, benne az elküldött kéréssel. A szabálygazda fejezetenként egy javaslatot tesz (`project_rules_propose`, `import`), a válaszában a Szabályok fülre mutató hivatkozással. A fülön a javaslatkártyák „Import” jelöléssel, a forrásfájlokkal és a különbséggel jelennek meg; a szabályok verziója közben nem változik.
- [ ] **K-191** **Elfogadás egy kattintással:** Egy javaslat „Elfogadom” gombjára új verzió készül („Proposal: …” megjegyzéssel), a kártya eltűnik, a fejezet szövege az új. Egy új ajánlott fejezet (pl. „Architecture and layers”) az ajánlott sorrend szerinti helyére kerül.
- [ ] **K-192** **Elavult javaslat:** Ha egy fejezetet kézzel átírsz, miközben van rá nyitott javaslat, az „Elfogadom” figyelmeztet, hogy a fejezet megváltozott, és nem készül új verzió. Más fejezet kézi módosítása nem akadályozza az elfogadást.
- [ ] **K-193** **Elvetés megjegyzéssel:** Az „Elvetem” után beírt megjegyzés a szabálygazdánál a `project_rules_proposals` kimenetében megjelenik; tag (nem admin) felhasználó a kártyákat látja, de gombot és a Szabálygazda sávot nem.

## 36. Tesztelő és integrációs teszt (Fókusz 12a rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: `COLONY_FEATURE_FOCUS=1` a szerveren; egy terv karmesterrel, egy kódolóval és egy `tester` szerepű agenttel, akit a „Mehet” REST-hívása `tester_ids`-ben megnevez; a terv egyik feladata tesztlépéses (`test_kind`); ember (nem agent) felhasználó.

- [ ] **K-194** **Feladat a tesztelőnél:** a review után a tesztlépéses feladat a tesztelőhöz kerül (a feladat szálában „is waiting for your test” üzenet), a „Figyelmed kell” listában nem jelenik meg emberi „Teszt” kártya; a tesztelő `test_fail`-je után a kódoló a bukott lépést („…: expected …, got …”) blokkoló kifogásként kapja, a javítás után pedig ugyanaz a tesztelő teszteli újra.
- [ ] **K-195** **Integrációs teszt és átvétel:** az utolsó feladat integrálása után a terv állapota „Integrációs teszt”, a tesztelő a terv szálában kérést kap; a `test_fail(plan=…)` után a terv „Folyamatban” lesz, és a karmester megkapja a bukott lépést; a javító feladat integrálása után újra „Integrációs teszt”, a `test_pass(plan=…)` után „Átvételre vár”, és a „Figyelmed kell” listában megjelenik az „Átvételre vár” kártya. Tesztelő nélküli tervnél az utolsó integrálás után a terv egyből „Átvételre vár”.

## 37. Átvétel és lezárás (Fókusz 12b rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: a 36. pont terve „Átvételre vár” állapotban (vagy egy tesztelő nélküli terv az utolsó integrálás után); ember felhasználó, telefon is.

- [ ] **K-196** **Visszaküldés:** az „Átvételre vár” kártya az Átvétel fület nyitja; az E pontok mellett a tesztelő eredménye látszik. Egy pontot „Hiba”-ra jelölve, megjegyzéssel a „Visszaküld (1 pont)” után a terv „Folyamatban” lesz, a karmester a terv szálában megkapja a pontot a megjegyzéssel, a Fókusz mérőszámainál az átvételi visszaküldés 1. Telefonon a pontok egyenként lapozhatók („Előző” / „Következő”).
- [ ] **K-197** **Elfogadás és lezárás:** a javítás után újra „Átvételre vár”; minden pont OK, „Elfogad”. Figyelt záró PR-nél a fül „Elfogadva: a terv lezárul, amint a záró PR merge-elve van” jelzést ad, a „Figyelmed kell” listában a „Záró PR merge-re vár” kártya áll; a PR merge-e után legfeljebb fél percen belül a terv „Lezárva”, a kártya eltűnik, a Szünet és az Elvetés gomb nincs. Git nélkül az „Elfogad” azonnal lezár. A „Mehet” párbeszédben a reviewer, tesztelő, dokumentáló és ellenőr választható; egy tesztelőként kijelölt agent nem jelenik meg az ellenőrök között.

## 38. API- és CLI-panel (Fókusz 12c rész, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: a szerveren `COLONY_GITEA_WRITE_TOKEN`; egy futó terv, aminek a repójában van `bruno/` gyűjtemény (környezetfájllal, benne egy titkos változóval) és egy `tests/cli/*.yaml` forgatókönyv; a terv csatornájában egy futó előnézet; ember felhasználó.

- [ ] **K-198** **API-panel, küldés:** a Tesztek fül „API” nézete a gyűjteményt mappánként mutatja, a legutóbbi `colony test -format bruno-json` futás után kérésenként zöld/piros jelzéssel. Egy kérést megnyitva, a titkos változót beírva a „Küldés” az előnézetnek megy, a válasz (státusz, idő, formázott JSON) megjelenik; az előnézet sütije nem jelenik meg a válaszfejlécek között. Leállított előnézetnél a küldés hibaüzenetet ad.
- [ ] **K-199** **API-panel, szerkesztés:** egy kérés URL-jét és egy ellenőrzését átírva a „Mentés” után a fejlécben megjelenik a panel PR-jének linkje (a Gitea-ban egy `colony-api/…` ág, PR a terv ágára, csak a `.bru` fájl változott, a többi blokk érintetlen); egy második szerkesztés ugyanerre a PR-re kerül. A CI zöldje után legfeljebb fél percen belül a PR beolvad, a terv szálában üzenet jön, a link eltűnik, és a panel a terv ágát olvassa. Ha közben más is módosította a fájlt, a mentés „A fájl közben megváltozott” hibát ad.
- [ ] **K-207** **API-panel, új kérés és törlés:** az „Új kérés” gombbal (mappa: a kijelölt kérésé, név „Remove a result”, DELETE, URL) a panel PR-jén megjelenik a `bruno/<mappa>/remove-a-result.bru` fájl (`meta` a névvel, `seq` a mappa végén), a listában kijelölve. Egy másik kérést a „Kérés törlése” gombbal, megerősítés után törölve az eltűnik a listából, és ugyanarra a PR-re kerül. Már létező névvel a létrehozás „Ilyen nevű kérés már van” hibát ad. A PR beolvadása után a terv ágán mindkét változás látszik.
- [ ] **K-200** **CLI-panel:** a „CLI” nézet a forgatókönyv lépéseit mutatja a parancsokkal; a felső parancsot a gépen futtatva (`colony test … -- colony scenario run -junit cli.xml …`) a lépések mellett megjelenik az eredmény, egy bukott lépésnél a kimenettel.

## 39. Több projektet érintő terv (Fókusz, 17/5, `COLONY_FEATURE_FOCUS=1`)

Előfeltétel: a szerveren `COLONY_GITEA_WRITE_TOKEN`; két projekt két Gitea-repóval; egy terv az egyik projektben (`plan_create` `project`-tel), egy-egy feladattal mindkét projektben.

- [ ] **K-201** **Záró PR projektenként:** az utolsó feladat integrálása után mindkét repóban nyílik egy záró PR a terv ágáról az alapágra (a terv saját projektjéé az első), a terv szálában egy üzenet mindkét linkkel; a „Figyelmed kell” listában két „Záró PR merge-re vár” kártya áll (elfogadás után), az Átvétel fül mindkét PR-t a repó nevével linkeli. Az egyik PR merge-e után a terv nem zárul le; a második után legfeljebb fél percen belül „Lezárva”.
- [ ] **K-202** **Merge módja:** az egyik projekt szerkesztőjében „Beolvasztás a terv ágába” = Squash; a projekt feladatának integrálása után a terv ágán a feladat egyetlen commit (`P-N/M · <cím>`), a másik projekté merge commit.
- [ ] **K-203** **A beolvadt záró PR kártyája eltűnik:** elfogadás után az egyik záró PR merge-e után fél percen belül csak egy „Záró PR merge-re vár” kártya marad, az Átvétel fül az elsőnél „beolvasztva” jelzést mutat.
- [ ] **K-204** **Az ellenőr küszöbei:** Adminisztráció → Beállítások → Fókusz: „Elakadt az S feladat” = 30, „A karmesternek szóló kérdés” = 40 → Mentés előtt a változáslista két sort mutat. Egy kiosztott S feladat 30 perc mozdulatlanság után jelzést kap a szálában; egy kódoló karmesternek szóló kérdése 30 perc után még nyitott, 40 perc után emberhez kerül („within 40 minutes”).
- [ ] **K-205** **`runs_list`:** az ellenőr agent a `runs_list` eszközzel (`plan`, `task`) megkapja a kódoló legutóbbi futásait (idő, `@handle`, feladat, állapot); a karmester szerepnek az eszköz nem érhető el.
- [ ] **K-206** **Szabályjavaslatok kártyája és elutasítás:** a szabálygazda két javaslata után a Fókusz oldal „Figyelmed kell” listájában „Szabályjavaslat vár döntésre (2)” kártya áll a projekt nevével, rákattintva a projekt Szabályok füle nyílik. Az egyik elutasítása megjegyzéssel: a szabálygazda DM-jében rendszerüzenet jön („rejected your rules proposal … Note: …”), és az agent felébred; a kártyán (1) marad, a második döntés után eltűnik.
- [ ] **K-208** **Feladatonkénti munkamenet-név:** egy új terv bontásánál a karmester `session_name`-et ad a feladatoknak (a felhívás kéri); egy név nélküli feladat a címéből kap nevet (`add-…`). A feladatlapon a munkaág mellett „Munkamenet: …”. Kiosztás után a kódoló első futása a feladat szálában ezzel a névvel nyit munkamenetet (Munkamenetek nézet), nem `untitled-…`-val, és a futás nem kéri a `session_name` hívását.
- [ ] **K-209** **Offline kódoló:** Adminisztráció → Beállítások → Fókusz: az „offline” mező 10, a 3 nem menthető, a 0 igen (soha). Két kódolóval indított tervnél állítsd le annak a gépnek az őrét, amelyiké a frissen kiosztott (még el nem kezdett) feladat: a beállított idő után (+ legfeljebb 1 perc) a feladat a másik kódolóhoz kerül, új szálban és ágon, a régi szálban „went to another worker” üzenettel; az őr visszaindítása után a régi kódoló nem dolgozik rajta. Egy elkezdett feladatnál a gép kiesése után a karmester egyszer kap `worker_offline` jelzést, a feladat marad.
- [ ] **K-210** **Keret-figyelmeztetés a tervnek:** szerdától péntekig, amikor egy kódoló fiókjának heti kerete 60% fölé megy (Fókusz → Keret), a futó terv szálában az ellenőr agent (ha van) ébresztést kap „Budget (midweek_weekly_over_60)” szöveggel, és legfeljebb egy órán belül a „Mehet”-et adó ember összevont értesítésében megjelenik a `[budget]` sor; ugyanazon a napon másodszor nem.
- [ ] **K-211** **Mérőszámok a Fókusz kezdetétől:** az élesítés utáni első induláskor a Fókusz → Mérőszámok oldal munkamenet-részén a régi (`untitled-…`) munkamenetek és a Fókusz előtti futások nem számítanak bele; a „Névtelen munkamenetek” és a „Futás eleji kontextus” csak az azóta indult munkát mutatja.


## 40. DM bezárása, kilépés, csatorna törlése (issue 131)

- [ ] **K-212** **DM bezárása:** az oldalsávban egy agenttel közös DM „…” menüjében „Bezárás”: a DM eltűnik az oldalsávból és a Ctrl K-ból. Ha az agent ír bele, a DM visszajön (olvasatlan jelzéssel); ha a „+” gombbal újra megnyitod, szintén.
- [ ] **K-213** **Kilépés:** egy nyilvános csatorna „…” menüjében „Kilépés a csatornából”, megerősítés után nem admin felhasználónál a csatorna eltűnik (adminnál megfigyelőként, szem jellel marad), benne csendes „👋 @… kilépett a csatornából” sor. Agentnek nincs ilyen lehetősége.
- [ ] **K-214** **Törlés és visszaállítás:** adminként egy csatorna beállításainak Archiválás fülén „Csatorna törlése”: a csatorna mindenkinél eltűnik (más böngészőben is, újratöltés nélkül), a benne futó agentmunka leáll. Audit → „Törölt csatornák”: ott van, „Visszaállítás” után archiváltként visszakerül (Archiválás fül → Visszaállítás teszi írhatóvá). Nem admin felhasználónak az Audit fül nem látszik.

---

## Futások

Minden futás egy új bejegyzés: dátum, ki, hol (fejlesztői / éles), verzió (`git log --oneline -1`), böngésző és eszköz, eredmény. A bukott pontokat azonosítóval és egy mondattal sorold fel; a javítás után ugyanazt a pontot futtasd újra, és jelöld.

### Minta

- **Dátum:** 2026-11-02 · **Ki:** Norbi · **Hol:** éles · **Verzió:** `7fb8ee5` · **Eszköz:** Chrome 1440×900 + Android telefon (PWA)
- **Eredmény:** 135 / 140 rendben
- **Bukott:**
  - K-60: a heti nézetben a 07:00 felirat le van vágva.
  - …
