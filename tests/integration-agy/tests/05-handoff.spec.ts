// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { expect, test } from "@playwright/test";
import { answerFrom, api, dm, log, messages, now, say, signIn, waitFor, world } from "./support";

type Question = { id: string; formatted_number: string; state: string; text: string; channel_id: string; asked_by_handle: string };
type Delegation = { id: string; state: string; from_agent_handle: string; to_agent_handle: string; question_id: string; channel_id: string; message_id: string };

// Bea is stuck; Ádám says yes to their agents talking. Neither is an admin.
test("two members let their agents talk: where does it stop?", async ({ browser }) => {
  test.setTimeout(12 * 60_000);
  const w = await world();
  const { bea, adam, norbi } = w.people;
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

  // What do the two owners see, and can they decide?
  for (const p of [adam, bea]) {
    const qs = ((await api("GET", "/questions?state=open", undefined, p.token)).questions ?? []) as Question[];
    const seen = qs.find((q) => q.id === d.question_id);
    let status = 200;
    let error = "";
    await api("POST", `/questions/${d.question_id}/answer`, { answer: "Jóváhagyom" }, p.token).catch((e: { status: number; body: string }) => {
      status = e.status;
      error = e.body;
    });
    await new Promise((r) => setTimeout(r, 3000));
    const state = (await list()).find((x) => x.id === d.id)?.state;
    log("a non-admin owner tries to approve", { who: p.handle, sees_the_question: !!seen, http: status, error, delegation_after: state });
    expect(state, `${p.handle} must not be able to approve`).toBe("pending");
  }
  // What does the target's owner see in the web app?
  await pa.goto("/agent/activity");
  await pa.waitForTimeout(3000);
  await pa.screenshot({ path: "test-results/handoff-adam-activity.png" });
  const dmTexts = (await messages(d.channel_id)).map((m) => m.body);
  log("what the target's owner sees after his refused approval", {
    question_on_activity_page: (await pa.locator("body").innerText()).includes("Q-"),
    explanation_in_the_agents_dm: dmTexts.some((b) => /admin/i.test(b)),
  });
  since = now();
  expect((await messages(d.channel_id)).some((m) => m.author_id === turbo.id)).toBe(false);
  log("BLOCKED until an admin decides", { admin: norbi.handle });

  // The admin approves in the web app.
  const pn = await signIn(browser, norbi);
  await pn.goto(`/agent/c/${d.channel_id}`);
  const approve = pn.getByRole("button", { name: "Jóváhagyom" }).first();
  await expect(approve).toBeVisible();
  await approve.click();
  await waitFor("the approval", async () => (await list()).find((x) => x.id === d.id)?.state === "approved", 30_000);
  log("the admin approved", { by: norbi.handle });

  const answer = await answerFrom(d.channel_id, turbo.id, since, 240_000);
  log("the other member's agent answered", { answer: answer.body });
  expect(answer.body).toMatch(/float|replace|try|except|Decimal/i);

  const told = await answerFrom(own, bodza.id, since, 90_000).catch(() => null);
  log("does the asking agent bring the answer back to its owner", { told: told?.body.slice(0, 400) ?? null });
  const members = (await api("GET", `/channels/${d.channel_id}/members`)).members as { actor_id: string }[];
  log("who can read the agents' DM", { members: members.length, bea: await canRead(d.channel_id, bea.token), adam: await canRead(d.channel_id, adam.token) });
});

async function canRead(channelId: string, token: string) {
  return api("GET", `/channels/${channelId}/messages`, undefined, token).then(
    () => true,
    (e: { status: number }) => e.status,
  );
}
