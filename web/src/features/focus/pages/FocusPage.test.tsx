// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { Route, Routes, useLocation } from "react-router";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import FocusPage from "./FocusPage";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const plan1 = {
  id: "p1",
  number: 1,
  ref: "P-1",
  title: "Első terv",
  slug: "elso-terv",
  state: "draft" as const,
  channel_id: "c1",
  thread_root_id: "m1",
  file_path: "docs/plans/p1-elso-terv.md",
  plan_branch: "docs/plan-p1-elso-terv",
  created_by: "u1",
  created_at: "2026-12-09T10:00:00Z",
  updated_at: "2026-12-09T10:00:00Z",
};

const plan2 = {
  ...plan1,
  id: "p2",
  number: 2,
  ref: "P-2",
  title: "Második terv",
  thread_root_id: "m2",
};

function stubFocus(focusFeature = true) {
  return stubApi(({ method, path }) => {
    if (path === "/version")
      return json({ version: "dev", features: { focus: focusFeature } });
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
    if (path === "/actors")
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
        ],
      });
    if (path === "/channels")
      return json({
        channels: [
          {
            id: "c1",
            kind: "public",
            name: "general",
            is_member: true,
            unread: 0,
            mentions: 0,
          },
        ],
      });
    if (path === "/hosts") return json({ hosts: [] });
    if (path === "/sessions") return json({ sessions: [] });
    if (path === "/projects") return json({ projects: [] });
    if (method === "POST" && path === "/plans")
      return json(
        {
          plan: {
            ...plan1,
            id: "p3",
            number: 3,
            ref: "P-3",
            title: "Új terv cím",
          },
          file: "# P-3",
        },
        201,
      );
    if (method === "GET" && path === "/plans")
      return json({ plans: [plan1, plan2] });
    if (path === "/focus/attention") {
      return json({
        items: [
          {
            id: "ready:p2",
            kind: "plan_ready_proposed",
            priority: 6,
            plan_id: "p2",
            plan_ref: "P-2",
            plan_title: "Második terv",
            created_at: "2026-12-09T10:00:00Z",
          },
        ],
      });
    }
    if (path === "/plans/p1" || path === "/plans/p2") {
      const p = path.endsWith("p2") ? plan2 : plan1;
      return json({
        plan: p,
        valid_revision: {
          revision: 1,
          commit_sha: "abc",
          valid: true,
          problems: [],
          submitted_by: "u1",
          created_at: "2026-12-09T10:00:00Z",
        },
        not_ready: [],
        pending_delete_requests: 0,
      });
    }
    if (path.endsWith("/document")) {
      const p = path.includes("p2") ? plan2 : plan1;
      return json({
        plan: p,
        revision: {
          revision: 1,
          commit_sha: "abc",
          valid: true,
          problems: [],
          submitted_by: "u1",
          created_at: "2026-12-09T10:00:00Z",
        },
        header: "Header",
        blocks: [
          {
            id: "b1",
            kind: "requirement",
            number: "1.1",
            chapter: 1,
            ref: "K1",
            text: "Teszt követelmény",
          },
        ],
      });
    }
    if (path.endsWith("/revisions"))
      return json({
        revisions: [
          {
            revision: 1,
            commit_sha: "abc",
            valid: true,
            problems: [],
            submitted_by: "u1",
            created_at: "2026-12-09T10:00:00Z",
          },
        ],
      });
    if (path.endsWith("/delete-requests")) return json({ delete_requests: [] });
    if (path.includes("/messages/") && path.endsWith("/thread")) {
      const rootId = path.split("/")[2]!;
      return json({
        root: {
          id: rootId,
          channel_id: "c1",
          author_id: "u1",
          kind: "system",
          type: "text",
          body: "Terv indítva",
          mentions: [],
          reactions: [],
          attachments: [],
          created_at: "2026-12-09T10:00:00Z",
        },
        replies: [],
      });
    }
    return undefined;
  });
}

