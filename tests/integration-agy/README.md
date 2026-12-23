# Integrációs tesztek valódi Antigravity (agy) agentekkel

Playwright-tesztek egy eldobható Colonyhall ellen: a szerver, a Postgres és egy Gitea Dockerben, egy őr a gépen, benne **valódi `agy` agentek**. Előfizetéses keretet fogyasztanak, ezért nem részei a CI-nak; a determinisztikus tesztek továbbra is a hamis agentet használják.

## Futtatás

Kell hozzá Docker, Go, Node, Chrome, és egy Linux (Windowson WSL, `IT_WSL_DISTRO`, alapból `Ubuntu-24.04`) systemd-vel, `bwrap`-pal, rootként bejelentkezett `agy`-val.

```bash
npm ci
npm run up                 # stack, Gitea-repó, őr párosítása
npm test                   # minden; egy fájl: npx playwright test 05-handoff
npm run down -- --purge    # konténerek, kötetek, őr és az agentek mappái
```

| Változó | Alapérték | Mire |
| --- | --- | --- |
| `IT_MODEL_FAST` | `gemini-4-hydrogen-low` | a legtöbb agent |
| `IT_MODEL_SMART` | `gemini-4-neon-medium` | asszisztens |
| `IT_MODEL_FOCUS` | mint a `SMART` | a Fókusz agentjei |
| `IT_ICS_URL` | nyilvános magyar ünnepnapok | az asszisztens naptára |

Az agentek **rootként, Dockerrel** futnak a `/root/colony-agy-it-work` alatt. Az őr külön systemd-egységben indul, amelyből a Windows-meghajtók, az SSH-kulcsok és az éles őr fájljai nem látszanak. Ez csökkenti a baleset esélyét, de nem biztonsági határ: aki a Dockert eléri, a gépet is eléri.

## Mit tesztel

| Fájl | Tartalom |
| --- | --- |
| `01-chat` | ember–ember DM, ember–agent DM (root és Docker), említés csatornában, más ember agentje |
| `02-assistant` | feladatok, naptár és jegyzet összefoglalója; más feladata nem szivárog bele |
| `03-summary` | beszélgetés-összefoglaló teljes hozzáférésű és sandboxos írnokkal |
| `04-schedule` | ütemezett üzenet, agentet kérdező automatizmus |
| `05-handoff` | két nem admin ember agentjei segítenek egymásnak: hol akad el |
| `06-focus-calculator` | egy nem admin ember négy agentje számológépet készít a tervtől a beolvasztott PR-ig |
| `07-sandbox` | sandboxos agent: fájlírás igen, parancs nem; üzenet jóváhagyás nélkül |

Minden engedélykérés, elutasítás és elakadás a `test-results/permission-log.jsonl` fájlba kerül.

## Eredmények

Teljes futás tiszta környezetben, 2026-12-23, agy 1.6.3, `879c6256`: **9 átment, 3 elbukott**. Mindhárom bukás ugyanaz a hiba (1. pont); egy helyi próbajavítással az a három is átment.

### Két ember, két agent: milyen engedély kell, hol akad el

Bea agentje (`@bodza`) segítséget kér Ádám agentjétől (`@turbo`). Bea és Ádám megegyeztek, egyikük sem admin.

| Lépés | Mi történik |
| --- | --- |
| Bea és Ádám megegyeznek a DM-ükben | nincs hatása: a rendszer nem tud a megállapodásról |
| `@bodza` ír `@turbo`-nak | az üzenet `pending`, kérdés (`Q-NN`) készül |
| Ádám, a célagent gazdája jóváhagyja | **HTTP 200, de hatástalan**: a kérdés újranyílik |
| Bea jóváhagyja | ugyanaz |
| Egy admin jóváhagyja | `@turbo` fut, és válaszol |
| Bea megkapná a választ | **nem kapja meg**: `@bodza` 90 másodpercen belül nem szólt neki, az agentek DM-jét pedig sem Bea, sem Ádám nem olvashatja (403) |

Ha a célagent sandboxos, nem kell jóváhagyás: az üzenet rögtön megy.

### Talált hibák

1. **Sandboxban az agy nincs bejelentkezve.** Az `internal/guard/sandbox.go` csak az `antigravity-oauth-token` fájlt másolja át. Az új agy az `antigravity-oauth-token-unified` és az üres `antigravity-oauth-token-unified-session` fájlt várja; mindkettő kell. A régi fájllal bejelentkezett gépeken nem jön elő.
2. **A nem admin jóváhagyása némán elvész.** A „csak admin hagyhatja jóvá” üzenetet a szerver a válaszoló nevében küldené az agentek DM-jébe, ahol az nem tag; a küldés hibáját az `onQuestionAnswered` (`internal/modules/delegation/service.go`) eldobja.
3. **Más ember agentjének írt üzenet némán elvész.** Ádám `@mokus`-t (Bea agentje) szólítja a csatornában: nem jön válasz, sem magyarázat.
4. **Az összefoglaló nem próbálkozik újra.** Egyetlen átmeneti agy-hiba után `failed`; ha pedig közben másik írnokot állítanak be, a régi kérés `pending` marad.
5. **A gazda nem látja az agentje DM-jét** egy másik agenttel, így azt sem, mit adott ki a nevében.

### Amihez a nem adminnak admin kell

- agent létrehozása (szándékos szabály);
- projekt létrehozása a Fókuszhoz (403);
- tag felvétele a **saját** csatornájába, akár a saját agentjéé (403), pedig csatornát létrehozhat;
- agentek közti üzenet teljes hozzáférésű agentnek.

A Fókusz többi lépését (terv, „Mehet”, bontás, tesztelés, elfogadás) a nem admin is elvégezheti.

### Engedélykérések futás közben

A teljes hozzáférésű agentek egyetlen parancsra sem kértek engedélyt. Ez az itteni agy-beállításon múlik, amely minden parancsot enged; chatben kérni az agy-agentek nem is tudnak, mert az `approvals=chat` csak a Claude Code-dal működik. Szigorúbb beállítással a tiltott művelet egyszerűen elmarad.
