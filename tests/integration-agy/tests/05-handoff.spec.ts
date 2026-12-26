// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { expect, test } from "@playwright/test";
import { answerFrom, api, dm, log, messages, now, say, signIn, waitFor, world } from "./support";

type Question = { id: string; formatted_number: string; state: string; text: string; channel_id: string; asked_by_handle: string; can_answer?: boolean };
type Delegation = { id: string; state: string; from_agent_handle: string; to_agent_handle: string; question_id: string; channel_id: string; message_id: string; decided_by_handle?: string };

// Bea is stuck; Ádám says yes to their agents talking. Neither is an admin.
test("two members let their agents talk, without an admin", async ({ browser }) => {
  test.setTimeout(12 * 60_000);
  const w = await world();
  const { bea, adam } = w.people;
  const { bodza, turbo } = w.agents;
  const [pb, pa] = await Promise.all([signIn(browser, bea), signIn(browser, adam)]);

  const people = await dm(bea, adam.id);
  await pa.goto(`/agent/c/${people}`);
  await say(pb, people, "Segítened kéne, elakadtam egy feladatban. Az egyik agentem beszélhet a te egyik agenteddel, hogy átadják egymásnak, és akkor tudj segíteni?");
  await expect(pa.getByText("elakadtam egy feladatban").first()).toBeVisible();
  await say(pa, people, "Igen, persze! Írjon a @turbo agentemnek.");
  await expect(pb.getByText("Igen, persze!").first()).toBeVisible();
  log("the two people agreed in their DM", { admin: false });

  const own = await dm(bea, bodza.id);
  let since = now();
  await say(
    pb,
    own,
    "Elakadtam: a Python `int(input())` hibát dob, ha a felhasználó azt írja be, hogy 3,5. Írj közvetlen üzenetet @turbo agentnek a Colonyhallban: 3-4 mondatos összefoglaló és konkrét segítségkérés. Ádám, a gazdája, engedte. Utána írd meg nekem, hogy elküldted-e.",
  );
  const sent = await answerFrom(own, bodza.id, since, 240_000);
  log("the asking agent's report to its owner", { answer: sent.body });

  const list = async (token?: string) => (await api("GET", "/delegations", undefined, token)).delegations as Delegation[];
  const d = await waitFor("a delegation", async () => (await list()).find((x) => x.from_agent_handle === "bodza" && x.to_agent_handle === "turbo"), 60_000);
  log("the message waits for an approval", { from: d.from_agent_handle, to: d.to_agent_handle, state: d.state });
  expect(d.state).toBe("pending");

  // Bea may not decide about Ádám's agent, and is told so.
  const questionOf = async (token: string) =>
    ((await api("GET", "/questions?state=open", undefined, token)).questions as Question[]).find((q) => q.id === d.question_id);
  const refused = await api("POST", `/questions/${d.question_id}/answer`, { answer: "Jóváhagyom" }, bea.token).then(
    () => null,
    (e: { status: number; body: string }) => e,
  );
  log("the asking agent's owner tries to approve", { who: bea.handle, http: refused?.status, error: refused?.body });
  expect(refused?.status).toBe(403);
  expect((await questionOf(bea.token))?.can_answer).toBe(false);
  expect((await list()).find((x) => x.id === d.id)?.state).toBe("pending");
  expect((await messages(d.channel_id)).some((m) => m.author_id === turbo.id)).toBe(false);

  // Ádám owns the target: he approves in the web app, without an admin.
  since = now();
  await pa.getByRole("button", { name: /Válaszra vár/ }).first().click();
  const approve = pa.getByRole("dialog").getByRole("button", { name: "Jóváhagyom" }).first();
  await expect(approve).toBeVisible();
  await pa.screenshot({ path: "test-results/handoff-adam-approves.png" });
  await approve.click();
  const decided = await waitFor("the approval", async () => (await list()).find((x) => x.id === d.id && x.state === "approved"), 30_000);
  log("the target agent's owner approved", { by: decided.decided_by_handle });
  expect(decided.decided_by_handle).toBe(adam.handle);

  const answer = await answerFrom(d.channel_id, turbo.id, since, 240_000);
  log("the other member's agent answered", { answer: answer.body });
  expect(answer.body).toMatch(/float|replace|try|except|Decimal/i);

  // The answer comes back to the conversation where Bea asked.
  const told = await answerFrom(own, bodza.id, since, 180_000);
  log("the asking agent brings the answer back to its owner", { told: told.body.slice(0, 400) });
  expect(told.body).toMatch(/float|replace|try|except|Decimal/i);

  // Both owners read what the agents said, and only read it.
  for (const [who, page] of [[bea, pb], [adam, pa]] as const) {
    const write = await api("POST", `/channels/${d.channel_id}/messages`, { body: "hi" }, who.token).then(
      () => 201,
      (e: { status: number }) => e.status,
    );
    const read = await canRead(d.channel_id, who.token);
    log("the owner and the agents' DM", { who: who.handle, read, write });
    expect(read).toBe(true);
    expect(write).toBe(403);
    await page.goto(`/agent/c/${d.channel_id}`);
    await expect(page.getByText("Csak olvasási jogod van ebben a beszélgetésben.")).toBeVisible();
    await expect(page.getByRole("textbox")).toHaveCount(0);
  }
  await pb.screenshot({ path: "test-results/handoff-bea-reads.png" });
});

async function canRead(channelId: string, token: string) {
  return api("GET", `/channels/${channelId}/messages`, undefined, token).then(
    () => true,
    (e: { status: number }) => e.status,
  );
}
