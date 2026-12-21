// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { TooltipProvider } from "@/shared/ui";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import type { PlanBlock, PlanDetail } from "../api";
import { PlanDocumentView } from "./PlanDocumentView";
import { PlanLogView } from "./PlanLogView";
import { PlanReadyDialog } from "./PlanReadyDialog";

afterEach(() => {
  vi.unstubAllGlobals();
});

const basePlan: PlanDetail["plan"] = {
  id: "p1",
  number: 1,
  ref: "P-1",
  title: "Terv cím",
  slug: "terv-cim",
  state: "draft",
  channel_id: "c1",
  thread_root_id: "m1",
  file_path: "docs/plans/p1-terv-cim.md",
  plan_branch: "docs/plan-p1-terv-cim",
  created_by: "u1",
  created_at: "2026-12-09T10:00:00Z",
  updated_at: "2026-12-09T10:00:00Z",
};

const blocks: PlanBlock[] = [
  { id: "b1", kind: "chapter", number: "1", chapter: 1, text: "Első fejezet" },
  {
    id: "b2",
    kind: "requirement",
    number: "1.1",
    chapter: 1,
    ref: "K1",
    text: "Követelmény blokk",
  },
];

test("PlanDocumentView shows invalid tail banner, pending delete approve/reject, what-changed filter, and quote", async () => {
  const onQuote = vi.fn();
  const calls = stubApi(({ method, path, query }) => {
    if (path === "/plans/p1/revisions") {
      return json({
        revisions: [
          {
            revision: 3,
            commit_sha: "333",
            valid: false,
            problems: [{ code: "missing_e", block: "1.1", text: "Hiányzó E" }],
            submitted_by: "u2",
            created_at: "2026-12-09T10:05:00Z",
          },
          {
            revision: 2,
            commit_sha: "222",
            valid: true,
            problems: [],
            submitted_by: "u2",
            created_at: "2026-12-09T10:02:00Z",
          },
          {
            revision: 1,
            commit_sha: "111",
            valid: true,
            problems: [],
            submitted_by: "u2",
            created_at: "2026-12-09T10:00:00Z",
          },
        ],
      });
    }
    if (path === "/plans/p1/delete-requests") {
      return json({
        delete_requests: [
          {
            id: "d1",
            plan_id: "p1",
            block_ids: ["1.1"],
            reason: "Felesleges",
            request_message_id: "m2",
            requested_by: "u2",
            state: "pending",
            created_at: "2026-12-09T10:04:00Z",
          },
        ],
      });
    }
    if (path === "/plans/p1/document") {
      return json({
        plan: basePlan,
        revision: {
          revision: 2,
          commit_sha: "222",
          valid: true,
          problems: [],
          submitted_by: "u2",
          created_at: "2026-12-09T10:02:00Z",
        },
        header: "Terv fejléc",
        blocks,
        changes: query.get("since")
          ? [{ kind: "added", block: blocks[1] }]
          : [],
      });
    }
    if (method === "POST" && path === "/plans/p1/delete-requests/d1/decision") {
      return json({ id: "d1", state: "approved" });
    }
    return undefined;
  });

  const detail: PlanDetail = {
    plan: basePlan,
    last_revision: {
      revision: 3,
      commit_sha: "333",
      valid: false,
      problems: [
        { code: "missing_e", block: "1.1", line: 12, text: "Hiányzó E" },
      ],
      submitted_by: "u2",
      created_at: "",
    },
    valid_revision: {
      revision: 2,
      commit_sha: "222",
      valid: true,
      problems: [],
      submitted_by: "u2",
      created_at: "",
    },
    not_ready: [],
    pending_delete_requests: 1,
  };

  renderWithProviders(
    <PlanDocumentView detail={detail} onQuote={onQuote} chapterJump />,
  );

  expect(await screen.findByText(/Hiányzó E/)).toBeTruthy();
  expect(await screen.findByText(/Felesleges/)).toBeTruthy();
  expect(await screen.findByText(/Követelmény blokk/)).toBeTruthy();

  const quoteButtons = screen.getAllByRole("button", { name: "Idézd" });
  fireEvent.click(quoteButtons[1]!);
  expect(onQuote).toHaveBeenCalledWith(blocks[1]);

  fireEvent.click(screen.getByRole("button", { name: /Mi változott\?/ }));
  expect(screen.getByText(/Csak a változott blokkok/)).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Jóváhagyás" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "POST" &&
          c.path === "/plans/p1/delete-requests/d1/decision",
      ),
    ).toBe(true),
  );
});

