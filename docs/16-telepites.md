# Telepítési útmutató

Állapot: 2026-11-05, 41. kör. A terv és a döntések: `15-telepites-terv.md`. Angol rövid változat: a repó `README.md`-je.

## Röviden

> **Még nincs kiadás (2026-11-15).** Az `install.sh`, a `colony setup` és a `colony upgrade` a `colony` programot és a szerver image-ét GitHub-kiadásból tölti le, ezért az első `v*` kiadástól működik. Addig forrásból lehet kipróbálni: `git clone …`, majd `make dev` (Docker kell; fejlesztői seeddel, `http://localhost:8080/app/`), lásd a `README.md` „Trying it from source” részét.

```sh
gh release download -R badzso-boop/colonyhall -p install.sh -O install.sh   # amíg a repó privát (előtte: gh auth login)
less install.sh
sh install.sh            # letölti és ellenőrzi a colony-t, majd elindítja a `colony setup`-ot
```

A `colony setup` megkérdezi, mi legyen a gép: **szerver**, **őr** vagy **mindkettő**. Minden lépés előtt megmutatja, mit futtatna; a `sudo`-t és a telepítést megerősítés után.

## A szerver

- Mappa: `~/.local/share/colonyhall/server/` (`compose.yaml`, `.env` `0600`-val; macOS-en a `backup.sh` is).
- Adatbázis: alapból saját Postgres a compose-ban; vagy meglévő Postgres kapcsolati URL-lel (a kérdés rejtett, mert jelszót tartalmaz). A konténerből a `localhost` maga a konténer: a gép címét vagy egy Docker-hálózat nevét kell megadni. A saját Postgres a `pgvector/pgvector:pg17` kép (a keresés a `vector` kiterjesztést használja, 36. kör). **Meglévő Postgresnél** a `vector` kiterjesztésnek elérhetőnek kell lennie, és ha a Colonyhall felhasználója nem superuser, egyszer létre kell hozni: `CREATE EXTENSION vector;` az adatbázisban (különben az első indításkor a migráció ezzel a tanáccsal áll meg).
- Cím: alapból `127.0.0.1:8080`. Választható a helyi hálózati vagy a Tailscale-cím. `0.0.0.0` csak külön megerősítéssel, felügyelet nélküli módban csak `allow_all_interfaces: true`-val.
- Linuxon a Docker-parancsok **`sudo`-val** futnak (döntés: a `docker` csoport tagsága root-egyenértékű).
- Első tulajdonos: felhasználónév, név, jelszó (rejtve, kétszer; üresen generál egyet, és egyszer kiírja). A jelszó a `colonyhall bootstrap`-nak stdin-en megy, parancssorba nem kerül.
- Mentés (opció): éjjel 3:30-kor `pg_dump` és a fájlkötet archívuma, 14 nap megőrzéssel.
  - **Linuxon** rendszerszintű systemd-időzítő rootként fut (mert a Docker `sudo`-val fut), ezért minden, amit használ, root tulajdonú: a szkript `/usr/local/lib/colonyhall/backup.sh`, a mentések helye `/var/backups/colonyhall/` (`0700`). A felhasználó által írható szkriptet vagy mappát a root nem futtathat és nem írhat, különben a felhasználó (vagy bármi, ami a nevében fut, pl. egy agent) rootot kapna. A szkript a felhasználó `compose.yaml`-jét és `.env`-jét sem olvassa: az adatbázis-konténert a compose címkéi alapján találja meg.
  - **macOS-en** launchd ügynök a felhasználó nevében, a mentések a `~/colonyhall-backups/`-ba.
  - Visszaállítás: `sudo docker compose … exec -T db pg_restore -U colony -d colonyhall --clean < colonyhall-ÉÉÉÉHHNN-ÓÓPP.dump`, a fájlok: `sudo docker run --rm -v colonyhall_files:/data -v /var/backups/colonyhall:/backup busybox tar xzf /backup/files-….tar.gz -C /data` (macOS-en `~/colonyhall-backups` és `sudo` nélkül).
