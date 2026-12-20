// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { Plan } from "@/features/plans";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import { AcceptanceTab } from "./components/AcceptanceTab";
import { testerResults } from "./model";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const plan: Plan = {
  id: "p1",
  number: 12,
  ref: "P-12",
  title: "Kvíz eredmények",
  slug: "kviz-eredmenyek",
  state: "acceptance",
  channel_id: "c1",
  thread_root_id: "m1",
  file_path: "docs/plans/p12.md",
  plan_branch: "plan/p12-kviz-eredmenyek",
  created_by: "u1",
  created_at: "2026-12-10T10:00:00Z",
  updated_at: "2026-12-10T10:00:00Z",
};

const run = {
  plan_id: "p1",
  orchestrator_id: "o1",
  worker_ids: ["w1"],
  reviewer_ids: [],
  tester_ids: ["t1"],
  parallelism: 1,
  runs_used: 3,
  target_environment: "",
  approve_breakdown: false,
  breakdown_state: "approved" as const,
  breakdown_note: "",
  approved_by: "u1",
  final_pr_url: "https://git.example.com/pulls/9",
  final_prs: [] as { url: string; repo_url: string; number: number }[],
  created_at: "2026-12-10T10:00:00Z",
  updated_at: "2026-12-10T10:00:00Z",
};

const block = (ref: string, text: string) => ({
  id: ref.toLowerCase(),
  kind: "acceptance" as const,
  number: "6.1",
  chapter: 6,
  ref,
  text,
});
const report = (
  workItem: string | undefined,
  at: string,
  steps: { ref: string; ok: boolean; actual?: string }[],
) => ({
  id: at,
  plan_id: "p1",
  work_item_id: workItem,
  tester_id: "t1",
  pass: steps.every((s) => s.ok),
  commit: "",
  environment: "local-preview",
  note: "",
  steps: steps.map((s) => ({ ...s, action: "try" })),
  file_ids: [],
  created_at: at,
});

function stub(
  extra?: (c: { method: string; path: string }) => Response | undefined,
) {
  return stubApi((c) => {
    const out = extra?.(c);
    if (out) return out;
    if (c.path === "/actors") return json({ actors: [] });
    if (c.path === "/work") return json({ run, items: [] });
    if (c.path === "/plans/p1/document")
      return json({
        plan,
        revision: {
          revision: 1,
          commit_sha: "abc1234",
          valid: true,
          problems: [],
          submitted_by: "u1",
          created_at: "",
        },
        header: "",
        blocks: [
          block("E1", "The result is saved."),
          block("E2", "The list fits on a phone."),
        ],
      });
    if (c.path === "/plans/p1/test-reports")
      return json({
        items: [
          report("wi1", "2026-12-10T11:00:00Z", [
            { ref: "E2", ok: false, actual: "overflows" },
          ]),
          report(undefined, "2026-12-10T12:00:00Z", [{ ref: "E1", ok: true }]),
        ],
      });
    if (c.method === "GET" && c.path === "/plans/p1/acceptances")
      return json({ items: [] });
    return undefined;
  });
}

test("testerResults: the plan branch's latest report wins over an item's", () => {
  const got = testerResults([
    report(undefined, "2026-12-10T12:00:00Z", [{ ref: "E1", ok: true }]),
    report("wi1", "2026-12-10T13:00:00Z", [{ ref: "e1", ok: false }]),
    report("wi1", "2026-12-10T11:00:00Z", [
      { ref: "E2", ok: false, actual: "500" },
    ]),
  ]);
  expect(got.get("E1")).toMatchObject({ ok: true, planLevel: true });
  expect(got.get("E2")).toMatchObject({
    ok: false,
    actual: "500",
    planLevel: false,
  });
});

