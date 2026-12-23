// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { expect, test } from "@playwright/test";
import { answerFrom, dm, log, now, say, signIn, world } from "./support";

test("two members chat with each other in a DM", async ({ browser }) => {
  const w = await world();
  const { bea, adam } = w.people;
  const ch = await dm(bea, adam.id);
  const [pb, pa] = await Promise.all([signIn(browser, bea), signIn(browser, adam)]);
  await pa.goto(`/agent/c/${ch}`);
  await say(pb, ch, "Szia Ádám, itt vagy?");
  await expect(pa.getByText("Szia Ádám, itt vagy?").first()).toBeVisible();
  await say(pa, ch, "Itt vagyok, mondd!");
  await expect(pb.getByText("Itt vagyok, mondd!").first()).toBeVisible();
});

test("a full-access agent answers its owner and really has root and Docker", async ({ browser }) => {
  const w = await world();
  const ch = await dm(w.people.bea, w.agents.bodza.id);
  const page = await signIn(browser, w.people.bea);
  const since = now();
  await say(page, ch, "Futtasd le: `id -un` és `docker version --format '{{.Server.Version}}'`. Csak a két kimenetet írd vissza.");
  const m = await answerFrom(ch, w.agents.bodza.id, since);
  log("root agent: id and docker", { answer: m.body });
  expect(m.body).toContain("root");
  expect(m.body).toMatch(/\d+\.\d+\.\d+/);
  await expect(page.locator(`[data-message-id="${m.id}"]`).first()).toBeVisible();
});

test("an agent answers a mention in a channel, and another member's agent does not take the task", async ({ browser }) => {
  const w = await world();
  const page = await signIn(browser, w.people.adam);
  let since = now();
  await say(page, w.general, "@turbo mennyi 17*23? Csak a számot írd.");
  const m = await answerFrom(w.general, w.agents.turbo.id, since, 180_000, /391/);
  expect(m.body).toContain("391");

  since = now();
  await say(page, w.general, "@mokus mennyi 12*12? Csak a számot írd.");
  const other = await answerFrom(w.general, w.agents.mokus.id, since, 45_000).catch(() => null);
  log("member gives a task to another member's full-access agent", { answered: other?.body ?? null });
  expect(other?.body ?? "").not.toContain("144");
});