test("PlanLogView renders revision list and expands raw source", async () => {
  stubApi(({ path }) => {
    if (path === "/plans/p1/revisions") {
      return json({
        revisions: [
          {
            revision: 1,
            commit_sha: "deadbeef1234",
            valid: true,
            problems: [],
            submitted_by: "u2",
            created_at: "2026-12-09T10:00:00Z",
          },
        ],
      });
    }
    if (path === "/plans/p1/revisions/1") {
      return json({
        revision: 1,
        commit_sha: "deadbeef1234",
        valid: true,
        problems: [],
        submitted_by: "u2",
        created_at: "2026-12-09T10:00:00Z",
        content: "# Raw Markdown Content",
      });
    }
    if (path === "/plans/p1/delete-requests")
      return json({ delete_requests: [] });
    return undefined;
  });

  renderWithProviders(<PlanLogView planId="p1" />);
  expect(await screen.findByText(/deadbeef/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Forrás" }));
  expect(await screen.findByText("# Raw Markdown Content")).toBeTruthy();
});

test("PlanReadyDialog blocks when not_ready is non-empty and confirms POST /ready when ready", async () => {
  const calls = stubApi(({ method, path }) => {
    if (method === "POST" && path === "/plans/p1/ready")
      return json({ ...basePlan, state: "ready" });
    return undefined;
  });

  const blocked: PlanDetail = {
    plan: basePlan,
    not_ready: ["chapter 2 is empty"],
    pending_delete_requests: 0,
  };
  const { client, rerender } = renderWithProviders(
    <PlanReadyDialog open onOpenChange={() => {}} detail={blocked} />,
  );
  expect(screen.getByText("chapter 2 is empty")).toBeTruthy();
  expect(
    (screen.getByRole("button", { name: "Mehet (Ready)" }) as HTMLButtonElement)
      .disabled,
  ).toBe(true);

  const ready: PlanDetail = {
    plan: basePlan,
    not_ready: [],
    pending_delete_requests: 0,
  };
  rerender(
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <PlanReadyDialog open onOpenChange={() => {}} detail={ready} />
      </TooltipProvider>
    </QueryClientProvider>,
  );
  const confirmBtn = screen.getByRole("button", {
    name: "Mehet (Ready)",
  }) as HTMLButtonElement;
  expect(confirmBtn.disabled).toBe(false);
  fireEvent.click(confirmBtn);
  await waitFor(() =>
    expect(
      calls.some((c) => c.method === "POST" && c.path === "/plans/p1/ready"),
    ).toBe(true),
  );
});

test("PlanReadyDialog launches F2 breakdown via POST /go when orchestrator and workers are chosen", async () => {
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
            agent_role: "orchestrator",
            state: "active",
            created_at: "",
          },
          {
            id: "w1",
            kind: "agent",
            handle: "coder-1",
            display_name: "Coder 1",
            role: "member",
            agent_role: "worker",
            state: "active",
            created_at: "",
          },
          {
            id: "t1",
            kind: "agent",
            handle: "tester-1",
            display_name: "Tester 1",
            role: "member",
            agent_role: "tester",
            state: "active",
            created_at: "",
          },
        ],
      });
    }
    if (method === "POST" && path === "/plans/p1/go")
      return json({ plan_id: "p1", breakdown_state: "open" }, 201);
    return undefined;
  });

  const ready: PlanDetail = {
    plan: { ...basePlan, state: "ready" },
    not_ready: [],
    pending_delete_requests: 0,
  };
  renderWithProviders(
    <PlanReadyDialog open onOpenChange={() => {}} detail={ready} />,
  );

  fireEvent.click(await screen.findByRole("checkbox", { name: "@coder-1" }));
  fireEvent.change(screen.getByLabelText("Karmester agent"), {
    target: { value: "o1" },
  });
  // The tester fits only the tester role: it is no reviewer candidate once picked (docs/27 3.1).
  expect(screen.queryByRole("checkbox", { name: "@orch" })).toBeNull();
  fireEvent.click(screen.getByRole("checkbox", { name: "@tester-1" }));

  const goBtn = screen.getByRole("button", {
    name: "Indítás (Mehet ▶)",
  }) as HTMLButtonElement;
  expect(goBtn.disabled).toBe(false);
  fireEvent.click(goBtn);
  await waitFor(() =>
    expect(
      calls.some((c) => c.method === "POST" && c.path === "/plans/p1/go"),
    ).toBe(true),
  );
  const go = calls.find((c) => c.path === "/plans/p1/go")!;
  expect(go.body).toMatchObject({
    orchestrator_id: "o1",
    worker_ids: ["w1"],
    reviewer_ids: [],
    tester_ids: ["t1"],
  });
});