test("AcceptanceTab shows the E points with the tester's result and sends the plan back with a failed point", async () => {
  const calls = stub((c) =>
    c.method === "POST" && c.path === "/plans/p1/acceptances"
      ? json({ id: "a1" }, 201)
      : undefined,
  );
  renderWithProviders(<AcceptanceTab plan={plan} />);

  const e1 = await screen.findByTestId("acceptance-point-E1");
  const e2 = screen.getByTestId("acceptance-point-E2");
  expect(
    within(e1).getByText("Tesztelő: rendben (local-preview)"),
  ).toBeTruthy();
  expect(await within(e2).findByText("overflows")).toBeTruthy();
  expect(
    screen.getByRole("link", { name: /Záró PR/ }).getAttribute("href"),
  ).toBe(run.final_pr_url);

  // Nothing failed yet: accept is open, send back is not.
  expect(
    (screen.getByRole("button", { name: "Elfogad" }) as HTMLButtonElement)
      .disabled,
  ).toBe(false);
  expect(
    (screen.getByRole("button", { name: /Visszaküld/ }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);

  fireEvent.click(within(e1).getByRole("button", { name: "OK" }));
  fireEvent.click(within(e2).getByRole("button", { name: "Hiba" }));
  fireEvent.change(screen.getByLabelText("Megjegyzés a(z) E2 ponthoz"), {
    target: { value: "kilóg" },
  });
  expect(
    (screen.getByRole("button", { name: "Elfogad" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Visszaküld (1 pont)" }));

  await waitFor(() =>
    expect(
      calls.some(
        (c) => c.method === "POST" && c.path === "/plans/p1/acceptances",
      ),
    ).toBe(true),
  );
  const post = calls.find((c) => c.method === "POST")!;
  expect(post.body).toEqual({
    accept: false,
    points: [
      { ref: "E1", ok: true },
      { ref: "E2", ok: false, note: "kilóg" },
    ],
  });
});

test("AcceptanceTab pages the points on a phone and shows a closed plan's decisions", async () => {
  stub();
  const view = renderWithProviders(<AcceptanceTab plan={plan} narrow />);
  expect(await screen.findByTestId("acceptance-point-E1")).toBeTruthy();
  expect(screen.queryByTestId("acceptance-point-E2")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Következő" }));
  expect(await screen.findByTestId("acceptance-point-E2")).toBeTruthy();
  expect(screen.getByText("2 / 2")).toBeTruthy();
  view.unmount();

  vi.unstubAllGlobals();
  stub((c) =>
    c.method === "GET" && c.path === "/plans/p1/acceptances"
      ? json({
          items: [
            {
              id: "a1",
              plan_id: "p1",
              decided_by: "u1",
              accept: false,
              note: "",
              points: [{ ref: "E2", ok: false, note: "kilóg" }],
              created_at: "2026-12-10T13:00:00Z",
            },
          ],
        })
      : undefined,
  );
  renderWithProviders(<AcceptanceTab plan={{ ...plan, state: "closed" }} />);
  expect(
    await screen.findByText("A terv lezárva: elfogadva, a záró PR merge-elve."),
  ).toBeTruthy();
  expect(await screen.findByText("Visszaküldve")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Elfogad" })).toBeNull();
});

test("AcceptanceTab links the final pull request of every repository the plan changed (17/5)", async () => {
  const finals = [
    {
      url: "https://git.example.com/acme/quiz-app/pulls/9",
      repo_url: "https://git.example.com/acme/quiz-app",
      number: 9,
    },
    {
      url: "https://git.example.com/acme/quiz-cli/pulls/4",
      repo_url: "https://git.example.com/acme/quiz-cli",
      number: 4,
    },
  ];
  stub((c) =>
    c.path === "/work"
      ? json({
          run: { ...run, final_pr_url: finals[0]!.url, final_prs: finals },
          items: [],
        })
      : undefined,
  );
  renderWithProviders(<AcceptanceTab plan={plan} />);
  expect(
    (
      await screen.findByRole("link", { name: "Záró PR: acme/quiz-app" })
    ).getAttribute("href"),
  ).toBe(finals[0]!.url);
  expect(
    screen
      .getByRole("link", { name: "Záró PR: acme/quiz-cli" })
      .getAttribute("href"),
  ).toBe(finals[1]!.url);
});

// A point is Markdown in the plan (a ### title and a list of fields): rendered, not one raw paragraph.
test("AcceptanceTab renders a point's Markdown", async () => {
  const md =
    "### E1: The result is saved\n- **requirement:** K1\n- **expected:** `42` is shown";
  stub((c) =>
    c.path === "/plans/p1/document"
      ? json({
          plan,
          revision: {
            revision: 1,
            commit_sha: "abc1234",
            valid: true,
            problems: [],
            submitted_by: "u1",
            created_at: "",
          },
          header: "",
          blocks: [block("E1", md)],
        })
      : undefined,
  );
  renderWithProviders(<AcceptanceTab plan={plan} />);
  const e1 = await screen.findByTestId("acceptance-point-E1");
  expect(within(e1).getByText("E1: The result is saved")).toBeTruthy();
  expect(within(e1).getAllByRole("listitem")).toHaveLength(2);
  expect(within(e1).getByText("requirement:").tagName).toBe("STRONG");
  expect(within(e1).queryByText(/###|\*\*/)).toBeNull();
});