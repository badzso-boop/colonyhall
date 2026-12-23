// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { expect, test } from "@playwright/test";
import { api, createAgent, log, signIn, waitFor, world } from "./support";

type Compaction = { id: string };

// The scribe runs like in production once with full access and once in the sandbox.
for (const sandbox of [false, true]) {
  test(`a ${sandbox ? "sandboxed" : "full-access"} scribe summarizes a channel`, async ({ browser }) => {
    test.setTimeout(6 * 60_000);
    const w = await world();
    const { bea, adam } = w.people;
    const handle = sandbox ? "irnok-homok" : "irnok";
    const scribe = w.agents[handle] ?? (await createAgent(w, { handle, owner: "norbi", sandbox, root: undefined }));
    await api("PUT", "/settings/compaction", { compact_threshold_tokens: 100_000, compactor_agent_id: scribe.id });
    const name = `osszefoglalo-${sandbox ? "homok" : "teljes"}-${Date.now() % 100000}`;
    const ch = (await api("POST", "/channels", { name, member_ids: [bea.id, adam.id] })) as { id: string };
    const lines: [typeof bea, string][] = [
      [bea, "A szeptemberi kampány színe legyen a türkiz."],
      [adam, "Rendben. A keret 340 ezer forint, ennél nem mehetünk feljebb."],
      [bea, "Döntsünk: a plakátot a Vasvári nyomda csinálja."],
      [adam, "Megegyeztünk. A határidő január 15."],
      [bea, "Nyitott kérdés: ki írja a szórólap szövegét?"],
    ];
    for (const [p, body] of lines) await api("POST", `/channels/${ch.id}/messages`, { body }, p.token);
    const c = (await api("POST", `/channels/${ch.id}/compactions`, {}, bea.token)) as Compaction;
    const done = await waitFor("the summary", async () => {
      const cur = await api("GET", `/channels/${ch.id}/compaction`, undefined, bea.token);
      return cur.has_pending_compaction ? null : cur;
    }, 150_000, 3000).catch((e: Error) => ({ error: e.message, last_compaction_id: undefined }));
    log(`${handle}: compaction`, { done: done.last_compaction_id === c.id, error: done.error });

    const page = await signIn(browser, bea);
    await page.goto(`/agent/c/${ch.id}`);
    await expect(page.getByText("📦 Összefoglaló a korábbi üzenetekről").first()).toBeVisible();
    await page.getByRole("button", { name: "Összefoglaló megnyitása" }).first().click().catch(() => undefined);
    const text = await page.locator("main").first().innerText();
    expect(text).toMatch(/türkiz/i);
    expect(text).toMatch(/340/);
    expect(text).toMatch(/Vasvári/);
  });
}
