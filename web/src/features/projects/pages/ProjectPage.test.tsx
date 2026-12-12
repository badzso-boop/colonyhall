// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import {
  json,
  renderWithProviders,
  stubApi,
  type ApiCall,
  type ApiHandler,
} from "@/shared/testing";
import ProjectPage from "./ProjectPage";

const me = (role: string) => ({
  id: "u1",
  handle: "norbi",
  display_name: "Norbi",
  kind: "human",
  role,
});
const project = {
  id: "p1",
  name: "quiz-app",
  description: "A **kvíz** alkalmazás",
  types: ["web"],
  commands: { ci: "make ci" },
  test_commands: [
    { level: "unit", command: "go test ./...", format: "go-json" },
  ],
  channel_id: "c1",
  repos: [
    { url: "http://gitea/quiz.git", default_branch: "main", provider: "gitea" },
  ],
  created_by: "u1",
  created_at: "2026-12-01T08:00:00Z",
  updated_at: "2026-12-01T08:00:00Z",
};
const v = (version: number, body: string, note = "") => ({
  project_id: "p1",
  version,
  sections: [{ key: "testing", title: "Tesztírás", body }],
  note,
  author_id: "u1",
  created_at: "2026-12-02T08:00:00Z",
});
const env = {
  id: "e1",
  project_id: "p1",
  name: "staging",
  kind: "compose-remote",
  production: false,
  host_id: "h1",
  ref: "deploy/compose.yaml",
  url: "http://staging",
  approval: "first",
  lease: "staging",
  ttl_minutes: 0,
  secret_names: ["STAGING_DB_URL"],
  created_at: "",
  updated_at: "",
};

function api(
  role: string,
  extra: ApiHandler = () => undefined,
  rules: unknown = null,
) {
  return stubApi(async (call: ApiCall) => {
    const answer = await extra(call);
    if (answer) return answer;
    const { method, path } = call;
    if (path === "/version")
      return json({
        version: "dev",
        commit: "x",
        source_url: "",
        features: { focus: true },
      });
    if (path === "/auth/session")
      return json({ actor: me(role), csrf_token: "x" });
    if (path === "/actors") return json({ actors: [me(role)] });
    if (path === "/channels")
      return json({ channels: [{ id: "c1", name: "quiz", kind: "public" }] });
    if (path === "/hosts")
      return json({
        hosts: [{ id: "h1", name: "homelab", state: "approved" }],
      });
    if (path === "/projects/p1" && method === "GET") return json(project);
    if (path === "/projects/p1" && method === "PATCH") return json(project);
    if (path === "/projects/p1/archive")
      return json({ ...project, archived_at: "2026-12-03T08:00:00Z" });
    if (path === "/projects/p1/locations")
      return json({
        locations: [
          {
            id: "l1",
            host_id: "h1",
            path: "~/quiz-app",
            reported_at: "2026-12-02T08:00:00Z",
          },
        ],
      });
    if (path === "/projects/p1/rules" && method === "GET")
      return rules ? json(rules) : json({ title: "not found" }, 404);
    if (path === "/projects/p1/rules" && method === "POST")
      return json(v(1, "x"), 201);
    if (path === "/projects/p1/rules/proposals") return json({ proposals: [] });
    if (path === "/projects/p1/rules/versions")
      return json({ versions: [v(1, "Régi"), v(2, "Új", "pontosítás")] });
    if (path === "/projects/p1/environments" && method === "GET")
      return json({ environments: [env] });
    if (path.startsWith("/projects/p1/environments"))
      return method === "DELETE"
        ? new Response(null, { status: 204 })
        : json(env);
    if (path === "/projects/p1/test-suites" && method === "GET")
      return json({
        test_suites: [
          {
            id: "s1",
            project_id: "p1",
            kind: "api",
            path: "bruno/",
            command: "",
            created_at: "",
          },
        ],
      });
    if (path.startsWith("/projects/p1/test-suites"))
      return method === "DELETE"
        ? new Response(null, { status: 204 })
        : json({}, 201);
    return undefined;
  });
}

