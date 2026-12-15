// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import FocusMetricsPage from "./FocusMetricsPage";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const metricsPayload = {
  plans: [
    {
      plan_id: "p1",
      plan_ref: "P-1",
      plan_title: "Kvíz eredmények",
      plan_state: "in_progress",
      started_at: "2026-12-10T09:00:00Z",
      completed_at: "2026-12-10T11:30:00Z",
      completed: true,
      lead_time_seconds: 9000,
      total_items: 3,
      integrated_items: 3,
      s_items: 2,
      m_items: 1,
      human_messages: 4,
      human_messages_per_task: 1.33,
      human_cards_total: 6,
      human_cards_non_f2: 2,
      human_cards_per_task: 2,
      push_notifications: 1,
      questions_total: 4,
      questions_answered_from_plan: 3,
      questions_escalated: 1,
      questions_bad_count: 0,
      questions_plan_pct: 75,
      review_sendbacks: 1,
      test_sendbacks: 0,
      acceptance_sendbacks: 0,
      first_try_accept_pct: 66.67,
      runs_used: 18,
      runs_per_task: 6,
      estimated_runs_min: 16,
      estimated_runs_max: 26,
      runs_by_role: { worker: 15, orchestrator: 3 },
      input_tokens: 12000,
      output_tokens: 3400,
      cost_usd: 1.45,
      weekly_pct_used: 9.5,
      weekly_pct_by_account: { "host:h1:claude-code": 9.5 },
      repair_prs_14d: 0,
    },
  ],
  ab: {
    focus: {
      sample_count: 1,
      completed_count: 1,
      avg_human_messages_per_task: 1.33,
      avg_human_cards: 2,
      avg_lead_time_seconds: 9000,
      avg_runs_per_task: 6,
      avg_cost_usd: 1.45,
      first_try_accept_pct: 66.67,
      total_repair_prs_14d: 0,
    },
    channels: {
      sample_count: 2,
      completed_count: 1,
      avg_human_messages_per_task: 9.5,
      avg_human_cards: 5,
      avg_lead_time_seconds: 14400,
      avg_runs_per_task: 24,
      avg_cost_usd: 3.1,
      total_repair_prs_14d: 1,
    },
    baselines: [
      {
        id: "b1",
        title: "H5P kvíz export (csatorna)",
        size: "M",
        human_messages: 12,
        human_cards: 0,
        interruptions: 6,
        runs_count: 28,
        lead_seconds: 18000,
        repair_prs_14d: 1,
        cost_usd: 3.5,
        note: "F1 előtti mérés",
        created_by: "u1",
        created_at: "2026-12-08T10:00:00Z",
      },
    ],
    channel_threads: [
      {
        thread_root_id: "t1",
        channel_id: "c1",
        channel_name: "fejlesztes",
        title: "Bejelentkezés javítás",
        human_messages: 7,
        interruptions: 4,
        runs_count: 20,
        lead_seconds: 10800,
        cost_usd: 2.7,
        started_at: "2026-12-09T08:00:00Z",
        last_run_at: "2026-12-09T11:00:00Z",
      },
    ],
  },
  sessions: {
    total_sessions: 10,
    active_sessions: 3,
    stale_sessions: 0,
    stale_events_total: 0,
    stale_ratio_pct: 0,
    untitled_sessions: 1,
    untitled_pct: 10,
    avg_start_context_with_session: 4200,
    avg_start_context_without_session: 11800,
    samples_with_session: 8,
    samples_without_session: 4,
    blocked_to_answer_avg_seconds: 420,
    blocked_to_answer_median_seconds: 300,
    blocked_answer_samples: 3,
  },
  gate: {
    completed_plans: 1,
    min_plans_required: 2,
    max_non_f2_cards_per_plan: 2,
    max_cards_allowed: 5,
    min_correct_pct: 80,
    max_runs_to_estimate_ratio: 0.69,
    max_ratio_allowed: 2.0,
    gate_ready: false,
  },
  generated_at: "2026-12-11T12:00:00Z",
};

test("FocusMetricsPage renders §16.0 gate, §15 A/B comparison, per-plan row, §19.13 sessions, and creates baseline", async () => {
  const calls = stubApi(({ method, path }) => {
    if (path === "/version")
      return json({ version: "dev", features: { focus: true } });
    if (path === "/auth/session")
      return json({
        actor: {
          id: "u1",
          kind: "human",
          handle: "norbi",
          display_name: "Norbi",
          role: "owner",
          state: "active",
          created_at: "",
        },
        csrf_token: "x",
      });
    if (method === "GET" && path === "/focus/metrics")
      return json(metricsPayload);
    if (method === "POST" && path === "/focus/ab-baselines")
      return json(
        { ...metricsPayload.ab.baselines[0], id: "b2", title: "Új baseline" },
        201,
      );
    return undefined;
  });

  renderWithProviders(
    <Routes>
      <Route path="/focus/metrics" element={<FocusMetricsPage />} />
    </Routes>,
    { path: "/focus/metrics" },
  );

  expect(await screen.findByText("Fókusz mérőszámok és A/B")).toBeTruthy();
  expect(await screen.findByText("Döntési kapu")).toBeTruthy();
  // No question answered from a plan yet: the accuracy has no value.
  expect(screen.getByText("Még nincs adat")).toBeTruthy();
  expect(screen.getByText("H5P kvíz export (csatorna)")).toBeTruthy();
  expect(screen.getByText(/#fejlesztes · Bejelentkezés javítás/)).toBeTruthy();
  expect(screen.getByText("Kvíz eredmények")).toBeTruthy();
  expect(screen.getByText("4200 token")).toBeTruthy();

  fireEvent.click(
    screen.getByRole("button", { name: "Új csatornás mérőpont" }),
  );
  fireEvent.change(screen.getByLabelText("Funkció / szál címe"), {
    target: { value: "Új baseline" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Rögzítés" }));

  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "POST" &&
          c.path === "/focus/ab-baselines" &&
          (c.body as { title?: string })?.title === "Új baseline",
      ),
    ).toBe(true),
  );
});

test("FocusMetricsPage renders disabled notice when COLONY_FEATURE_FOCUS is off", async () => {
  stubApi(({ path }) => {
    if (path === "/version")
      return json({ version: "dev", features: { focus: false } });
    if (path === "/auth/session")
      return json({
        actor: {
          id: "u1",
          kind: "human",
          handle: "norbi",
          display_name: "Norbi",
          role: "owner",
          state: "active",
          created_at: "",
        },
        csrf_token: "x",
      });
    return undefined;
  });

  renderWithProviders(<FocusMetricsPage />, { path: "/focus/metrics" });
  expect(
    await screen.findByText(
      "A Fókusz felület ezen a szerveren ki van kapcsolva.",
    ),
  ).toBeTruthy();
});
