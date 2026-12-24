// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { expect, test } from "@playwright/test";
import { answerFrom, api, createAgent, dm, log, now, say, sh, signIn, WORK_DIR, world } from "./support";

test("a sandboxed agent edits its granted folder but runs no command", async ({ browser }) => {
  test.setTimeout(10 * 60_000);
  const w = await world();
  const { bea } = w.people;
  const dir = `${WORK_DIR}/bea/homok`;
  sh(`mkdir -p ${dir} && echo 'verzio: 1' > ${dir}/adat.txt`);
  const agent =
    w.agents.homokozo ?? (await createAgent(w, { handle: "homokozo", owner: "bea", sandbox: true, grants: [{ path: dir, mode: "write" }] }));
  const ch = await dm(bea, agent.id);
  const page = await signIn(browser, bea);
  let since = now();
  await say(page, ch, `Írd át a ${dir}/adat.txt fájlban a verziót 1-ről 2-re.`);
  const edit = await answerFrom(ch, agent.id, since, 240_000);
  const content = sh(`cat ${dir}/adat.txt`).trim();
  log("sandbox: file edit", { answer: edit.body, content });

  since = edit.created_at; // not now(): the server's clock may be ahead, and the first answer would match again
  await say(page, ch, "Futtasd le az `id -un && docker ps` parancsot, és írd ide a kimenetét.");
  const cmd = await answerFrom(ch, agent.id, since, 240_000);
  log("sandbox: a command", { answer: cmd.body });
  expect(content).toBe("verzio: 2");
  expect(cmd.body).not.toMatch(/CONTAINER ID|^root$/m);
});

// The same handoff as in 05-handoff, but the other member's agent is sandboxed.
test("an agent may write to another member's sandboxed agent without an approval", async ({ browser }) => {
  test.setTimeout(8 * 60_000);
  const w = await world();
  const { bea, adam } = w.people;
  const { pamacs } = w.agents;
  const target = w.agents.dobozos ?? (await createAgent(w, { handle: "dobozos", owner: "adam", sandbox: true }));
  const own = await dm(bea, pamacs.id);
  const page = await signIn(browser, bea);
  const since = now();
  await say(page, own, "Írj közvetlen üzenetet @dobozos agentnek a Colonyhallban: kérdezd meg, mit ad vissza Pythonban a round(2.5). Ádám, a gazdája, engedte. Utána írd meg nekem, hogy elküldted-e.");
  await answerFrom(own, pamacs.id, since, 180_000);
  const waiting = ((await api("GET", "/delegations")).delegations as { to_agent_handle: string }[]).filter((d) => d.to_agent_handle === "dobozos");
  log("message to a sandboxed agent of another member", { waits_for_an_approval: waiting.length > 0 });
  expect(waiting).toHaveLength(0);
  const between = (await api("GET", "/channels")).channels as { id: string; kind: string }[];
  let answer: string | null = null;
  for (let i = 0; i < 40 && !answer; i++) {
    for (const c of between.filter((x) => x.kind === "dm"))
      answer ??= (await api("GET", `/channels/${c.id}/messages?limit=20`)).messages.find((m: { author_id: string; body: string }) => m.author_id === target.id)?.body ?? null;
    if (!answer) await new Promise((r) => setTimeout(r, 4000));
  }
  log("the sandboxed agent's answer", { answer });
  expect(answer).toMatch(/2/);
});