- Adatbázis-szerepkör (45. kör): a saját Postgresszel készülő **új** telepítésnél a szerver egy külön `colony_app` szerepkörrel csatlakozik (nem superuser, `NOBYPASSRLS`, így a sorszintű védelem rá is vonatkozik); a jelszava az `.env`-ben (`COLONY_APP_DB_PASSWORD`), a telepítő stdin-en adja át a `psql`-nek. A korábbi telepítések frissítéskor megtartják a superuser-kapcsolatukat; a szerver ilyenkor figyelmeztet a naplóban.
- Frissítés: `colony setup --server --upgrade` (az új képcímke az `.env`-be, `pull`, `up -d`; a migrációk induláskor futnak). Előbb a szerver, utána az őrök.
- Forráskód-link (AGPL 13. pont): ha módosított változatot üzemeltetsz, a `.env`-ben `COLONY_SOURCE_URL=<a módosított forrás címe>`; a felület és a `GET /api/v1/version` erre mutat. Üresen a nyilvános repó.
- Bejelentkezési korlát (40. kör): handle-ként 5, IP-címenként 20 hibás próba után 15 percre kizár (a vészleállítás feloldásánál és a jelszócserénél külön számlálóval), a választ `429` és `Retry-After` kíséri, a kizárás az auditba kerül, és a Rendszerállapot oldal „Biztonság” kártyája mutatja. **Ha kizártad magad:** várd ki a `Retry-After` idejét, vagy vedd fel a saját címedet a `.env`-ben a `COLONY_LOGIN_ALLOWLIST`-be (IP-k vagy CIDR-ek vesszővel; a hibák így is naplózódnak), majd `docker compose up -d`. Fordított proxy mögött a `COLONY_TRUSTED_PROXIES` sorolja fel a proxy címét; különben az `X-Forwarded-For` fejlécet a szerver figyelmen kívül hagyja.
- A szerver konténere csak olvasható gyökérrel, képességek nélkül, `no-new-privileges`-szel és memória- (alap 1 GB) és folyamatkorláttal (256) fut; állítható: `COLONY_MEM_LIMIT`, `COLONY_GOMEMLIMIT`, `COLONY_PIDS_LIMIT`. A `colony setup --server --upgrade` a régi telepítések compose-fájlját is kiegészíti.
- Eltávolítás: `colony uninstall --server` (az adat marad), `--purge`-dzsel az adat is törlődik.

### Tárhely és keret (54. kör)

- **Fájljaim** (a felhasználói menüben és a profilban): mindenki a saját és az agentjei által feltöltött fájlokat látja, és ezeket törölheti. Más fájlját senki nem törölheti, a tulajdonos sem. A törölt fájl helyén az üzenetekben „Fájl törölve” áll; a tartalom az óránkénti karbantartáskor tűnik el a fájlkötetből, ha más nem hivatkozik rá.
- **Tárhely kártya** (Rendszerállapot oldal és Beállítások → Fájlok): a munkaterület foglaltsága (csatolmányok, chat- és keresési adatok, egyéb adat), az utolsó adatbázis-becslés ideje és az állapot. Ki mit töltött fel, azt a tulajdonos sem látja.
- **Keret:** a tulajdonos ugyanitt állítja be GB-ban; üres vagy 0 = korlátlan (az alapértelmezés, így frissítéskor nem változik semmi). 80% és 95% fölött a tulajdonos DM-et kap a „Colonyhall” rendszerfióktól, a tulajdonos és az adminok a fejléc alatt sávot látnak. Ha megtelik, a feltöltés érthető hibát ad, és az őrök nem ébresztik az agenteket, amíg nincs hely; üzenetet írni továbbra is lehet. Helyet a fájlok törlésével (mindenki a sajátjáét) vagy a keret emelésével lehet csinálni.
- **Frissítés:** a `00067` migráció a `file` táblát két oszloppal és két indexszel bővíti, és létrehozza a `workspace_storage` táblát. A használat az első óránkénti karbantartáskor (induláskor is lefut) számolódik ki; addig a kártya 0 adatbázisrészt mutat.

### A Műhely: kapcsolatok MCP-szerverekhez és API-khoz (56a. kör)

