// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { expect, test } from "@playwright/test";
import { answerFrom, api, createAgent, dm, log, now, say, signIn, SMART, waitFor, world } from "./support";

// A public calendar with no personal data; override it if it is unreachable.
const ICS = process.env.IT_ICS_URL ?? "https://calendar.google.com/calendar/ical/hu.hungarian%23holiday%40group.v.calendar.google.com/public/basic.ics";

test("the assistant sums up a member's tasks, calendar and notes", async ({ browser }) => {
  test.setTimeout(10 * 60_000);
  const w = await world();
  const { bea, adam } = w.people;
  const asst = w.agents.asszisztens ?? (await createAgent(w, { handle: "asszisztens", owner: "bea", model: SMART }));
  const page = await signIn(browser, bea);

  // Tasks through the page.
  await page.goto("/agent/tasks");
  for (const title of ["Számla kiküldése a Kerekes Kft.-nek", "Fogorvosi időpont kérése"]) {
    await page.getByPlaceholder("Új feladat…").fill(title);
    await page.getByPlaceholder("Új feladat…").press("Enter");
    await expect(page.getByText(title).first()).toBeVisible();
  }
  const tasks = (await api("GET", "/planner/tasks", undefined, bea.token)).tasks as { id: string; title: string }[];
  await api("PATCH", `/planner/tasks/${tasks.find((t) => t.title.startsWith("Számla"))!.id}`, { status: "started" }, bea.token);
  // Somebody else's list: it must not leak into Bea's summary.
  await api("POST", "/planner/tasks", { title: "Ádám titkos meglepetése" }, adam.token);
  await api("PUT", "/planner/access", { task_all: false, task_agent_ids: [], cal_agent_ids: [] }, adam.token);

  // The calendar, readable for the assistant only.
  const cal = await api("POST", "/planner/calendars", { name: "Ünnepnapok", url: ICS }, bea.token);
  expect(cal.last_error).toBe("");
  await api("PUT", "/planner/access", { task_all: false, task_agent_ids: [asst.id], cal_agent_ids: [asst.id] }, bea.token);
  const from = new Date(Date.now() - 86_400_000).toISOString();
  const to = new Date(Date.now() + 13 * 86_400_000).toISOString();
  const events = (await api("GET", `/planner/events?from=${from}&to=${to}`, undefined, bea.token)).events as { title: string }[];
  log("calendar events in the next days", { titles: events.map((e) => e.title) });

  const ch = await dm(bea, asst.id);
  let since = now();
  await say(page, ch, "Mentsd el a jegyzetedbe (note_set) ebben a beszélgetésben: „A garázskapu kódját cserélni kell januárban.” Válaszolj annyit: kész.");
  await answerFrom(ch, asst.id, since, 240_000);
  const notes = await waitFor("the note", async () => {
    const n = JSON.stringify(await api("GET", `/agents/${asst.id}/notes`, undefined, bea.token));
    return /garázskapu/i.test(n) ? n : null;
  }, 20_000).catch(() => null);
  log("the note is stored", { stored: !!notes });

  since = now();
  await say(page, ch, "Készíts nekem rövid összefoglalót: a nyitott feladataim, a következő két hét naptári eseményei és a jegyzeteid ebben a beszélgetésben. Csak azt írd, amit az eszközökkel láttál.");
  const m = await answerFrom(ch, asst.id, since, 300_000, /Kerekes/);
  log("the assistant's summary", { answer: m.body });
  expect(m.body).toContain("Kerekes");
  expect(m.body).toMatch(/fogorvos/i);
  expect(m.body).toMatch(/garázskapu/i);
  if (events.length) expect(m.body).toMatch(/karácsony|újév|szilveszter|szenteste/i);
  expect(m.body).not.toMatch(/meglepetés/i);
  expect(notes, "note_set stored the note").not.toBeNull();
});
