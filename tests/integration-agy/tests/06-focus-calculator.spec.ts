// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { expect, test } from "@playwright/test";
import { api, createAgent, log, sh, signIn, SMART, waitFor, WORK_DIR, world } from "./support";

const REPO = "http://127.0.0.1:18300/bot/szamologep";
const MODEL = process.env.IT_MODEL_FOCUS ?? SMART;

type Item = { branch: string; id: string; ref: string; title: string; state: string; rounds: number; blocked_reason: string; pr_url: string };
type Attention = { id: string; kind: string; plan_id: string; work_item_id?: string; work_item_ref?: string; reason?: string };
type Plan = { id: string; ref: string; state: string; thread_root_id: string; plan_branch: string; ready_proposed_at?: string };

// No agent has the tester role, so Bea tests each item: she runs the unit
// tests on its pushed branch.
async function testItem(it: Item, token: string) {
  const dir = `${WORK_DIR}/kozos/teszt`;
  const out = sh(`rm -rf ${dir}; git clone -q -b ${it.branch} ${REPO}.git ${dir} && cd ${dir} && python3 -m unittest discover 2>&1; echo "exit $?"`);
  const pass = /exit 0\s*$/.test(out) && /Ran [1-9]/.test(out);
  await api("POST", `/work/${it.id}/test`, pass ? { pass } : { pass, findings: [{ severity: "blocking", reason: out.slice(-1500) }] }, token);
  log("a human tested the item", { ref: it.ref, pass, result: out.trim().split("\n").slice(-4).join(" | ") });
}

