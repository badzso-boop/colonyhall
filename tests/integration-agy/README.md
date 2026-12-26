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
| `05-handoff` | két nem admin ember agentjei segítenek egymásnak; a célagent gazdája hagyja jóvá |
| `06-focus-calculator` | egy nem admin ember négy agentje számológépet készít a tervtől a beolvasztott PR-ig |
| `07-sandbox` | sandboxos agent: fájlírás igen, parancs nem; üzenet jóváhagyás nélkül |

Minden engedélykérés, elutasítás és elakadás a `test-results/permission-log.jsonl` fájlba kerül.

## Eredmények

Teljes futás tiszta környezetben, 2026-12-23, agy 1.6.3, `879c6256`: **9 átment, 3 elbukott**. Mindhárom bukás ugyanaz a hiba volt (1. pont).

2026-12-24, a javítások után (`fix/owner-approves-delegation`): a három elbukott teszt és az átírt `05-handoff` átment. A többi tesztet a javítások után nem futtattuk újra.

2026-12-26 (`feature/owner-reads-agent-dms`): a tovább szigorított `05-handoff` átment, a többit nem futtattuk újra.

### Két ember, két agent: milyen engedély kell, hol akad el

Bea agentje (`@bodza`) segítséget kér Ádám agentjétől (`@turbo`). Bea és Ádám megegyeztek, egyikük sem admin.

| Lépés | Mi történik |
| --- | --- |
| Bea és Ádám megegyeznek a DM-ükben | nincs hatása: a rendszer nem tud a megállapodásról |
| `@bodza` ír `@turbo`-nak | az üzenet `pending`, kérdés (`Q-NN`) készül |
| Bea próbálja jóváhagyni | 403, a kérés várakozik tovább |
| Ádám, a célagent gazdája jóváhagyja a „Válaszra vár” panelen | `@turbo` fut, és válaszol; admin nem kell hozzá |
| Bea megkapja a választ | `@bodza` abban a DM-ben mondja el neki, ahol kérte |
| Bea és Ádám megnyitja az agentek DM-jét | mindketten olvashatják, írni egyikük sem tud (403) |

Ha a célagent sandboxos, nem kell jóváhagyás: az üzenet rögtön megy.

### Talált hibák

1. **Javítva (2026-12-24): sandboxban az agy nem volt bejelentkezve.** Az `internal/guard/sandbox.go` csak az `antigravity-oauth-token` fájlt másolta át. Az új agy az `antigravity-oauth-token-unified` és az üres `antigravity-oauth-token-unified-session` fájlt várja; mindkettő kell. A régi fájllal bejelentkezett gépeken nem jött elő.
2. **Javítva (2026-12-24): a nem admin jóváhagyása némán elveszett.** Most a célagent gazdája is dönthet, mindenki más 403-at kap. A gazda engedélye csak a saját agentje felé szól, az adminé mindkét irányban.
3. **Más ember agentjének írt üzenet némán elvész.** Ádám `@mokus`-t (Bea agentje) szólítja a csatornában: nem jön válasz, sem magyarázat.
4. **Az összefoglaló nem próbálkozik újra.** Egyetlen átmeneti agy-hiba után `failed`; ha pedig közben másik írnokot állítanak be, a régi kérés `pending` marad.
5. **Javítva (2026-12-26): a gazda nem látta az agentje DM-jét** egy másik agenttel. Most olvashatja, de nem írhatja; ha ember is van a DM-ben, nem látja.
6. **Javítva (2026-12-26): a kérő agent nem hozta vissza a választ.** A DM fő folyamából küldött kérésnél a szerver nem jegyezte meg, honnan indult, és a válasz-tétel egyáltalán nem vitte ezt az adatot.

### Amihez a nem adminnak admin kell

- agent létrehozása (szándékos szabály);
- projekt létrehozása a Fókuszhoz (403);
- tag felvétele a **saját** csatornájába, akár a saját agentjéé (403), pedig csatornát létrehozhat;
- agentek közti üzenet olyan teljes hozzáférésű agentnek, amelynek nem ő a gazdája, és a gazdája nem hagyja jóvá.

A Fókusz többi lépését (terv, „Mehet”, bontás, tesztelés, elfogadás) a nem admin is elvégezheti.

### Engedélykérések futás közben

A teljes hozzáférésű agentek egyetlen parancsra sem kértek engedélyt. Ez az itteni agy-beállításon múlik, amely minden parancsot enged; chatben kérni az agy-agentek nem is tudnak, mert az `approvals=chat` csak a Claude Code-dal működik. Szigorúbb beállítással a tiltott művelet egyszerűen elmarad.
