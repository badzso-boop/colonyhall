// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { appendFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { expect, type Browser, type Page } from "@playwright/test";
import { ADMIN_TOKEN, api, loadState, sh, stateDir, suite, waitFor, WORK_DIR } from "../stack/lib.mjs";

export { ADMIN_TOKEN, api, sh, waitFor, WORK_DIR };

export const FAST = process.env.IT_MODEL_FAST ?? "gemini-4-hydrogen-low";
export const SMART = process.env.IT_MODEL_SMART ?? "gemini-4-neon-medium";

export type Person = { id: string; handle: string; name: string; password: string; token: string };
export type Agent = { id: string; handle: string; owner: "bea" | "adam" | "norbi" };
export type World = { people: Record<"norbi" | "bea" | "adam", Person>; agents: Record<string, Agent>; general: string };

const worldFile = join(stateDir, "world.json");

type AgentSpec = {
  handle: string;
  owner: Agent["owner"];
  model?: string;
  role?: string;
  sandbox?: boolean;
  root?: string;
  grants?: { path: string; mode: "read" | "write" }[];
  instructions?: string;
};

export async function createAgent(w: World, s: AgentSpec): Promise<Agent> {
  const model = s.model ?? FAST;
  const created = await api("POST", "/agents", {
    handle: s.handle,
    display_name: s.handle,
    owner_id: w.people[s.owner].id,
    agent_role: s.role ?? "general",
    channel_ids: [w.general],
    instructions: s.instructions,
    grants: s.grants,
    host: {
      host_id: loadState().hostId,
      client: "antigravity",
      model,
      work_model: model,
      allow_work: true,
      permission_mode: "acceptEdits",
      ...(s.sandbox ? { mode: "compact", sandbox: true } : { mode: "direct", sandbox: false, root_dir: s.root ?? `${WORK_DIR}/${s.owner}` }),
    },
  });
  const a: Agent = { id: created.actor.id, handle: s.handle, owner: s.owner };
  w.agents[s.handle] = a;
  writeFileSync(worldFile, JSON.stringify(w, null, 2));
  return a;
}

/** The admin (@norbi), two members and their three developer agents each; created once per stack. */
export async function world(): Promise<World> {
  if (existsSync(worldFile)) {
    const w = JSON.parse(readFileSync(worldFile, "utf8")) as World;
    const me = await api("GET", "/me", undefined, w.people.bea.token).catch(() => null);
    if (me) return w;
  }
  const me = await api("GET", "/me");
  const channels = await api("GET", "/channels");
  const w: World = {
    people: { norbi: { id: me.id ?? me.actor.id, handle: "norbi", name: "Norbi", password: "colonyhall-dev-password", token: ADMIN_TOKEN } } as World["people"],
    agents: {},
    general: channels.channels.find((c: { name: string }) => c.name === "general").id,
  };
  await api("PUT", "/settings/language", { language: "hu" });
  for (const [handle, name] of [["bea", "Bea"], ["adam", "Ádám"]] as const) {
    const password = `teszt-jelszo-${handle}-2026`;
    const r = await api("POST", "/actors", { kind: "human", handle, display_name: name, role: "member", password });
    const actor = r.actor ?? r;
    const token = r.token ?? (await api("POST", `/actors/${actor.id}/tokens`, { name: "integration" })).token;
    w.people[handle] = { id: actor.id, handle, name, password, token };
    await api("POST", `/channels/${w.general}/members`, { actor_id: actor.id }).catch(() => undefined);
  }
  for (const handle of ["bodza", "mokus", "pamacs"]) await createAgent(w, { handle, owner: "bea" });
  for (const handle of ["turbo", "csavar", "fogas"]) await createAgent(w, { handle, owner: "adam" });
  return w;
}

/** A browser page signed in through the login form. */
export async function signIn(browser: Browser, p: Person): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  await page.goto("/agent/login");
  await page.getByLabel(/Felhasználónév|Username/).fill(p.handle);
  await page.getByLabel(/Jelszó|Password/).fill(p.password);
  await page.getByRole("button", { name: /^(Belépés|Sign in|Log in)$/ }).click();
  await expect(page).not.toHaveURL(/login/);
  return page;
}

export async function dm(by: Person, ...ids: string[]): Promise<string> {
  const r = await api("POST", "/dms", { actor_ids: ids }, by.token);
  return (r.channel ?? r).id;
}

/** Types a message into the open conversation like a person does. */
export async function say(page: Page, channelId: string, body: string) {
  if (!page.url().includes(`/c/${channelId}`)) await page.goto(`/agent/c/${channelId}`);
  const box = page.getByRole("textbox", { name: /^(Üzenet|Message)$/ }).first();
  await box.fill(body);
  await box.press("Escape"); // closes the mention list, if it opened
  await page.getByRole("button", { name: /^(Küldés|Send)$/ }).first().click();
  await expect(box).toHaveValue("");
}

export type Msg = { id: string; author_id: string; body: string; kind: string; created_at: string; thread_root_id?: string };

/** Every message of a conversation, threads included, oldest first. */
export async function messages(channelId: string, token = ADMIN_TOKEN): Promise<Msg[]> {
  const top = (await api("GET", `/channels/${channelId}/messages?limit=100`, undefined, token)).messages as (Msg & { reply_count: number })[];
  const all: Msg[] = [...top];
  for (const m of top.filter((x) => x.reply_count > 0)) {
    const t = await api("GET", `/messages/${m.id}/thread`, undefined, token);
    all.push(...(t.messages ?? t.replies ?? []).filter((r: Msg) => r.id !== m.id));
  }
  return all.sort((a, b) => a.created_at.localeCompare(b.created_at));
}

/** Waits for the next message of an author after `since`. */
export function answerFrom(channelId: string, authorId: string, since: string, ms = 180_000, match = /./s, token = ADMIN_TOKEN): Promise<Msg> {
  return waitFor(
    "an answer",
    async () => (await messages(channelId, token)).find((m) => m.author_id === authorId && m.kind === "text" && m.created_at > since && match.test(m.body)),
    ms,
    2000,
  );
}

export const now = () => new Date().toISOString();

const logFile = join(suite, "test-results", "permission-log.jsonl");
/** One line of the permission log: who was asked, who could decide, what stopped. */
export function log(step: string, data: Record<string, unknown> = {}) {
  mkdirSync(join(suite, "test-results"), { recursive: true });
  appendFileSync(logFile, JSON.stringify({ at: now(), step, ...data }) + "\n");
  console.log(`   [log] ${step} ${JSON.stringify(data)}`);
}