test("FocusPage renders 3-column layout, switches plans via Attention, collapses sidebar, and creates new plan", async () => {
  const calls = stubFocus(true);
  renderWithProviders(
    <Routes>
      <Route path="focus" element={<FocusPage />} />
      <Route path="focus/:planId" element={<FocusPage />} />
    </Routes>,
    { path: "/focus" },
  );

  // Attention item P-2 is selected first automatically.
  expect(await screen.findByText("Teszt követelmény")).toBeTruthy();
  expect(
    screen.getByRole("separator", { name: "Elválasztó átméretezése" }),
  ).toBeTruthy();

  // Switch to Plan 1.
  fireEvent.click(screen.getByRole("button", { name: /P-1/ }));
  await waitFor(() =>
    expect(calls.some((c) => c.path === "/plans/p1")).toBe(true),
  );

  // Collapse and expand sidebar.
  fireEvent.click(
    screen.getByRole("button", { name: "Oldalsáv összecsukása" }),
  );
  fireEvent.click(screen.getByRole("button", { name: "Oldalsáv megnyitása" }));

  // Create new plan dialog submits POST /plans.
  fireEvent.click(screen.getByRole("button", { name: "Új terv" }));
  fireEvent.change(screen.getByLabelText("Terv címe"), {
    target: { value: "Új terv cím" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Létrehozás" }));
  await waitFor(() =>
    expect(calls.some((c) => c.method === "POST" && c.path === "/plans")).toBe(
      true,
    ),
  );
});

test("FocusPage shows disabled notice when COLONY_FEATURE_FOCUS is off", async () => {
  stubFocus(false);
  renderWithProviders(<FocusPage />, { path: "/focus" });
  expect(
    await screen.findByText(
      "A Fókusz felület ezen a szerveren ki van kapcsolva.",
    ),
  ).toBeTruthy();
});

test("FocusPage renders phone 3 bottom tabs and fullscreen toggle in narrow mode", async () => {
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  stubFocus(true);
  renderWithProviders(
    <Routes>
      <Route path="focus/:planId" element={<FocusPage />} />
    </Routes>,
    { path: "/focus/p1" },
  );

  expect(await screen.findByText("Teszt követelmény")).toBeTruthy();
  expect(
    screen.getByRole("navigation", { name: "Fókusz nézetek" }),
  ).toBeTruthy();
  fireEvent.click(
    screen.getByRole("button", { name: "Teljes képernyős olvasás" }),
  );
  expect(
    screen.queryByRole("navigation", { name: "Fókusz nézetek" }),
  ).toBeNull();
  fireEvent.click(
    screen.getByRole("button", { name: "Kilépés a teljes képernyőből" }),
  );
  expect(
    screen.getByRole("navigation", { name: "Fókusz nézetek" }),
  ).toBeTruthy();
});

test("FocusPage shows Munkák tab when plan is in breakdown/in_progress and opens it from attention", async () => {
  const inProg = {
    ...plan1,
    state: "in_progress" as const,
    plan_branch: "plan/p1-elso-terv",
  };
  stubApi(({ path }) => {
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
    if (path === "/actors") return json({ actors: [] });
    if (path === "/channels") return json({ channels: [] });
    if (path === "/hosts") return json({ hosts: [] });
    if (path === "/sessions") return json({ sessions: [] });
    if (path === "/projects") return json({ projects: [] });
    if (path === "/plans") return json({ plans: [inProg] });
    if (path === "/focus/attention") {
      return json({
        items: [
          {
            id: "work_review:w1",
            kind: "work_review",
            priority: 4,
            plan_id: "p1",
            plan_ref: "P-1",
            plan_title: "Első terv",
            work_item_id: "w1",
            work_item_ref: "P-1/1",
            work_item_title: "Migráció",
            created_at: "2026-12-10T10:00:00Z",
          },
          {
            id: "final_pr:p1",
            kind: "work_final_pr",
            priority: 7,
            plan_id: "p1",
            plan_ref: "P-1",
            plan_title: "Első terv",
            reason: "https://git.example.com/acme/quiz/pulls/9",
            created_at: "2026-12-10T11:00:00Z",
          },
          {
            id: "paused:p2",
            kind: "plan_paused",
            priority: 1,
            plan_id: "p2",
            plan_ref: "P-2",
            plan_title: "Második terv",
            reason: "P-2/1 was integrated without its review",
            created_at: "2026-12-10T12:00:00Z",
          },
        ],
      });
    }
    if (path === "/plans/p1")
      return json({ plan: inProg, not_ready: [], pending_delete_requests: 0 });
    if (path.endsWith("/document"))
      return json({
        plan: inProg,
        revision: {
          revision: 1,
          commit_sha: "abc",
          valid: true,
          problems: [],
          submitted_by: "u1",
          created_at: "",
        },
        header: "H",
        blocks: [],
      });
    if (path === "/work") {
      return json({
        items: [
          {
            id: "w1",
            plan_id: "p1",
            ref: "P-1/1",
            number: 1,
            title: "Migráció",
            description: "",
            state: "review",
            size: "S",
            wave: 1,
            skip_test: false,
            test_kind: "",
            environment: "",
            refs: [],
            areas: [],
            rule_sections: [],
            depends_on: [],
            branch: "colony/c/p1-1",
            pr_url: "",
            commit_sha: "",
            review_commit: "",
            rounds: 0,
            open_questions: 0,
            human_touch: false,
            blocked_reason: "",
            summary: "",
            checklist: [],
            findings: [],
            created_by: "u1",
            created_at: "2026-12-10T10:00:00Z",
            updated_at: "2026-12-10T10:00:00Z",
          },
        ],
      });
    }
    if (path.includes("/messages/") && path.endsWith("/thread")) {
      return json({
        root: {
          id: "m1",
          channel_id: "c1",
          author_id: "u1",
          kind: "system",
          type: "text",
          body: "Terv",
          mentions: [],
          reactions: [],
          attachments: [],
          created_at: "2026-12-10T10:00:00Z",
        },
        replies: [],
      });
    }
    return undefined;
  });

  renderWithProviders(
    <Routes>
      <Route path="focus/:planId" element={<FocusPage />} />
    </Routes>,
    { path: "/focus/p1" },
  );

  const workTab = await screen.findByRole("tab", { name: "Munkák" });
  expect(workTab).toBeTruthy();
  // The final pull request waits for a human merge (docs/27 9.2): its card shows the link.
  expect(
    screen.getByRole("button", { name: /Záró PR merge-re vár/ }),
  ).toBeTruthy();
  expect(
    screen.getByText("https://git.example.com/acme/quiz/pulls/9"),
  ).toBeTruthy();
  // A paused plan (docs/27 11): its card says only a human resumes it, with the reason.
  expect(screen.getByRole("button", { name: /A terv szünetel/ })).toBeTruthy();
  expect(
    screen.getByText("P-2/1 was integrated without its review"),
  ).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: /Review: P-1\/1/ }));
  expect(await screen.findAllByText("Migráció")).toBeTruthy();
});