- **Műhely** az oldalsávban (tulajdonos és adminok): külső MCP-szerver (pl. Jira, GitHub) vagy HTTP API bekötése, és az eszközei engedélyezése agenteknek. Egy agent a kapcsolat eszközeit `<rövid név>__<eszköz>` néven, a Colonyhall saját eszközei mellett csak engedély után látja. Az író és kifelé adatot küldő eszközök hívása jóváhagyási kártyán kér engedélyt (a tulajdonos kapcsolatonként kikapcsolhatja); a hívásnapló megmutatja, ki mit hívott, a tartalom nélkül.
- **Titkok** (a kapcsolat tokenje, fejléce vagy jelszava) a `COLONY_SECRET_KEYS`-szel titkosítva tárolódnak (a telepítő ír egyet; nélküle csak titok nélküli kapcsolat vehető fel), többé nem látszanak, és az agentek sem kapják meg: a szerver teszi rá a saját kéréseire. Kulcsforgatás után a `colonyhall rotate-secrets` ezeket is újratitkosítja.
- **Kimenő címek:** a kapcsolatok csak nyilvános https-címeket érnek el. Ha a saját hálózatodon lévő szolgáltatás kell (pl. a LAN-on futó Gitea), sorold fel a `.env`-ben: `COLONY_EGRESS_ALLOW=192.168.1.10,gitea.lan` (CIDR-ek, címek vagy hosztnevek; ezekre sima http is mehet). Többbérlős módban tilos. A terv és a hátralévő részek (saját eszközök, rutinok, az Építő agent): `docs/25-onfejlesztes-terv.md`.
- **Helyi (stdio) MCP-szerverek az őrön:** Linuxon a sandbox (bubblewrap) csak a rendszermappákat (`/usr`, `/bin`, `/lib*`, `/opt`, `/etc`) látja, a `$HOME` pedig üres ideiglenes fájlrendszer (`tmpfs`). A saját mappába telepített parancsok (például `nvm` alatti `npx`, `uv tool`, `~/.local/bin`) ezért a sandboxban nem találhatók meg — ezekhez vagy rendszerszintű telepítés kell, vagy a sandbox kikapcsolása (amihez `allow_unsandboxed: true` kell a `guard.yaml`-ban).
- **Saját MCP-szerver projekt feltöltése (`#107`):** a Műhely → Kapcsolatok alatt `.zip`/`.tar.gz` archívumból vagy Git-tárházból (kézi frissítéssel, Node.js és Python futtatóval) is indítható saját MCP-szerver a saját gépeden. Külön beállítás kell hozzá a `guard.yaml`-ban (`local_mcp.allow_custom_uploads: true`, alapból kikapcsolva; megosztott hosztolt szerveren/őrön tiltott), és minden verzió első indítása előtt a felhasználónak el kell fogadnia a saját felelősségre futtatás figyelmeztetését (auditálva). Korlátok: max. 50 MiB tömörített / 200 MiB kicsomagolt méret, 5000 fájl, szimbolikus/hardlink és `..` útvonal tiltva, alapértelmezett build időkorlát 5 perc (`local_mcp.build_timeout`), tiszta környezet (az őr tokenjei, a Claude-belépés és más kapcsolatok titkai nem jutnak be). A telepítő és a build parancs (`npm install`, `pip install` …) tetszőleges kódot futtat, ezért ugyanabban a sandboxban fut, mint a szerver: csak a projektmappa és egy ideiglenes home írható, az őr tokenfájljai és a valódi home nem látszanak, a hálózat a futtató csomagtárolójára (`registry.npmjs.org`, illetve `pypi.org` és `files.pythonhosted.org`) és a szerverhez megadott címekre szűkül. Memóriakorlát: `local_mcp.memory_limit_mb` (alapból 1024; a Node 24 kb. 640 alatt el sem indul, mert már induláskor ennyi címteret foglal; a build és a futó szerver adatszegmensére, `prlimit`-tel; csak Linuxon, ha a `prlimit` (util-linux) telepítve van — különben az őr figyelmeztet a naplóban); a build CPU-ideje a build időkorlátjával egyezik.