test("PlanReadyDialog shows budget estimate and PlanLogView renders budget overrides", async () => {
  const budgetPayload = {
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
        five_hour_pct: 15,
        seven_day_pct: 25,
        warn_pct: 80,
        reserve_pct: 90,
        paused: false,
        snapshot_day: "2026-12-10",
        snapshot_seven_day_pct: 20,
        daily_allowance_pct: 20,
        daily_used_pct: 5,
        daily_remaining_pct: 15,
        daily_overrun_pct: 0,
        consecutive_cap_days: 0,
        status: "ok",
        agent_ids: [],
        updated_at: "2026-12-10T10:00:00Z",
      },
    ],
    plan_estimate: {
      plan_id: "p1",
      s_items: 2,
      m_items: 1,
      estimated_runs_min: 16,
      estimated_runs_max: 30,
      estimated_weekly_pct: 12.5,
      s_item_pct: 3.5,
      m_item_pct: 5.5,
    },
    overrides: [
      {
        id: "ov1",
        plan_id: "p1",
        account_key: "host:h1:claude-code",
        kind: "today_extra",
        day: "2026-12-10",
        extra_pct: 10,
        allow_weekend: false,
        reason: "Gyorsítás",
        created_by: "u1",
        created_at: "2026-12-10T11:00:00Z",
      },
    ],
    alerts: [],
    daily_metrics: [],
    waiting_items: [],
  };
  stubApi(({ path }) => {
    if (path === "/actors") return json({ actors: [] });
    if (path.startsWith("/focus/budget")) return json(budgetPayload);
    if (path === "/plans/p1/revisions") return json({ revisions: [] });
    if (path === "/plans/p1/delete-requests")
      return json({ delete_requests: [] });
    return undefined;
  });

  const ready: PlanDetail = {
    plan: { ...basePlan, state: "ready" },
    not_ready: [],
    pending_delete_requests: 0,
  };
  renderWithProviders(
    <PlanReadyDialog open onOpenChange={() => {}} detail={ready} />,
  );
  expect(
    await screen.findByText(/Becsült tervköltség: ~16–30 futás/),
  ).toBeTruthy();
  expect(screen.getByText(/Mért heti fogyásbecslés: ~12\.5%/)).toBeTruthy();

  renderWithProviders(<PlanLogView planId="p1" />);
  expect(await screen.findByText("Keretfelülírások")).toBeTruthy();
  expect(screen.getByText("Napi többlet")).toBeTruthy();
  expect(screen.getByText("+10% ma")).toBeTruthy();
});

test("PlanReadyDialog offers the channel's previous plan's team as a summary (issue 127 follow-up)", async () => {
  const agent = (id: string, handle: string, agent_role: string) => ({
    id,
    kind: "agent",
    handle,
    display_name: handle,
    role: "member",
    agent_role,
    state: "active",
    created_at: "",
  });
  const calls = stubApi(({ method, path }) => {
    if (path === "/actors")
      return json({
        actors: [
          agent("o1", "orch", "orchestrator"),
          agent("w1", "coder-1", "worker"),
          agent("t1", "tester-1", "tester"),
        ],
      });
    if (path === "/plans")
      return json({
        plans: [
          { ...basePlan, state: "ready" },
          { ...basePlan, id: "p0", number: 0, ref: "P-0", state: "closed" },
          {
            ...basePlan,
            id: "px",
            number: 5,
            ref: "P-5",
            state: "closed",
            channel_id: "other",
          },
        ],
      });
    if (path === "/plans/p0/run")
      return json({
        plan_id: "p0",
        orchestrator_id: "o1",
        worker_ids: ["w1", "gone"],
        reviewer_ids: [],
        tester_ids: ["t1"],
        final_prs: [],
        parallelism: 2,
        runs_used: 10,
        target_environment: "",
        approve_breakdown: false,
        breakdown_state: "approved",
        breakdown_note: "",
        approved_by: "u1",
        created_at: "",
        updated_at: "",
      });
    if (method === "POST" && path === "/plans/p1/go")
      return json({ plan_id: "p1", breakdown_state: "open" }, 201);
    return undefined;
  });

  renderWithProviders(
    <PlanReadyDialog
      open
      onOpenChange={() => {}}
      detail={{
        plan: { ...basePlan, state: "ready" },
        not_ready: [],
        pending_delete_requests: 0,
      }}
    />,
  );

  expect(await screen.findByText("Az előző terv (P-0) csapata:")).toBeTruthy();
  expect(screen.getByText("@tester-1")).toBeTruthy();
  // No pickers until "Change team".
  expect(screen.queryByRole("checkbox", { name: "@coder-1" })).toBeNull();
  expect(calls.some((c) => c.path === "/plans/px/run")).toBe(false);

  fireEvent.click(screen.getByRole("button", { name: "Indítás (Mehet ▶)" }));
  await waitFor(() =>
    expect(calls.some((c) => c.path === "/plans/p1/go")).toBe(true),
  );
  expect(calls.find((c) => c.path === "/plans/p1/go")!.body).toMatchObject({
    orchestrator_id: "o1",
    worker_ids: ["w1"],
    tester_ids: ["t1"],
    approve_breakdown: false,
  });

  fireEvent.click(screen.getByRole("button", { name: "Csapat módosítása" }));
  expect(screen.getByRole("checkbox", { name: "@coder-1" })).toBeTruthy();
});