// Bea, not an admin, has a calculator built by her own agents: one plans and
// orchestrates, two write code, one reviews. All have root and Docker.
test("Focus: a member's agents build a calculator app", async ({ browser }) => {
  test.setTimeout(60 * 60_000);
  const w = await world();
  const { bea } = w.people;
  const page = await signIn(browser, bea);

  const body = {
    name: "szamologep",
    description: "Calculator web app",
    repos: [{ url: REPO, provider: "gitea", default_branch: "main" }],
    commands: { ci_quick: "python3 -m unittest discover -v" },
  };
  const asMember = await api("POST", "/projects", body, bea.token).catch((e: { status: number; body: string }) => e);
  log("a member creates a project", { http: asMember.status ?? 201, error: asMember.body });
  const known = ((await api("GET", "/projects")).projects as { id: string; name: string }[]).find((p) => p.name === body.name);
  const project = asMember.id ? asMember : (known ?? (await api("POST", "/projects", body)));
  if (!asMember.id) log("BLOCKED until an admin creates the project");

  const root = `${WORK_DIR}/kozos/szamologep`;
  const spec = { owner: "bea" as const, root, model: MODEL };
  const agent = async (handle: string) => w.agents[handle] ?? (await createAgent(w, { ...spec, handle }));
  const orch = await agent("karmester");
  const coders = [await agent("bitbetyar"), await agent("kodmano")];
  const reviewer = await agent("sasszem");
  await waitFor("the project's checkout on the machine", async () => (await api("GET", `/projects/${project.id}/locations`)).locations.length > 0, 180_000, 5000);

  const ch = await api("POST", "/channels", { name: `szamologep-${Date.now() % 100000}` }, bea.token);
  for (const [i, a] of [orch, ...coders, reviewer].entries()) {
    const add = (token?: string) => api("POST", `/channels/${ch.id}/members`, { actor_id: a.id, can_write: true }, token);
    const err = await add(bea.token).then(() => null, (e: { status: number; body: string }) => e);
    if (i === 0) log("a member adds her own agent to her own channel", { http: err?.status ?? 200, error: err?.body });
    if (err) await add();
  }
  const created = await api("POST", "/plans", { title: "Számológép", channel_id: ch.id, project_id: project.id, architect_id: orch.id }, bea.token);
  const planId = created.plan.id as string;
  const detail = async () => (await api("GET", `/plans/${planId}`, undefined, bea.token)) as { plan: Plan; not_ready: string[] };
  await api("POST", `/channels/${ch.id}/messages`, {
    thread_root_id: created.plan.thread_root_id,
    body:
      `@karmester Webes számológép kell, Python 3 szabványos könyvtárral, külső csomag nélkül. ` +
      `K1: \`calc.py\`, \`calculate(a, op, b)\` függvény (+, -, *, /; nullával osztásnál ValueError), unittest-tesztekkel. ` +
      `K2: \`app.py\` HTTP-szerver a 8000-es porton: \`GET /api/calc?a=7&op=*&b=8\` → \`{"result": 56}\`, hiba esetén 400; ` +
      `a \`/\` oldalon \`#a\`, \`#op\` (select), \`#b\` mező, \`#calc\` gomb és \`#result\` kimenet; \`Dockerfile\` is kell, és unittest az API-ra. ` +
      `Pontosan két munka legyen: K1, majd az arra épülő K2. Minden döntést meghoztam, ne kérdezz vissza: írd meg a tervet, pushold, plan_submit, majd jelezd, hogy kész (plan_propose_ready).`,
  }, bea.token);

  await waitFor("a complete plan", async () => {
    const d = await detail();
    return d.not_ready.length === 0;
  }, 12 * 60_000, 5000).catch(async (e: Error) => {
    log("STUCK: the plan is not complete", { not_ready: (await detail()).not_ready });
    throw e;
  });
  log("the plan is written", { proposed: !!(await detail()).plan.ready_proposed_at });

  await page.goto(`/agent/focus/${planId}`);
  await expect(page.getByText("Számológép").first()).toBeVisible();
  await page.screenshot({ path: "test-results/focus-plan.png" });
  await api("POST", `/plans/${planId}/go`, {
    orchestrator_id: orch.id, worker_ids: coders.map((c) => c.id), reviewer_ids: [reviewer.id], parallelism: 2, budget_runs: 40, approve_breakdown: true,
  }, bea.token);
  log("a member pressed Go", { by: "bea" });

  // From here Bea only answers what the page asks of her.
  const seen = new Set<string>();
  const once = (key: string, step: string, data: Record<string, unknown> = {}) => {
    if (!seen.has(key)) log(step, data);
    const isNew = !seen.has(key);
    seen.add(key);
    return isNew;
  };
  await waitFor("the integration test", async () => {
    const { plan } = await detail();
    once(`plan ${plan.state}`, "plan state", { state: plan.state });
    const items = (await api("GET", `/work?plan_id=${planId}`, undefined, bea.token)).items as Item[];
    for (const it of items) once(`${it.ref} ${it.state} ${it.rounds}`, "work item", { ref: it.ref, title: it.title, state: it.state, rounds: it.rounds, blocked: it.blocked_reason || undefined, pr: it.pr_url || undefined });
    for (const a of ((await api("GET", "/focus/attention", undefined, bea.token)).items as Attention[]).filter((x) => x.plan_id === planId)) {
      const isNew = once(`att ${a.id}`, "needs a human", { kind: a.kind, item: a.work_item_ref, reason: a.reason });
      if (isNew && a.kind === "breakdown_proposed") await api("POST", `/plans/${planId}/breakdown/decision`, { decision: "approve" }, bea.token);
      if (a.kind === "work_test" && a.work_item_id) await testItem(items.find((x) => x.id === a.work_item_id)!, bea.token);
    }
    for (const q of (await api("GET", "/questions?state=open", undefined, bea.token)).questions as { id: string; formatted_number: string; text: string; asked_by_handle: string }[]) {
      if (once(`q ${q.id}`, "a question or approval", { number: q.formatted_number, from: q.asked_by_handle, text: q.text.slice(0, 300) }))
        await api("POST", `/questions/${q.id}/answer`, { answer: "A terv szerint, a te döntésed." }, bea.token).catch((e: Error) => log("answer refused", { error: e.message }));
    }
    return ["integration_test", "acceptance", "closed"].includes(plan.state);
  }, 40 * 60_000, 5000);

  // The app really works: build the plan branch, run it, use it in the browser.
  const { plan } = await detail();
  sh(`set -e
rm -rf ${WORK_DIR}/kozos/ellenorzes
git clone -q -b ${plan.plan_branch} ${REPO}.git ${WORK_DIR}/kozos/ellenorzes
docker build -q -t colonyhall-agy-it-calculator ${WORK_DIR}/kozos/ellenorzes
docker rm -f colonyhall-agy-it-calculator >/dev/null 2>&1 || true
docker run -d --name colonyhall-agy-it-calculator -p 127.0.0.1:18400:8000 colonyhall-agy-it-calculator`);
  try {
    const app = await browser.newPage();
    await waitFor("the calculator", async () => (await fetch("http://127.0.0.1:18400/")).ok, 30_000);
    await app.goto("http://127.0.0.1:18400/");
    await app.locator("#a").fill("7");
    await app.locator("#op").selectOption({ label: "*" }).catch(() => app.locator("#op").selectOption("*"));
    await app.locator("#b").fill("8");
    await app.locator("#calc").click();
    await expect(app.locator("#result")).toContainText("56");
    await app.screenshot({ path: "test-results/calculator.png" });
    log("the calculator works in Docker", { "7*8": await app.locator("#result").innerText() });
  } finally {
    sh("docker rm -f colonyhall-agy-it-calculator >/dev/null 2>&1 || true");
  }

  // Bea reports the test, accepts, and merges the final pull request.
  if (plan.state === "integration_test") await api("POST", `/plans/${planId}/integration-test`, { pass: true, note: "7*8=56" }, bea.token);
  await waitFor("the acceptance state", async () => (await detail()).plan.state === "acceptance", 60_000);
  await api("POST", `/plans/${planId}/acceptances`, { accept: true }, bea.token);
  const pr = await waitFor("the final pull request", async () => {
    const r = await fetch("http://127.0.0.1:18300/api/v1/repos/bot/szamologep/pulls?state=open");
    return ((await r.json()) as { number: number; base: { ref: string }; mergeable: boolean }[]).find((x) => x.base.ref === "main");
  }, 180_000, 5000);
  log("the final pull request waits for a human", { number: pr.number, mergeable: pr.mergeable });
  sh(`url=$(git -C ${root} remote get-url origin); token=\${url#http://bot:}; token=\${token%%@*}
curl -fsS -X POST -H "Authorization: token $token" -H 'Content-Type: application/json' -d '{"Do":"merge"}' http://127.0.0.1:18300/api/v1/repos/bot/szamologep/pulls/${pr.number}/merge`);
  await waitFor("the plan to close", async () => (await detail()).plan.state === "closed", 180_000, 5000);
  log("the plan is closed");
  await page.goto(`/agent/focus/${planId}`);
  await page.screenshot({ path: "test-results/focus-done.png" });
});