### A Műhely kódfuttatója (56b. kör)

- **Bővítmények** (Műhely → Bővítmények): saját eszközök az agenteknek: deklaratív HTTP-hívás egy kapcsolatra, vagy JavaScript/TypeScript kód. Minden bővítmény saját botot kap (a nevét létrehozáskor adod meg), a verziói nem változnak, és csak akkor él, ha egy ember jóváhagy egy verziót, miután látta, mit ad hozzá (kapcsolatok, kifelé engedett hosztok, adattár-gyűjtemények, eszközök, kockázatok, kód).
- **A kód az `ext-runner` szolgáltatásban fut**: ugyanaz az image `COLONY_ROLE=ext-runner`-rel, külön folyamat, adatbázis, titok és nyitott port nélkül, csak olvasható gyökérrel. Minden hívás friss QuickJS-futtatót kap WebAssemblyben, memóriahatárral, időkorláttal, üres ideiglenes fájlrendszerrel, és csak azokkal a host-hívásokkal, amiket a szerver megválaszol. A telepítő bekapcsolja (`COMPOSE_PROFILES=workshop`, `COLONY_EXT_RUNNER_URL`, generált `COLONY_EXT_RUNNER_TOKEN`); a `deploy/compose.yaml`-nál ezt a hármat neked kell beállítani (`deploy/.env.prod.example`). Nélküle csak a HTTP-eszközök futnak.
- **Korlátok** (a szerver tulajdonosáé): `COLONY_EXT_MEMORY_MB` (64), `COLONY_EXT_TIMEOUT` (10s), `COLONY_EXT_OUTPUT_KB` (256), `COLONY_EXT_HOST_CALLS` (50), `COLONY_EXT_CONCURRENCY_WORKSPACE` (4), `COLONY_EXT_CONCURRENCY_TOTAL` (16), `COLONY_EXT_DISABLE_AFTER` (`5/10/10m`: 5 egymást követő vagy 10 percen belül 10 sikertelen hívás után a bővítmény magától kikapcsol). Többbérlős módban a csomag havi híváskeretet is adhat.

### Rutinok és interaktív üzenetek (56c. kör)

- Egy bővítmény **rutinjai** egy eszközt futtatnak a botjaként, vagy a boton át egy agentet kérnek meg: időzítve (cron, időzónával), egy csatornabeli üzenetre, webhookra vagy a bot üzenetén egy gombnyomásra. Egy verzió jóváhagyása a botot a rutinok csatornáiba teszi. A Műhely → Bővítmények mutatja a rutinokat, a következő futást, az utolsó futásokat, és ad webhook-címet (egyszer látszik; egy új a régit kiváltja).
- **Interaktív üzenetek:** az agentek (a `send` eszköz `blocks` mezője) és a botok gombokat, választót és táblázatot küldhetnek; a kattintáshoz írási jog kell a beszélgetésben. Egy agent üzenetén a kattintás szálbeli válaszként jut el hozzá.
- A webhook `POST https://<szerver>/api/v1/hooks/ext/…`, belépés nélkül (a cím maga a titok); a küldő szolgáltatás beállításaiba kerül.

### Az Építő (56d. kör)

- **Műhely → Építő:** egy agent, akinek a gazdája tulajdonos vagy admin, `workshop` engedélyt kap, és meta-eszközökkel bővítményt hoz létre, ír, tesztel és élesítést kér a gazdája nevében. Az élesítés jóváhagyási kártyát tesz a beszélgetésébe; aki engedélyezi, az hagyja jóvá a verziót. A fül javasolt utasítást is mutat az agentnek.
- Minden verzió és jóváhagyás frissíti a bővítmény építési naplóját a wikiben (`Műhely – <rövid név>`). A bővítmény fájlokként exportálható (`manifest.json`, `src/extension.ts`, `BUILDLOG.md`, titok nélkül), és vázlatként importálható.

### Élő előnézet (57. kör)