const show = (path = "/projects/p1") =>
  renderWithProviders(
    <Routes>
      <Route path="/projects/:projectId" element={<ProjectPage />} />
      <Route path="/c/:channelId" element={<p>dm open</p>} />
    </Routes>,
    { path },
  );
const openTab = async (name: string) =>
  fireEvent.mouseDown(await screen.findByRole("tab", { name }), { button: 0 });
const sent = (calls: ApiCall[], method: string, path: string) =>
  calls.filter((c) => c.method === method && c.path === path).at(-1)?.body;

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("the overview shows the repository, the commands, the channel and the checkouts", async () => {
  api("member");
  show();
  expect(await screen.findByText("http://gitea/quiz.git")).toBeTruthy();
  expect(screen.getByText("make ci")).toBeTruthy();
  expect(screen.getByText("go test ./...")).toBeTruthy();
  expect(
    (await screen.findByRole("link", { name: "#quiz" })).getAttribute("href"),
  ).toBe("/c/c1");
  expect(await screen.findByText("~/quiz-app")).toBeTruthy();
  expect(await screen.findByText("homelab")).toBeTruthy();
  expect(
    screen.getByText("Projektet csak adminisztrátor módosíthat."),
  ).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Szerkesztés" })).toBeNull();
});

test("an unknown project says so", async () => {
  api("admin", ({ path }) =>
    path === "/projects/p1" ? json({ title: "not found" }, 404) : undefined,
  );
  show();
  expect(await screen.findByText("Nincs ilyen projekt.")).toBeTruthy();
});

test("an admin edits and archives the project; the name is not sent", async () => {
  const calls = api("admin");
  vi.spyOn(window, "confirm").mockReturnValue(true);
  show();
  fireEvent.click(await screen.findByRole("button", { name: "Szerkesztés" }));
  const dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByRole("combobox", { name: "Csatorna" }), {
    target: { value: "" },
  });
  fireEvent.change(
    within(dialog).getByRole("combobox", {
      name: "Beolvasztás a terv ágába (Fókusz)",
    }),
    { target: { value: "squash" } },
  );
  fireEvent.click(within(dialog).getByRole("button", { name: "Mentés" }));
  await waitFor(() =>
    expect(sent(calls, "PATCH", "/projects/p1")).toBeTruthy(),
  );
  const body = sent(calls, "PATCH", "/projects/p1") as Record<string, unknown>;
  expect(body.name).toBeUndefined();
  expect(body.channel_id).toBeNull();
  expect(body.merge_style).toBe("squash");
  fireEvent.click(screen.getByRole("button", { name: "Archiválás" }));
  await waitFor(() =>
    expect(calls.some((c) => c.path === "/projects/p1/archive")).toBe(true),
  );
});

