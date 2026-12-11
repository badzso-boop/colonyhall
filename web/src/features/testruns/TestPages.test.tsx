// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { screen } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import PlanTestsPage from "./pages/PlanTestsPage";
import ProjectTestsPage from "./pages/ProjectTestsPage";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const plan = {
  id: "11111111-1111-1111-1111-111111111111",
  number: 12,
  ref: "P-12",
  title: "Kvíz eredmények",
  slug: "kviz-eredmenyek",
  state: "ready",
  project_id: "22222222-2222-2222-2222-222222222222",
  channel_id: "c1",
  thread_root_id: "m1",
  file_path: "docs/plans/p12.md",
  plan_branch: "plan/p12",
  created_by: "u1",
  created_at: "",
  updated_at: "",
};

const project = {
  id: "22222222-2222-2222-2222-222222222222",
  name: "quiz-app",
  description: "",
  types: ["web"],
  commands: {},
  test_commands: [],
  channel_id: "c1",
  repos: [{ url: "http://gitea/quiz.git", default_branch: "main", provider: "gitea" }],
  created_by: "u1",
  created_at: "",
  updated_at: "",
};

function stubPages(focusFeature = true) {
  return stubApi(({ path }) => {
    if (path === "/version") return json({ version: "dev", features: { focus: focusFeature } });
    if (path === "/auth/session") {
      return json({
        actor: { id: "u1", kind: "human", handle: "norbi", display_name: "Norbi", role: "owner", state: "active", created_at: "" },
        csrf_token: "x",
      });
    }
    if (path === "/actors") return json({ actors: [] });
    if (path === "/hosts") return json({ hosts: [] });
    if (path === "/plans") return json({ plans: [plan] });
    if (path === `/plans/${plan.id}`) return json({ plan, not_ready: [], pending_delete_requests: 0 });
    if (path === "/projects") return json({ projects: [project] });
    if (path === `/projects/${project.id}`) return json(project);
    if (path === "/test-runs") return json({ test_runs: [] });
    return undefined;
  });
}

test("PlanTestsPage resolves P-NN ref and renders standalone plan test view", async () => {
  stubPages(true);
  renderWithProviders(
    <Routes>
      <Route path="/focus/plans/:planId/tests" element={<PlanTestsPage />} />
    </Routes>,
    { path: "/focus/plans/P-12/tests" },
  );
  expect(await screen.findByText("P-12 · Kvíz eredmények")).toBeTruthy();
  expect((await screen.findAllByText("Még nincs rögzített tesztfutás.")).length).toBeGreaterThan(0);
});

test("ProjectTestsPage resolves project name and hides when focus switch is off", async () => {
  stubPages(true);
  renderWithProviders(
    <Routes>
      <Route path="/projects/:projectId/tests" element={<ProjectTestsPage />} />
    </Routes>,
    { path: "/projects/quiz-app/tests" },
  );
  expect(await screen.findByText("quiz-app · Projekt tesztek")).toBeTruthy();

  stubPages(false);
  renderWithProviders(
    <Routes>
      <Route path="/projects/:projectId/tests" element={<ProjectTestsPage />} />
    </Routes>,
    { path: "/projects/quiz-app/tests" },
  );
  expect(await screen.findByText("A Fókusz nincs bekapcsolva ezen a szerveren.")).toBeTruthy();
});