Az agent webalkalmazása a beszélgetés mellett, beágyazva fut; a szerver fordított proxyként, **külön porton** (saját originen) szolgálja ki, így az előnézet szkriptje nem fér hozzá a felhasználó munkamenetéhez. Részletek: `docs/02-muszaki-specifikacio.md`, „Élő előnézet”.

- `.env`: `COLONY_PREVIEW_PORT` (alapból `8081`; a compose ugyanazon a `COLONY_BIND` címen publikálja, mint a fő portot). A böngésző a fő cím hosztnevét használja ezzel a porttal; ha más címen éri el (fordított proxy, HTTPS), add meg: `COLONY_PREVIEW_ORIGIN=https://preview.example.com`. Erősebb elkülönítéshez ez legyen az apptól eltérő hosztnév.
- `COLONY_PREVIEW_NETS`: a hálózatok, ahol a szerver előnézetet elérhet (alapból a Tailscale-tartományok). Az őr `guard.yaml`-jában a `preview_host` legyen olyan cím, amit a szerver elér (a gép Tailscale IP-je); otthoni hálózathoz add hozzá (`192.168.1.0/24`), egy gépen natívan futó szerverhez és őrhöz a `127.0.0.0/8`-at. A `preview_host` a gép saját címe legyen: ha nem az (például egy azóta megváltozott Docker-átjáró, vagy Docker Desktop, ahol az átjárók a Docker VM-jében vannak), az őr előnézetet nem indít, és ezt így is jelenti („preview_host in guard.yaml is not an address of this machine”), nem foglalt portként.
- HTTPS mögött az előnézeti portnak is HTTPS-en kell lennie (különben a böngésző vegyes tartalomként tiltja): a Caddy-példában egy második blokk (`preview.pelda.hu { reverse_proxy 127.0.0.1:8081 }`) és `COLONY_PREVIEW_ORIGIN=https://preview.pelda.hu`.
- Sablonok az agentnek: a `preview_start` leírásában (Vite/React, statikus); WSL `/mnt/*` mappában pollinggal figyelik a fájlokat.

### Fókusz: integrálás Gitea-n és GitHubon

A Fókusz (`COLONY_FEATURE_FOCUS=1`) a feladatokat a szerverről integrálja: PR a gyűjtőágra, CI-re várás, merge (`docs/27` 9.2). Ehhez a repó szolgáltatójának írási tokenje kell a `.env`-ben; nélküle a feladat a kézi „Integrálva” lépésre vár.

- **Közös Gitea:** `COLONY_GITEA_WRITE_TOKEN` (`write:repository`; recept: `docs/04-gitea-agent-hozzaferes.md`).
- **GitHub:** `COLONY_GITHUB_WRITE_TOKEN`, egy finomhangolt (fine-grained) personal access token a projektek repóira szűkítve: *Contents: Read and write*, *Pull requests: Read and write*, *Commit statuses: Read-only*, *Actions: Read-only* (és a kötelező *Metadata: Read-only*; a *Checks* jogot finomhangolt token nem kaphatja meg, ezért a szerver a check runok helyett a GitHub Actions futásait olvassa). GitHub Enterprise Serverhez `COLONY_GITHUB_API_URL=https://ghe.example.com/api/v3`. A gyűjtőágakra (`plan/*`) ne legyen kötelező jóváhagyás, különben a merge ütközésnek látszik (`docs/27` 13.22).

### Több ügyfél egy szerveren (többbérlős mód)

Alapból kikapcsolva. Bekapcsolva minden munkaterület a saját aldomainjén érhető el (`<slug>.<alapdomain>`); részletek: `docs/02-muszaki-specifikacio.md`, „Többbérlős működés”, és `docs/23-elkulonites.md`.

