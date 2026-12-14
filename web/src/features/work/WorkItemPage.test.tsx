// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import WorkItemPage from "./pages/WorkItemPage";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const plan = {
  id: "p1",
  number: 12,
  ref: "P-12",
  title: "Kvíz eredmények",
  slug: "kviz-eredmenyek",
  state: "in_progress" as const,
  channel_id: "c1",
  thread_root_id: "m1",
  file_path: "docs/plans/p12.md",
  plan_branch: "plan/p12-kviz-eredmenyek",
  created_by: "u1",
  created_at: "2026-12-10T10:00:00Z",
  updated_at: "2026-12-10T10:00:00Z",
};

const item = {
  id: "wi1",
  plan_id: "p1",
  ref: "P-12/1",
  number: 1,
  title: "API végpont",
  description: "POST /quiz-results implementálása",
  assignee_id: "w1",
  state: "review" as const,
  size: "M" as const,
  wave: 1,
  skip_test: false,
  test_kind: "api",
  environment: "local-preview",
  refs: ["K1", "§4.1"],
  areas: ["internal/modules/quiz/"],
  rule_sections: ["api_contract"],
  depends_on: [],
  rules_version: 2,
  branch: "colony/coder-1/p12-1-api-vegpoint",
  session_name: "add-quiz-api-endpoint",
  pr_url: "",
  commit_sha: "deadbeef",
  rounds: 1,
  open_questions: 0,
  human_touch: true,
  blocked_reason: "",
  summary: "Kész az API végpont",
  checklist: [{ item: "Helyi tesztek", status: "ok" as const }],
  findings: [
    {
      file: "quiz.go",
      line: 42,
      severity: "blocking" as const,
      reason: "Hiányzó RLS",
      ref: "K1",
    },
  ],
  thread_root_id: "th1",
  created_by: "o1",
  created_at: "2026-12-10T10:00:00Z",
  updated_at: "2026-12-10T10:05:00Z",
};

test("WorkItemPage renders block text references, findings, runs, test reports, events, and submits review verdict", async () => {
  const calls = stubApi(({ method, path }) => {
    if (path === "/version")
      return json({ version: "dev", features: { focus: true } });
    if (path === "/auth/session") {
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
    }
    if (path === "/actors") {
      return json({
        actors: [
          {
            id: "u1",
            kind: "human",
            handle: "norbi",
            display_name: "Norbi",
            role: "owner",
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
    if (path === "/work/wi1") return json(item);
    if (path === "/plans/p1")
      return json({ plan, not_ready: [], pending_delete_requests: 0 });
    if (path === "/plans/p1/document") {
      return json({
        plan,
        revision: {
          revision: 1,
          commit_sha: "abc",
          valid: true,
          problems: [],
          submitted_by: "u1",
          created_at: "",
        },
        header: "Header",
        blocks: [
          {
            id: "b1",
            kind: "requirement",
            number: "3.1",
            chapter: 3,
            ref: "K1",
            text: "A kvíz eredménye mentődik.",
          },
          {
            id: "b2",
            kind: "paragraph",
            number: "4.1",
            chapter: 4,
            text: "quiz_result tábla + RLS.",
          },
        ],
      });
    }
    if (path === "/work") return json({ items: [item] });
    if (path === "/work/wi1/events") {
      return json({
        events: [
          {
            id: "ev1",
            kind: "intervention",
            from_state: "in_progress",
            to_state: "in_progress",
            actor_id: "u1",
            note: "Közvetlen emberi üzenet",
            details: {},
            created_at: "2026-12-10T10:03:00Z",
          },
        ],
      });
    }
    if (path === "/runs") {
      return json({
        runs: [
          {
            id: "run1",
            workspace_id: "ws1",
            agent_id: "w1",
            phase: "direct",
            client: "claude-code",
            model: "sonnet",
            session_id: "s1",
            items: 1,
            input_tokens: 1000,
            output_tokens: 500,
            cache_read_tokens: 0,
            cache_write_tokens: 0,
            duration_ms: 4200,
            status: "ok",
            created_at: "2026-12-10T10:02:00Z",
          },
        ],
      });
    }
    if (path === "/test-runs") {
      return json({
        test_runs: [
          {
            id: "tr1",
            project_id: "proj1",
            source: "guard",
            requested_by: "w1",
            level: "unit",
            command: "go test ./...",
            format: "go-json",
            status: "passed",
            ref: "colony/coder-1/p12-1-api-vegpoint",
            commit: "deadbeef",
            url: "",
            total: 10,
            passed: 10,
            failed: 0,
            skipped: 0,
            flaky: 0,
            duration_ms: 1500,
            created_at: "2026-12-10T10:04:00Z",
          },
        ],
      });
    }
    if (method === "POST" && path === "/work/wi1/review") {
      return json({ ...item, state: "fix", rounds: 2 });
    }
    return undefined;
  });

  renderWithProviders(
    <Routes>
      <Route
        path="/focus/:planId/work/:workItemId"
        element={<WorkItemPage />}
      />
    </Routes>,
    { path: "/focus/p1/work/wi1" },
  );

  expect(await screen.findByText("P-12/1 · API végpont")).toBeTruthy();
  expect(screen.getByText("Munkamenet: add-quiz-api-endpoint")).toBeTruthy();
  expect(await screen.findByText("A kvíz eredménye mentődik.")).toBeTruthy();
  expect(await screen.findByText("quiz_result tábla + RLS.")).toBeTruthy();
  expect(await screen.findByText("Hiányzó RLS")).toBeTruthy();
  expect(await screen.findByText("go test ./...")).toBeTruthy();
  expect(await screen.findByText("Közvetlen emberi üzenet")).toBeTruthy();
  expect(await screen.findByText("sonnet")).toBeTruthy();

  fireEvent.click(
    screen.getByRole("button", { name: "Visszaküldés javításra" }),
  );
  fireEvent.change(screen.getByLabelText("Indoklás"), {
    target: { value: "Hiányzik a teszt" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Visszaküldés" }));
  await waitFor(() =>
    expect(
      calls.some((c) => c.method === "POST" && c.path === "/work/wi1/review"),
    ).toBe(true),
  );
});