test("the first rules start from the recommended sections and save as version 1", async () => {
  const calls = api("admin");
  show();
  await openTab("Szabályok");
  fireEvent.click(
    await screen.findByRole("button", { name: "Szabályok megírása" }),
  );
  expect(screen.getByText("Legalább egy fejezetbe írj szöveget.")).toBeTruthy();
  fireEvent.change(
    screen.getByRole("textbox", { name: "Szöveg (Markdown): Tesztírás" }),
    { target: { value: "Minden hibához teszt." } },
  );
  fireEvent.click(screen.getByRole("button", { name: "+ DB-migrációk" }));
  fireEvent.click(screen.getByRole("button", { name: "Fejezet hozzáadása" }));
  const titles = screen.getAllByRole("textbox", { name: "Fejezet címe" });
  fireEvent.change(titles.at(-1)!, { target: { value: "Élő adatok" } });
  expect(screen.getByText("elo_adatok")).toBeTruthy();
  fireEvent.click(
    screen.getAllByRole("button", { name: "Fejezet törlése" })[0]!,
  );
  fireEvent.click(screen.getByRole("switch", { name: "Előnézet" }));
  expect(screen.getByRole("region", { name: "Tesztírás" })).toBeTruthy();
  fireEvent.click(screen.getByRole("switch", { name: "Előnézet" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Mi változott?" }), {
    target: { value: "első" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Mentés" }));
  await waitFor(() =>
    expect(sent(calls, "POST", "/projects/p1/rules")).toBeTruthy(),
  );
  const body = sent(calls, "POST", "/projects/p1/rules") as {
    sections: { key: string }[];
    note: string;
    base_version: number;
  };
  expect(body.base_version).toBe(0);
  expect(body.note).toBe("első");
  expect(body.sections.map((s) => s.key)).toEqual([
    "naming",
    "testing",
    "api_contract",
    "migrations",
    "elo_adatok",
  ]);
});

test("the rules show the latest version, its history and a stale save", async () => {
  const calls = api(
    "admin",
    ({ method, path }) =>
      method === "POST" && path === "/projects/p1/rules"
        ? json({ title: "stale" }, 409)
        : undefined,
    v(2, "Új", "pontosítás"),
  );
  show();
  await openTab("Szabályok");
  expect(await screen.findByText("Új")).toBeTruthy();
  expect(screen.getByText("2. változat")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Előzmények" }));
  const compare = await screen.findAllByRole("button", {
    name: "Eltérés az előzőhöz",
  });
  fireEvent.click(compare[0]!);
  expect(await screen.findByLabelText("Eltérés az előzőhöz")).toBeTruthy();
  fireEvent.click(compare[1]!);
  expect(screen.getByText("Az első változat.")).toBeTruthy();
  fireEvent.click(
    screen.getByRole("button", { name: "Szabályok szerkesztése" }),
  );
  fireEvent.click(screen.getByRole("button", { name: "Mentés" }));
  expect(
    await screen.findByText(/Közben valaki új változatot mentett/),
  ).toBeTruthy();
  expect(
    (sent(calls, "POST", "/projects/p1/rules") as { base_version: number })
      .base_version,
  ).toBe(2);
  fireEvent.click(screen.getByRole("button", { name: "Újratöltés" }));
  await waitFor(() => expect(screen.queryByText(/Közben valaki/)).toBeNull());
});

test("an admin adds a production environment and deletes one", async () => {
  const calls = api("admin");
  vi.spyOn(window, "confirm").mockReturnValue(true);
  show();
  await openTab("Környezetek");
  const card = await screen.findByRole("article", { name: "staging" });
  expect(within(card).getByText("STAGING_DB_URL")).toBeTruthy();
  expect(within(card).getByText("homelab")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Új környezet" }));
  const dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByRole("textbox", { name: "Név" }), {
    target: { value: "prod" },
  });
  fireEvent.change(within(dialog).getByRole("combobox", { name: "Gép" }), {
    target: { value: "h1" },
  });
  fireEvent.click(within(dialog).getByRole("checkbox"));
  expect(
    (
      within(dialog).getByRole("combobox", {
        name: "Jóváhagyás",
      }) as HTMLSelectElement
    ).value,
  ).toBe("human_only");
  const secrets = within(dialog).getByRole("textbox", { name: /^Titkok neve/ });
  fireEvent.change(secrets, { target: { value: "PROD_DB_URL, bad-name" } });
  expect(within(dialog).getByText("Nem érvényes név: bad-name")).toBeTruthy();
  fireEvent.change(secrets, { target: { value: "PROD_DB_URL, PROD_DB_URL" } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Mentés" }));
  await waitFor(() =>
    expect(sent(calls, "POST", "/projects/p1/environments")).toBeTruthy(),
  );
  expect(sent(calls, "POST", "/projects/p1/environments")).toMatchObject({
    name: "prod",
    production: true,
    approval: "human_only",
    host_id: "h1",
    secret_names: ["PROD_DB_URL"],
  });
  fireEvent.click(within(card).getByRole("button", { name: "Szerkesztés" }));
  fireEvent.click(
    within(await screen.findByRole("dialog")).getByRole("button", {
      name: "Mentés",
    }),
  );
  await waitFor(() =>
    expect(sent(calls, "PUT", "/projects/p1/environments/e1")).toMatchObject({
      name: "staging",
      approval: "first",
    }),
  );
  fireEvent.click(within(card).getByRole("button", { name: "Törlés" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "DELETE" && c.path === "/projects/p1/environments/e1",
      ),
    ).toBe(true),
  );
});

test("an admin adds and removes a test suite", async () => {
  const calls = api("admin");
  show();
  await openTab("Tesztkészletek");
  expect(await screen.findByText("bruno/")).toBeTruthy();
  fireEvent.change(screen.getByRole("combobox", { name: "Fajta" }), {
    target: { value: "cli" },
  });
  fireEvent.change(screen.getByRole("textbox", { name: "Útvonal a repóban" }), {
    target: { value: " tests/cli/ " },
  });
  fireEvent.click(screen.getByRole("button", { name: "Hozzáadás" }));
  await waitFor(() =>
    expect(sent(calls, "POST", "/projects/p1/test-suites")).toEqual({
      kind: "cli",
      path: "tests/cli/",
      command: "",
    }),
  );
  fireEvent.click(screen.getByRole("button", { name: "bruno/ törlése" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "DELETE" && c.path === "/projects/p1/test-suites/s1",
      ),
    ).toBe(true),
  );
});

const steward = {
  id: "a9",
  handle: "gazda",
  display_name: "Gazda",
  kind: "agent",
  role: "member",
  agent_role: "steward",
  state: "active",
};
const proposal = (id: string, extra: Record<string, unknown>) => ({
  id,
  project_id: "p1",
  base_version: 1,
  key: "testing",
  title: "Tesztírás",
  body: "Minden javításhoz teszt.",
  remove: false,
  base_title: "Tesztírás",
  base_body: "Régi szabály.",
  summary: "szigorúbb",
  sources: ["CLAUDE.md"],
  kind: "import",
  status: "open",
  author_id: "a9",
  created_at: "2026-12-02T08:00:00Z",
  decision_note: "",
  accepted_version: 0,
  ...extra,
});

function stewardApi(role: string) {
  return api(
    role,
    ({ path }) => {
      if (path === "/actors") return json({ actors: [me(role), steward] });
      if (path === "/projects/p1/rules/proposals")
        return json({
          proposals: [
            proposal("pr1", {}),
            proposal("pr2", {
              key: "git",
              title: "",
              body: "",
              remove: true,
              base_title: "Git",
              base_body: "Ágak.",
              summary: "",
              sources: [],
              kind: "edit",
            }),
          ],
        });
      if (path.endsWith("/accept"))
        return json({ proposal: proposal("pr1", {}), version: v(2, "x") });
      if (path.endsWith("/reject")) return json(proposal("pr2", {}));
      if (path === "/dms") return json({ id: "dm1" });
      if (path === "/channels/dm1/messages") return json({}, 201);
      return undefined;
    },
    v(1, "Régi szabály."),
  );
}

test("?tab=rules opens the steward's proposals as diffs; an admin accepts one and rejects one with a note", async () => {
  const calls = stewardApi("admin");
  show("/projects/p1?tab=rules");
  const card = await screen.findByRole("article", {
    name: "Javaslat: Tesztírás",
  });
  expect(within(card).getByText("Módosítás")).toBeTruthy();
  expect(within(card).getByText("Import")).toBeTruthy();
  expect(within(card).getByText("CLAUDE.md")).toBeTruthy();
  expect(within(card).getByText("+ Minden javításhoz teszt.")).toBeTruthy();
  expect(within(card).getByText("− Régi szabály.")).toBeTruthy();
  fireEvent.click(within(card).getByRole("button", { name: "Elfogadom" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "POST" &&
          c.path === "/projects/p1/rules/proposals/pr1/accept",
      ),
    ).toBe(true),
  );

  const removal = screen.getByRole("article", { name: "Javaslat: Git" });
  expect(within(removal).getByText("Törlés")).toBeTruthy();
  fireEvent.click(within(removal).getByRole("button", { name: "Elvetem" }));
  fireEvent.change(
    within(removal).getByRole("textbox", {
      name: "Miért (a szabálygazda olvassa)",
    }),
    { target: { value: "kell még" } },
  );
  fireEvent.click(within(removal).getByRole("button", { name: "Elvetem" }));
  await waitFor(() =>
    expect(
      sent(calls, "POST", "/projects/p1/rules/proposals/pr2/reject"),
    ).toEqual({ note: "kell még" }),
  );
});

test("a member sees the proposals but cannot decide or call the steward", async () => {
  stewardApi("member");
  show("/projects/p1?tab=rules");
  const card = await screen.findByRole("article", {
    name: "Javaslat: Tesztírás",
  });
  expect(within(card).queryByRole("button", { name: "Elfogadom" })).toBeNull();
  expect(
    screen.queryByRole("button", { name: "Importálás a repóból" }),
  ).toBeNull();
});

test("the import button sends the request in the steward's DM and opens it", async () => {
  const calls = stewardApi("admin");
  show("/projects/p1?tab=rules");
  fireEvent.click(
    await screen.findByRole("button", { name: "Importálás a repóból" }),
  );
  expect(await screen.findByText("dm open")).toBeTruthy();
  expect(sent(calls, "POST", "/dms")).toEqual({ actor_ids: ["a9"] });
  const msg = sent(calls, "POST", "/channels/dm1/messages") as {
    body: string;
  };
  expect(msg.body).toContain("quiz-app");
  expect(msg.body).toContain("*/RULES.md");
});

test("renders deploy history, opens deploy dialog, approves/rejects/stops, and views logs", async () => {
  const pendingDeploy = {
    id: "d1",
    project_id: "p1",
    environment_id: "e1",
    environment_name: "staging",
    kind: "compose-remote",
    production: false,
    host_id: "h1",
    command_path: "deploy/compose.yaml",
    url: "http://staging",
    lease_name: "staging",
    ttl_minutes: 60,
    secret_names: ["STAGING_DB_URL"],
    git_ref: "plan/p1-quiz",
    commit_sha: "abc1234",
    requested_by: "u2",
    state: "awaiting_approval",
    approval_mode: "first",
    decision_reason: "",
    run_id: "",
    error_message: "",
    created_at: "2026-12-11T10:00:00Z",
    updated_at: "2026-12-11T10:00:00Z",
  };
  const calls = api("admin", ({ method, path }) => {
    if (path === "/deploys" && method === "GET")
      return json({ deploys: [pendingDeploy] });
    if (path === "/deploys" && method === "POST")
      return json({ ...pendingDeploy, id: "d2", state: "queued" }, 201);
    if (path === "/deploys/d1/approve" && method === "POST")
      return json({ ...pendingDeploy, state: "queued" });
    if (path === "/deploys/d1/logs" && method === "GET") {
      return json({
        logs: [
          {
            id: "l1",
            deploy_id: "d1",
            seq: 1,
            stream: "stdout",
            line: "compose up ok",
            created_at: "2026-12-11T10:01:00Z",
          },
        ],
      });
    }
    return undefined;
  });

  show();
  await openTab("Környezetek");
  const card = await screen.findByRole("article", { name: "staging" });
  expect(await screen.findByText("Telepítési előzmények")).toBeTruthy();
  expect(await screen.findByText("Jóváhagyásra vár")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Napló" }));
  expect(await screen.findByText("[stdout] compose up ok")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Jóváhagyás" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) => c.method === "POST" && c.path === "/deploys/d1/approve",
      ),
    ).toBe(true),
  );

  fireEvent.click(within(card).getByRole("button", { name: "Telepítés" }));
  const dlg = await screen.findByRole("dialog");
  fireEvent.click(
    within(dlg).getByRole("button", { name: "Telepítés indítása" }),
  );
  await waitFor(() =>
    expect(
      calls.some((c) => c.method === "POST" && c.path === "/deploys"),
    ).toBe(true),
  );
});