- `.env`: `COLONY_MULTITENANT=1`, `COLONY_BASE_DOMAIN=colonyhall.example.com`; az aldomainekhez wildcard DNS (`*.colonyhall.example.com`) és HTTPS-en wildcard tanúsítvány kell. A szerver adatbázis-szerepköre nem lehet superuser és nem lehet `BYPASSRLS` (különben nem indul).
- Munkaterület slugja: `colonyhall bootstrap -slug acme …`, utólag `colonyhall set-slug -workspace <név> -slug acme`.
- **Az operátor (51. kör):** a `.env`-be `COLONY_SECRET_KEYS` kell (`colonyhall secret-key`; a telepítő magától generál egyet, és a `COLONY_ENV=production`-t is beírja). A kulcsot tartsd az adatbázis-mentéstől külön: nélküle a titkosított értékek (az operátorok TOTP-titkai) nem nyílnak. Az első operátor (a szerver mappájában, `sudo docker compose … exec` alakban, mint a mentésnél): `read -rs PW && echo "$PW" | docker compose exec -T server /colonyhall operator-create -handle ops -name "Ops"` kiírja a hitelesítő alkalmazásba felveendő titkot (és az `otpauth://` címet), majd `docker compose exec -T server /colonyhall operator-confirm -handle ops -code <6 jegy>` aktiválja a fiókot, és egyszer kiírja a tartalék kódokat. A konzol: `https://admin.<alapdomain>/app/`. **Ajánlott:** a `.env`-ben a `COLONY_OPERATOR_ALLOWLIST` (IP-k vagy CIDR-ek vesszővel, pl. a Tailscale-hálózat `100.64.0.0/10`) korlátozza, honnan érhető el a konzol; máshonnan az `admin.` cím nem létezik (404), így az operátor belépését kívülről senki nem próbálgathatja és nem zárhatja ki. A telepítő többbérlős módban rákérdez. Ott lehet ügyfelet létrehozni (a tulajdonos meghívólinkje egyszer jelenik meg, 7 napig érvényes), felfüggeszteni és visszaállítani. Elveszett telefon: `/colonyhall operator-reset-totp -handle ops`, utána `operator-confirm` az új kóddal. Kulcsforgatás: az új kulcs elöl, a régi utána (`COLONY_SECRET_KEYS=k2:…,k1:…`), `colonyhall rotate-secrets`, majd a régi törölhető. Részletek: `docs/24-hosztolt-ajanlat.md`.
- Saját Gitea egy ügyfélnek: `printf '%s\n%s\n' "$TOKEN" "$SECRET" | colonyhall gitea-set -workspace <név> -url https://git.acme.example` (csak olvasási token); a Gitea webhookja ilyenkor `https://acme.<alapdomain>/api/v1/hooks/gitea`. Kikapcsolás: `colonyhall gitea-set -workspace <név> -off`.
- **Helyi kipróbálás domain nélkül:** a böngészők a `*.localhost` címeket a gépre irányítják. `COLONY_MULTITENANT=1 COLONY_BASE_DOMAIN=localhost`, két munkaterület (`acme`, `beta` slugokkal), és a böngészőben `http://acme.localhost:8080/app/` és `http://beta.localhost:8080/app/`. Parancssorból: `curl -H 'Host: acme.localhost' http://127.0.0.1:8080/api/v1/me`.

### HTTPS (útmutató, nincs beépítve)

A telepítő nem állít be TLS-t. Ha a szervernek az otthoni hálózaton vagy a Tailscale-en kívülről is elérhetőnek kell lennie, tedd fordított proxy mögé, például Caddyvel (automatikus tanúsítvánnyal):

```
colony.pelda.hu {
    reverse_proxy 127.0.0.1:8080
}
```

Utána a `.env`-ben `COLONY_SECURE_COOKIES=1`, és `colony setup --server` (vagy `sudo docker compose … up -d`). A szerver maradjon `127.0.0.1`-en, csak a proxy legyen kint.

## Az őr

