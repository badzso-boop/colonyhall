// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { Route, Routes } from "react-router";
import type { Plan } from "@/features/plans";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import { WorkItemsTab } from "./components/WorkItemsTab";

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
  state: "breakdown",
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
  worker_ids: ["w1", "w2"],
  reviewer_ids: [],
  parallelism: 2,
  budget_runs: 40,
  runs_used: 3,
  target_environment: "local-preview",
  approve_breakdown: true,
  breakdown_state: "proposed" as const,
  breakdown_note: "",
  approved_by: "u1",
  created_at: "2026-12-10T10:00:00Z",
  updated_at: "2026-12-10T10:00:00Z",
};

const items = [
  {
    id: "wi1",
    plan_id: "p1",
    ref: "P-12/1",
    number: 1,
    title: "Migráció hozzáadása",
    description: "",
    assignee_id: "w1",
    state: "assigned" as const,
    size: "S" as const,
    wave: 1,
    skip_test: false,
    test_kind: "unit",
    environment: "",
    refs: ["K1", "E1"],
    areas: ["migrations/"],
    rule_sections: [],
    depends_on: [],
    branch: "colony/coder-1/p12-1-migracio",
    pr_url: "https://git.example.com/pulls/12",
    commit_sha: "",
    review_commit: "",
    rounds: 1,
    open_questions: 0,
    human_touch: true,
    blocked_reason: "",
    summary: "",
    checklist: [],
    findings: [],
    created_by: "o1",
    created_at: "2026-12-10T10:00:00Z",
    updated_at: "2026-12-10T10:00:00Z",
  },
];

test("WorkItemsTab renders wave-grouped items, human_touch marker, and breakdown approval actions", async () => {
  const calls = stubApi(({ method, path }) => {
    if (path === "/actors") {
      return json({
        actors: [
          {
            id: "o1",
            kind: "agent",
            handle: "orch",
            display_name: "Orch",
            role: "member",
            state: "active",
            created_at: "",
          },
          {
            id: "w1",
            kind: "agent",
            handle: "coder-1",
            display_name: "Coder 1",
            role: "member",
            state: "active",
            created_at: "",
          },
        ],
      });
    }
    if (method === "GET" && path === "/work") return json({ run, items });
    if (method === "POST" && path === "/plans/p1/breakdown/decision")
      return json({ ...run, breakdown_state: "approved" });
    return undefined;
  });

  renderWithProviders(
    <Routes>
      <Route path="*" element={<WorkItemsTab plan={plan} />} />
    </Routes>,
  );

  expect(await screen.findByText(/Bontás jóváhagyásra vár/)).toBeTruthy();
  expect(screen.getAllByText("P-12/1").length).toBeGreaterThan(0);
  expect(screen.getAllByText("Migráció hozzáadása").length).toBeGreaterThan(0);
  expect(screen.getAllByText("Emberi beavatkozás").length).toBeGreaterThan(0);
  expect(screen.getByText(/plan\/p12-kviz-eredmenyek/)).toBeTruthy();

  // Request changes validates non-empty note and submits POST /breakdown/decision.
  fireEvent.click(screen.getByRole("button", { name: "Módosítás kérése" }));
  fireEvent.change(screen.getByLabelText("Módosítási kérés a karmesternek"), {
    target: { value: "Vond össze" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Visszaküldés" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) => c.method === "POST" && c.path === "/plans/p1/breakdown/decision",
      ),
    ).toBe(true),
  );
});

test("BreakdownApprovalCard approves breakdown on click", async () => {
  const calls = stubApi(({ method, path }) => {
    if (path === "/actors") return json({ actors: [] });
    if (method === "GET" && path === "/work") return json({ run, items });
    if (method === "POST" && path === "/plans/p1/breakdown/decision")
      return json({ ...run, breakdown_state: "approved" });
    return undefined;
  });

  renderWithProviders(
    <Routes>
      <Route path="*" element={<WorkItemsTab plan={plan} />} />
    </Routes>,
  );

  fireEvent.click(await screen.findByRole("button", { name: "Jóváhagyás" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "POST" &&
          c.path === "/plans/p1/breakdown/decision" &&
          (c.body as { decision?: string })?.decision === "approve",
      ),
    ).toBe(true),
  );
});

test("WorkItemsTab renders budget wait badge and BudgetPacingPanel overrides", async () => {
  const waitingItem = {
    ...items[0],
    id: "wi-wait",
    ref: "P-12/2",
    number: 2,
    state: "new" as const,
    assignee_id: undefined,
    budget_wait_reason: "five_hour_wait" as const,
    budget_wait_until: "2026-12-10T15:00:00Z",
  };
  const budgetOverview = {
    settings: {
      timezone: "Europe/Budapest",
      daily_share_cap: 20,
      five_hour_start_limit: 80,
      weekly_reserve: 90,
      updated_at: "2026-12-10T10:00:00Z",
    },
    accounts: [
      {
        id: "acc1",
        account_key: "host:h1:claude-code",
        client: "claude-code",
        label: "Main Claude",
        five_hour_pct: 84,
        seven_day_pct: 42,
        warn_pct: 80,
        reserve_pct: 90,
        paused: false,
        snapshot_day: "2026-12-10",
        snapshot_seven_day_pct: 21,
        daily_allowance_pct: 20,
        daily_used_pct: 21,
        daily_remaining_pct: 0,
        daily_overrun_pct: 1,
        consecutive_cap_days: 0,
        status: "daily_exhausted" as const,
        agent_ids: ["w1"],
        updated_at: "2026-12-10T10:00:00Z",
      },
    ],
    overrides: [],
    alerts: [
      {
        kind: "midweek_weekly_over_60",
        account_key: "host:h1:claude-code",
        message: "Midweek >60%",
        day: "2026-12-10",
      },
    ],
    daily_metrics: [],
    waiting_items: [],
  };
  const calls = stubApi(({ method, path }) => {
    if (path === "/actors") return json({ actors: [] });
    if (method === "GET" && path === "/work")
      return json({ run, items: [waitingItem] });
    if (method === "GET" && path.startsWith("/focus/budget"))
      return json(budgetOverview);
    if (method === "POST" && path === "/focus/budget/overrides")
      return json({ id: "ov1", kind: "today_extra", extra_pct: 10 }, 201);
    return undefined;
  });

  renderWithProviders(
    <Routes>
      <Route path="*" element={<WorkItemsTab plan={plan} />} />
    </Routes>,
  );

  expect(
    (await screen.findAllByText("Keretre vár (5ó)")).length,
  ).toBeGreaterThan(0);
  expect(await screen.findByText("Előfizetéses keretütemezés")).toBeTruthy();
  expect(screen.getByText("Midweek >60%")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Kezelés" }));
  fireEvent.click(await screen.findByRole("button", { name: "+10% ma" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "POST" &&
          c.path === "/focus/budget/overrides" &&
          (c.body as { kind?: string; extra_pct?: number })?.kind ===
            "today_extra" &&
          (c.body as { extra_pct?: number })?.extra_pct === 10,
      ),
    ).toBe(true),
  );
});