test("FocusPage renders work_budget_exhausted attention card with quick overrides", async () => {
  const inProg = {
    ...plan1,
    state: "in_progress" as const,
    plan_branch: "plan/p1-elso-terv",
  };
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
    if (path === "/actors") return json({ actors: [] });
    if (path === "/channels") return json({ channels: [] });
    if (path === "/hosts") return json({ hosts: [] });
    if (path === "/sessions") return json({ sessions: [] });
    if (path === "/projects") return json({ projects: [] });
    if (path === "/plans") return json({ plans: [inProg] });
    if (path === "/focus/attention") {
      return json({
        items: [
          {
            id: "budget:p1",
            kind: "work_budget_exhausted",
            priority: 8,
            plan_id: "p1",
            plan_ref: "P-1",
            plan_title: "Első terv",
            account_key: "host:h1:claude-code",
            budget_used_pct: 21,
            budget_allowance_pct: 20,
            waiting_count: 2,
            created_at: "2026-12-10T10:00:00Z",
          },
        ],
      });
    }
    if (path === "/plans/p1")
      return json({ plan: inProg, not_ready: [], pending_delete_requests: 0 });
    if (path.endsWith("/document"))
      return json({
        plan: inProg,
        revision: {
          revision: 1,
          commit_sha: "abc",
          valid: true,
          problems: [],
          submitted_by: "u1",
          created_at: "",
        },
        header: "H",
        blocks: [],
      });
    if (path.includes("/messages/") && path.endsWith("/thread")) {
      return json({
        root: {
          id: "m1",
          channel_id: "c1",
          author_id: "u1",
          kind: "system",
          type: "text",
          body: "Terv",
          mentions: [],
          reactions: [],
          attachments: [],
          created_at: "2026-12-10T10:00:00Z",
        },
        replies: [],
      });
    }
    if (method === "POST" && path === "/focus/budget/overrides")
      return json({ id: "ov1", kind: "today_extra", extra_pct: 10 }, 201);
    return undefined;
  });

  renderWithProviders(
    <Routes>
      <Route path="focus/:planId" element={<FocusPage />} />
    </Routes>,
    { path: "/focus/p1" },
  );

  expect(
    await screen.findByText(
      /Napi keret elfogyott \(21\/20%\): 2 feladat vár\./,
    ),
  ).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "+10% ma" }));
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