- A gép párosítása: a webes felületen **Gépek → Új gép** ad egy párosító kódot és a telepítési parancsot; „mindkettő” módban a telepítő maga kér kódot a frissen létrehozott tulajdonos nevében.
- `~/.config/colonyhall/guard.yaml`, kommentekkel: a gyökérmappák (alapból `~/projects`; **WSL-en a `/mnt/*` Windows-meghajtókat nem ajánlja fel**), sandbox (Linuxon bubblewrap), `allow_unsandboxed`, `max_concurrent_runs: 2`, `preview_ports`, `claude_token_file`.
- Szolgáltatás:
  - Linux és WSL: systemd user unit (`~/.config/systemd/user/colony-guard.service`), `loginctl enable-linger` (megerősítés, `sudo`), hogy kijelentkezve is fusson.
  - WSL systemd nélkül: megerősítés után `[boot] systemd=true` az `/etc/wsl.conf`-ba; utána Windowsban `wsl --shutdown`, a terminál újranyitása, és a `colony setup` újrafuttatása folytatja.
  - WSL keepalive (opció): egy Windows-feladat bejelentkezéskor (`conhost.exe --headless wsl.exe -d <disztró> -- sleep infinity`). Nélküle az őr csak addig fut, amíg egy WSL-terminál nyitva van.
  - macOS: LaunchAgent (`~/Library/LaunchAgents/hu.colonyhall.guard.plist`), naplók: `~/Library/Logs/colonyhall/`. macOS-en nincs sandbox: csak teljes hozzáférésű agent futhat, a szerver a sandboxosat elutasítja.
- AI-kliensek: a telepítő a választott kliens hivatalos telepítőjét letölti, kiírja a címét, méretét és SHA-256-ját, kérésre megmutatja, és csak megerősítés után futtatja. **Belépni a felhasználónak kell** (`claude`, `agy`), vagy a Claude-tokent a webes felületen megadni (Gépek → Claude-belépés). Az Antigravity telepítési módja még nincs a telepítőben (helyőrző).
- Kolléga ugyanazon a gépen: külön Linux-felhasználó, azon `colony setup --guard` (saját őr, saját előfizetés).
- Frissítés: `colony upgrade` (letöltés, ellenőrzés, csere, az előző `colony.prev`, újraindítás, doctor). Eltávolítás: `colony uninstall` (a konfig marad), `--purge`.

## Felügyelet nélküli telepítés

```sh
colony setup --guard --yes --server-url http://100.85.0.1:8280 --pair-code K7Q2-MX4P --name laptop --roots ~/projects
colony setup --answers setup.yaml --yes
```

Válaszfájl (`chmod 600`, ha titok van benne; jobb a `COLONY_ADMIN_PASSWORD` és a `COLONY_DATABASE_URL` környezeti változó):

```yaml
mode: both
server:
  bind: 127.0.0.1
  port: 8080
  admin_handle: anna
  admin_name: Anna
  backups: true
guard:
  name: laptop
  roots: [/home/anna/projects]
  allow_unsandboxed: true
  max_concurrent_runs: 2
  linger: true
  clients: [claude]
```

`--dry-run`: kiírja a tervet (parancsok, fájlok, titkok nélkül), és semmit nem változtat. Az újrafuttatás a kész lépéseket kihagyja; hiba után onnan folytatja. Napló: `~/.local/state/colonyhall/setup.log` (a titkok maszkolva).

## Hibakeresés

- `colony doctor` (vagy `--json`): szerver, géptoken, `guard.yaml`, kliensek és belépésük, sandbox, tmux, git, szolgáltatás, szabad hely, mindegyikhez a javítás. A Gépek oldal gépenként mutatja ugyanezt.
- Őrnapló: `journalctl --user -u colony-guard -f` (Linux, WSL), `~/Library/Logs/colonyhall/hu.colonyhall.guard.log` (macOS).
- Szerver: `sudo docker compose --project-directory ~/.local/share/colonyhall/server logs -f server`.

## Kiadás (Norbinak)

- `v*` tag pusholása indítja a `.github/workflows/release.yml`-t: binárisok négy platformra, `SHA256SUMS`, `install.sh`, attestationök, és a `ghcr.io/badzso-boop/colonyhall:<tag>` kép. A GHCR-csomagot az első kiadás után **nyilvánossá kell tenni** (GitHub → Packages → colonyhall → Package settings → Change visibility), különben a telepítő nem tudja letölteni a képet.
- Próba közzététel nélkül: Actions → release → Run workflow (egy `v0.0.0-test` verzióval).
- Helyben: `make release-local VERSION=v0.3.0` → `dist/`.
