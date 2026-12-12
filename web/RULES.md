# Webes felület szabályai (PWA: `web/`)

A PWA-ra vonatkozó, ellenőrizhető szabályok rövid katalógusa. Mindegyik szabálynál szerepel, hogy mi ellenőrzi: **gép** (lint, típusellenőrzés, teszt; a CI elbukik, ha sérül), vagy **review**. A részletes leírás és az indoklás: [`docs/08-frontend-architektura.md`](../docs/08-frontend-architektura.md) (zárójelben a fejezete), a kinézet: `docs/07-design-system.md`. Futtatás: `make test-web`, a lefedettség `make web-coverage`.

## Rétegek és fájlok

| # | Szabály | Ellenőrzés |
|---|---|---|
| UI-01 | Négy réteg, lefelé mutató függéssel: `app/` → `layout/` → `features/` → `shared/` (2. fejezet). | gép: `eslint.config.js`, `boundaries/dependencies` |
| UI-02 | Egy funkció egy másikat csak a gyökerén (`@/features/x` = `index.ts`) át használhat, a belsejét soha. | gép: `boundaries` (`fileInternalPath: "index.ts"`) |
| UI-03 | Minden forrásfájl egy rétegbe tartozik; `../../` import nincs; körkörös függés nincs. | gép: `boundaries/no-unknown-files`, `no-restricted-imports` |
| UI-04 | A rétegszabályok tényleg elkapják a hibát. | gép: `src/app/architecture.test.ts` (szándékos szabálysértésekkel lintel) |
| UI-05 | Egy funkció mappája: `index.ts`, `api.ts`, `model.ts`, `components/`, `pages/`, `locales/{hu,en}.json`, szükség szerint `events.ts`, `store.ts` (4. fejezet). Egy fájl egy komponens vagy egy téma; 400 sor fölött érdemes szétbontani. | review. A mostani 400 sor feletti fájlok (2026-12-12): `workshop/components/ExtensionsTab.tsx`, `agents/components/CreateAgentDialog.tsx`, `conversation/api.ts`, `admin/pages/SettingsPage.tsx`, `layout/split/SplitPage.tsx`, `admin/pages/RunsPage.tsx`, `sessions/components/SessionDetailView.tsx` (egy szerkesztő nézet, a szétbontás erőltetett lenne), `conversation/components/MessageItem.tsx`, `conversation/components/Composer.tsx`, `agents/components/AgentSettingsDialog.tsx`, `conversation/components/ConversationList.tsx`, `admin/model.ts` |
| UI-06 | Ha két funkciónak ugyanaz kell, és nem funkcióspecifikus, a `shared/`-be kerül; egy segéd egy helyen él (`shared/lib`, `shared/ui`, `shared/hooks`). | review |

## Adat és állapot

| # | Szabály | Ellenőrzés |
|---|---|---|
| UI-07 | Szerverről jövő adat TanStack Queryvel, a funkció `api.ts`-ében; komponensben nincs `fetch` (5. fejezet). | review (a 14. fejezet „Amit soha” listája) |
| UI-08 | Az API-típusok a generált `shared/api/schema.d.ts`-ből jönnek, kézzel írt API-típus nincs; a generált fájlt kézzel nem szerkesztjük. | gép: `make gen-check` |
| UI-09 | Élő frissítés WebSocket-eseményekből: a funkció `events.ts`-e iratkozik fel, az `app/` regisztrálja; funkciók nem hívják egymás belső függvényeit. | review |
| UI-10 | Felület-állapot Zustanddal, benne tiszta reducerrel. | review |
| UI-11 | Titok nem kerül `localStorage`-ba és URL-be. | review |

## Szövegek, stílus, biztonság

| # | Szabály | Ellenőrzés |
|---|---|---|
| UI-12 | Nincs beégetett felhasználói szöveg: i18n kulcsok, alapnyelv a magyar; a kulcsok minden nyelvben és névtérben megvannak (7. fejezet). | gép: `src/app/i18n.test.ts` (kulcsegyezés); a beégetett szöveg review |
| UI-13 | Nyers szín és Tailwind alappaletta nincs, csak design tokenek; a tokenek kontrasztja WCAG AA. | gép: `shared/styles/no-raw-colors.test.ts`, `shared/styles/contrast.test.ts` |
| UI-14 | `dangerouslySetInnerHTML` és `innerHTML` nincs. | gép: eslint `no-restricted-syntax` |
| UI-15 | Billentyűparancs csak a parancsregiszteren át, saját `keydown` figyelő nélkül. | review |
| UI-16 | Típusok `strict` módban, `noUncheckedIndexedAccess`; szabályt megkerülni (`eslint-disable`, `@ts-ignore`, `as any`) csak egysoros indoklással szabad. | gép: `tsc --noEmit`; a megkerülés review |
| UI-17 | Copyleft licencű függőség nincs. | gép: `make gen` (`THIRD_PARTY_NOTICES.md`) + review |

## Tesztek

| # | Szabály | Ellenőrzés |
|---|---|---|
| UI-T1 | **Lefedettség:** a teljes Vitest-futás a sorok és az utasítások legalább **75%-át** lefedi; a függvények és az ágak alsó határa egyelőre 65%, ezt emeljük 75% felé. A küszöb alá esés elbuktatja a futást. | gép: `web/vite.config.ts` `coverage.thresholds`; `make web-coverage`, a teljes `make ci` és a CI `web-test` jobja |
| UI-T2 | Tiszta logikához egységteszt, a fontos oldalakhoz és komponensekhez viselkedésteszt a felhasználó szemével (szerep és felirat szerint keresve). Az oldaltesztek a `shared/testing` segédjeit használják: hamis API a `fetch` mögött (`stubApi`), és a providerek (`renderWithProviders`). | review |
| UI-T3 | Új oldal vagy funkció a tesztjével együtt érkezik, hogy a lefedettség ne csökkenjen. | gép: UI-T1 |