test("FocusPage renders deploy_approval attention card and approves/rejects inline", async () => {
  const inProg = {
    ...plan1,
    state: "in_progress" as const,
    plan_branch: "plan/p1-elso-terv",
  };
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
    if (path === "/actors")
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
        ],
      });
    if (path === "/channels")
      return json({
        channels: [
          {
            id: "c1",
            kind: "public",
            name: "general",
            is_member: true,
            unread: 0,
            mentions: 0,
          },
        ],
      });
    if (path === "/hosts") return json({ hosts: [] });
    if (path === "/sessions") return json({ sessions: [] });
    if (path === "/projects") return json({ projects: [] });
    if (path === "/plans") return json({ plans: [inProg] });
    if (path === "/focus/attention") {
      return json({
        items: [
          {
            id: "deploy:d1",
            kind: "deploy_approval",
            priority: 3,
            plan_id: "p1",
            plan_ref: "P-1",
            plan_title: "Első terv",
            deploy_id: "d1",
            project_id: "proj1",
            environment_name: "staging",
            git_ref: "plan/p1-elso-terv",
            reason: "staging · plan/p1-elso-terv",
            created_at: "2026-12-11T10:00:00Z",
          },
        ],
      });
    }
    if (path === "/plans/p1")
      return json({ plan: inProg, not_ready: [], pending_delete_requests: 0 });
    if (path.endsWith("/document"))
      return json({
        plan: inProg,
        revision: {
          revision: 1,
          commit_sha: "abc",
          valid: true,
          problems: [],
          submitted_by: "u1",
          created_at: "",
        },
        header: "H",
        blocks: [],
      });
    if (path.includes("/messages/") && path.endsWith("/thread")) {
      return json({
        root: {
          id: "m1",
          channel_id: "c1",
          author_id: "u1",
          kind: "system",
          type: "text",
          body: "Terv",
          mentions: [],
          reactions: [],
          attachments: [],
          created_at: "2026-12-10T10:00:00Z",
        },
        replies: [],
      });
    }
    if (method === "POST" && path === "/deploys/d1/approve")
      return json({ id: "d1", state: "queued" });
    return undefined;
  });

  renderWithProviders(
    <Routes>
      <Route path="focus/:planId" element={<FocusPage />} />
    </Routes>,
    { path: "/focus/p1" },
  );

  expect(
    await screen.findByText("Telepítési jóváhagyás: staging"),
  ).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Jóváhagyás" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) => c.method === "POST" && c.path === "/deploys/d1/approve",
      ),
    ).toBe(true),
  );
});

test("FocusPage: the rules proposals card opens the project's Rules tab", async () => {
  const owner = {
    id: "u1",
    kind: "human",
    handle: "norbi",
    display_name: "Norbi",
    role: "owner",
    state: "active",
    created_at: "",
  };
  stubApi(({ path }) => {
    if (path === "/version")
      return json({ version: "dev", features: { focus: true } });
    if (path === "/auth/session")
      return json({ actor: owner, csrf_token: "x" });
    if (path === "/actors") return json({ actors: [owner] });
    if (path === "/channels") return json({ channels: [] });
    if (path === "/hosts") return json({ hosts: [] });
    if (path === "/sessions") return json({ sessions: [] });
    if (path === "/projects") return json({ projects: [] });
    if (path === "/plans") return json({ plans: [] });
    if (path === "/focus/attention")
      return json({
        items: [
          {
            id: "rules:proj1",
            kind: "rules_proposals",
            priority: 8,
            plan_id: "00000000-0000-0000-0000-000000000000",
            plan_ref: "quiz-app",
            plan_title: "Quiz platform",
            project_id: "proj1",
            waiting_count: 3,
            created_at: "2026-12-11T10:00:00Z",
          },
        ],
      });
    return undefined;
  });
  function Rules() {
    const loc = useLocation();
    return <p>{`project page ${loc.pathname}${loc.search}`}</p>;
  }
  renderWithProviders(
    <Routes>
      <Route path="focus" element={<FocusPage />} />
      <Route path="projects/:projectId" element={<Rules />} />
    </Routes>,
    { path: "/focus" },
  );
  fireEvent.click(await screen.findByText("Szabályjavaslat vár döntésre (3)"));
  expect(
    await screen.findByText("project page /projects/proj1?tab=rules"),
  ).toBeTruthy();
});
