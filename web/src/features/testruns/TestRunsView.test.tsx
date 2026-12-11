// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { json, renderWithProviders, stubApi, type ApiCall } from "@/shared/testing";
import { TestRunsView } from "./components/TestRunsView";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const runNew = {
  id: "r-new",
  project_id: "p1",
  plan_id: "plan1",
  source: "guard",
  requested_by: "a1",
  runner_id: "a1",
  host_id: "h1",
  ref: "plan/p12",
  commit: "3f2a1c9b",
  level: "e2e",
  command: "npx playwright test",
  format: "playwright-json",
  status: "failed",
  exit_code: 1,
  url: "",
  total: 2,
  passed: 1,
  failed: 1,
  skipped: 0,
  flaky: 1,
  duration_ms: 4200,
  created_at: "2026-12-09T11:00:00Z",
};

const runPrev = {
  ...runNew,
  id: "r-prev",
  status: "passed",
  exit_code: 0,
  passed: 2,
  failed: 0,
  flaky: 0,
  duration_ms: 2000,
  created_at: "2026-12-09T10:00:00Z",
};

const runRunning = {
  ...runNew,
  id: "r-unit",
  level: "unit",
  status: "running",
  exit_code: undefined,
  total: 10,
  passed: 4,
  failed: 0,
  flaky: 0,
  duration_ms: 0,
  started_at: "2026-12-09T11:05:00Z",
  created_at: "2026-12-09T11:05:00Z",
};

function stubTests(runs = [runNew, runPrev, runRunning]): ApiCall[] {
  return stubApi(({ method, path }) => {
    if (path === "/auth/session") {
      return json({
        actor: { id: "u1", kind: "human", handle: "norbi", display_name: "Norbi", role: "owner", state: "active", created_at: "" },
        csrf_token: "x",
      });
    }
    if (path === "/actors") {
      return json({
        actors: [
          { id: "u1", kind: "human", handle: "norbi", display_name: "Norbi", role: "owner", state: "active", created_at: "" },
          { id: "a1", kind: "agent", handle: "tester-1", display_name: "Tester", role: "member", state: "active", created_at: "" },
        ],
      });
    }
    if (path === "/hosts") {
      return json({
        hosts: [{ id: "h1", name: "homelab", state: "approved", last_seen_at: new Date().toISOString(), report: {} }],
      });
    }
    if (path === "/projects/p1") {
      return json({
        id: "p1",
        name: "quiz-app",
        description: "",
        types: ["web"],
        commands: {},
        test_commands: [
          { level: "unit", command: "npm test", format: "jest-json" },
          { level: "e2e", command: "npx playwright test", format: "playwright-json" },
        ],
        channel_id: "c1",
        repos: [{ url: "http://gitea/quiz.git", default_branch: "main", provider: "gitea" }],
        created_by: "u1",
        created_at: "",
        updated_at: "",
      });
    }
    if (path === "/projects/p1/locations") {
      return json({ locations: [{ id: "loc1", host_id: "h1", path: "/srv/quiz", reported_at: "" }] });
    }
    if (path === "/test-runs" && method === "GET") {
      return json({ test_runs: runs });
    }
    if (path === "/test-runs/request" && method === "POST") {
      return json({ ...runRunning, id: "r-queued", status: "queued", source: "human" }, 201);
    }
    if (path === "/test-runs/r-new/cases") {
      return json({
        cases: [
          {
            id: "c1",
            run_id: "r-new",
            seq: 1,
            file: "quiz.spec.ts",
            name: "rejects score above 100",
            status: "failed",
            duration_ms: 500,
            message: "Expected 400, received 201",
            location: "quiz/result.service.ts:48",
            retried: false,
            attachments: [
              { name: "failure.png", content_type: "image/png", file_id: "f-img" },
              { name: "trace.zip", content_type: "application/zip", file_id: "f-trace" },
            ],
            created_at: "",
          },
          {
            id: "c2",
            run_id: "r-new",
            seq: 2,
            file: "quiz.spec.ts",
            name: "saves valid score",
            status: "passed",
            duration_ms: 500,
            message: "",
            location: "",
            retried: true,
            attachments: [],
            created_at: "",
          },
        ],
        flaky: [{ file: "quiz.spec.ts", name: "saves valid score" }],
      });
    }
    if (path === "/test-runs/r-prev/cases") {
      return json({
        cases: [
          {
            id: "cp1",
            run_id: "r-prev",
            seq: 1,
            file: "quiz.spec.ts",
            name: "rejects score above 100",
            status: "passed",
            duration_ms: 200,
            message: "",
            location: "",
            retried: false,
            attachments: [],
            created_at: "",
          },
        ],
        flaky: [],
      });
    }
    if (path === "/test-runs/r-unit/cases") {
      return json({ cases: [], flaky: [] });
    }
    return undefined;
  });
}

test("desktop TestRunsView shows level bars, failure detail with attachments, comparison badges, and requests rerun", async () => {
  const calls = stubTests();
  renderWithProviders(
    <Routes>
      <Route path="*" element={<TestRunsView projectId="p1" planId="plan1" channelId="c1" defaultRef="plan/p12" />} />
    </Routes>,
  );

  // Failure is expanded on top with comparison & flaky badges.
  expect(await screen.findByText("rejects score above 100")).toBeTruthy();
  expect(screen.getByText("Expected 400, received 201")).toBeTruthy();
  expect(screen.getByText("quiz/result.service.ts:48")).toBeTruthy();
  expect(screen.getAllByText("új bukás").length).toBeGreaterThan(0);
  expect(screen.getAllByText("instabil").length).toBeGreaterThan(0);
  expect(screen.getByAltText("failure.png")).toBeTruthy();
  expect(screen.getByText("Trace letöltése")).toBeTruthy();

  // Open Rerun dialog and submit POST /test-runs/request.
  fireEvent.click(screen.getByRole("button", { name: "Újrafuttatás" }));
  const dialog = await screen.findByRole("dialog");
  fireEvent.click(within(dialog).getByRole("button", { name: "Indítás" }));
  await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/test-runs/request")).toBe(true));
});

test("phone compact view shows failures only, opens detail sheet, and toggles Watch on running run", async () => {
  stubTests([runRunning, runNew]);
  renderWithProviders(
    <Routes>
      <Route path="*" element={<TestRunsView projectId="p1" compact />} />
    </Routes>,
  );

  // Active run is running -> Watch ("Figyelem") button visible and toggles to "Figyelve".
  const watchBtn = await screen.findByRole("button", { name: "Figyelem" });
  fireEvent.click(watchBtn);
  expect(screen.getByRole("button", { name: "Figyelve" })).toBeTruthy();

  // Click E2E bar to inspect its failure in mobile compact mode.
  fireEvent.click(screen.getByRole("button", { name: /E2E/i }));
  expect(await screen.findByText("Csak a bukottak (1)")).toBeTruthy();
  expect(screen.queryByText("saves valid score")).toBeNull();

  // Tap failure -> opens detail Sheet with message and screenshot.
  fireEvent.click(screen.getByRole("button", { name: /rejects score above 100/ }));
  const sheet = await screen.findByRole("dialog");
  expect(within(sheet).getByText("Expected 400, received 201")).toBeTruthy();
  expect(within(sheet).getByAltText("failure.png")).toBeTruthy();
});
