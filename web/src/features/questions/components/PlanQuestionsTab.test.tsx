// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { Schemas } from "@/shared/api";
import { flaggable, inDigest } from "../model";
import { PlanQuestionsTab } from "./PlanQuestionsTab";

type Q = Schemas["Question"];
const hourAgo = () => new Date(Date.now() - 3_600_000).toISOString();
const q = (over: Partial<Q>): Q => ({
  id: "q41", number: 41, formatted_number: "Q-41", workspace_id: "w", asked_by: "w1", asked_by_handle: "coder-1",
  to_human: false, channel_id: "c1", channel_name: "p-1", thread_root_id: "t1", text: "Which table?", options: [],
  state: "answered", created_at: hourAgo(), answer: "The result table.", answered_by_handle: "orch", answered_at: hourAgo(),
  plan_id: "p1", routed: true, from_plan: true, refs: [{ block: "b1", number: "4.2", quote: "The result is saved." }], ...over,
});

function setup(list: Q[], digestFirst = false) {
  const posts: Array<{ path: string; body: unknown }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const u = new URL(req.url);
      const json = (b: unknown) => new Response(JSON.stringify(b), { headers: { "Content-Type": "application/json" } });
      if (req.method === "POST") {
        const body = await req.clone().json();
        posts.push({ path: u.pathname, body });
        return json({ ...list[0], flagged_at: new Date().toISOString(), flagged_by_handle: "norbi" });
      }
      expect(u.searchParams.get("plan_id")).toBe("p1");
      return json({ questions: list });
    }),
  );
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <PlanQuestionsTab planId="p1" digestFirst={digestFirst} />
    </QueryClientProvider>,
  );
  return { posts };
}

afterEach(() => vi.unstubAllGlobals());

test("lists the plan's questions with who answered and the quoted blocks", async () => {
  setup([q({}), q({ id: "q42", number: 42, formatted_number: "Q-42", from_plan: false, answered_by_handle: "norbi", refs: [], escalation_note: "Not in the plan." })]);
  const fromPlan = await screen.findByRole("article", { name: "Q-41" });
  expect(fromPlan.textContent).toContain("a tervből");
  expect(fromPlan.textContent).toContain("§4.2: “The result is saved.”");
  expect(fromPlan.textContent).toContain("@coder-1 kérdezte");
  const human = screen.getByRole("article", { name: "Q-42" });
  expect(human.textContent).toContain("ember");
  expect(human.textContent).toContain("A karmester összefoglalója: Not in the plan.");
  // Only an answer from the plan gets the "wrong" button.
  expect(within(human).queryByRole("button", { name: "Rossz" })).toBeNull();
});

test("the digest view shows the last day's answers from the plan; marking one wrong posts the note", async () => {
  const old = new Date(Date.now() - 2 * 86_400_000).toISOString();
  const { posts } = setup([q({}), q({ id: "q40", number: 40, formatted_number: "Q-40", answered_at: old })], true);
  const card = await screen.findByRole("article", { name: "Q-41" });
  expect(screen.queryByRole("article", { name: "Q-40" })).toBeNull();
  expect(screen.getByRole("button", { name: "Csak a napi összesítő (1)" }).getAttribute("aria-pressed")).toBe("true");

  fireEvent.click(within(card).getByRole("button", { name: "Rossz" }));
  fireEvent.change(within(card).getByRole("textbox", { name: "Miért rossz? (nem kötelező)" }), { target: { value: " K1 is the cache. " } });
  fireEvent.click(within(card).getByRole("button", { name: "Megjelölöm rossznak" }));
  await waitFor(() => expect(posts).toEqual([{ path: "/api/v1/questions/q41/flag", body: { note: "K1 is the cache." } }]));

  fireEvent.click(screen.getByRole("button", { name: "Mind" }));
  expect(screen.getByRole("article", { name: "Q-40" })).toBeTruthy();
});

test("flaggable and inDigest", () => {
  const now = Date.now();
  expect(flaggable(q({}))).toBe(true);
  expect(flaggable(q({ flagged_at: hourAgo() }))).toBe(false);
  expect(flaggable(q({ from_plan: false }))).toBe(false);
  expect(flaggable(q({ state: "escalated" }))).toBe(false);
  expect(inDigest(q({}), now)).toBe(true);
  expect(inDigest(q({ answered_at: new Date(now - 25 * 3_600_000).toISOString() }), now)).toBe(false);
});
