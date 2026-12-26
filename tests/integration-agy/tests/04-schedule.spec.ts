// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { expect, test } from "@playwright/test";
import { answerFrom, api, dm, log, now, signIn, world } from "./support";

test("a scheduled message wakes the member's agent on time", async ({ browser }) => {
  test.setTimeout(7 * 60_000);
  const w = await world();
  const { adam } = w.people;
  const { csavar } = w.agents;
  const ch = await dm(adam, csavar.id);
  const at = new Date(Date.now() + 75_000);
  const s = await api("POST", "/schedules", { channel_id: ch, at: at.toISOString(), body: "Ütemezett feladat: írd le egy mondatban, hogy mennyi 6*7." }, adam.token);
  const page = await signIn(browser, adam);
  await page.goto("/agent/schedules");
  await expect(page.getByText("Ütemezett feladat").first()).toBeVisible();
  const m = await answerFrom(ch, csavar.id, now(), 300_000, /42/);
  log("scheduled task", { due: at.toISOString(), answered: m.created_at, answer: m.body });
  expect(new Date(m.created_at).getTime()).toBeGreaterThan(at.getTime() - 1000);
  const list = (await api("GET", `/schedules/${s.id}/runs`, undefined, adam.token)).runs as { state: string }[];
  expect(list[0].state).toBe("done");
});

test("an automation asks an agent and posts its answer", async () => {
  test.setTimeout(6 * 60_000);
  const w = await world();
  const { adam } = w.people;
  const { fogas } = w.agents;
  const a = await api("POST", "/automations", {
    title: "Napi tipp",
    trigger: { kind: "cron", cron: "0 7 * * *", timezone: "Europe/Budapest" },
    action: { kind: "ask_agent", agent: "fogas", prompt: "Írj egy egymondatos git-tippet." },
    output: { channel_id: w.general },
  }, adam.token);
  const since = now();
  await api("POST", `/automations/${a.id}/run-now`, undefined, adam.token);
  const m = await answerFrom(w.general, fogas.id, since, 240_000, /git/i);
  log("automation: ask_agent", { answer: m.body });
  await api("DELETE", `/automations/${a.id}`, undefined, adam.token);
});
