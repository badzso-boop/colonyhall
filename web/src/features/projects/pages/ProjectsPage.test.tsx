// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import {
  json,
  renderWithProviders,
  stubApi,
  type ApiCall,
} from "@/shared/testing";
import ProjectsPage from "./ProjectsPage";

const me = (role: string) => ({
  id: "u1",
  handle: "norbi",
  display_name: "Norbi",
  kind: "human",
  role,
});
const version = (focus: boolean) => ({
  version: "dev",
  commit: "x",
  source_url: "",
  features: { focus },
});
const project = {
  id: "p1",
  name: "quiz-app",
  description: "A kvíz",
  types: ["web", "api"],
  commands: {},
  test_commands: [],
  repos: [],
  created_by: "u1",
  created_at: "2026-12-01T08:00:00Z",
  updated_at: "2026-12-01T08:00:00Z",
};

function api(role: string, focus = true) {
  return stubApi(({ method, path }: ApiCall) => {
    if (path === "/version") return json(version(focus));
    if (path === "/auth/session")
      return json({ actor: me(role), csrf_token: "x" });
    if (path === "/channels")
      return json({ channels: [{ id: "c1", name: "quiz", kind: "public" }] });
    if (method === "GET" && path === "/projects")
      return json({ projects: [project] });
    if (method === "POST" && path === "/projects")
      return json({ ...project, id: "p2", name: "new-app" }, 201);
    return undefined;
  });
}

afterEach(() => vi.unstubAllGlobals());

test("the switch off shows a notice instead of the list", async () => {
  api("admin", false);
  renderWithProviders(<ProjectsPage />);
  expect(await screen.findByText(/COLONY_FEATURE_FOCUS/)).toBeTruthy();
});

test("a member sees the projects but cannot create one", async () => {
  const calls = api("member");
  renderWithProviders(<ProjectsPage />);
  expect(await screen.findByText("quiz-app")).toBeTruthy();
  expect(
    screen.getByRole("link", { name: /quiz-app/ }).getAttribute("href"),
  ).toBe("/projects/p1");
  expect(screen.queryByRole("button", { name: "Új projekt" })).toBeNull();
  fireEvent.click(screen.getByRole("switch"));
  await waitFor(() =>
    expect(
      calls.some(
        (c) => c.path === "/projects" && c.query.get("archived") === "true",
      ),
    ).toBe(true),
  );
});

test("an admin creates a project with a repository, a command and a test command", async () => {
  const calls = api("admin");
  renderWithProviders(<ProjectsPage />);
  fireEvent.click(await screen.findByRole("button", { name: "Új projekt" }));
  const dialog = await screen.findByRole("dialog");
  const name = within(dialog).getByRole("textbox", { name: /Név/ });
  fireEvent.change(name, { target: { value: "-Bad" } });
  expect(within(dialog).getByText(/csak kisbetűt/)).toBeTruthy();
  expect(
    (
      within(dialog).getByRole("button", {
        name: "Mentés",
      }) as HTMLButtonElement
    ).disabled,
  ).toBe(true);
  fireEvent.change(name, { target: { value: "new-app" } });
  fireEvent.click(within(dialog).getByRole("checkbox", { name: "cli" }));
  fireEvent.change(within(dialog).getByRole("combobox", { name: "Csatorna" }), {
    target: { value: "c1" },
  });
  fireEvent.change(
    within(dialog)
      .getAllByRole("textbox")
      .find((el) => el.closest("label")?.textContent?.startsWith("ci_quick"))!,
    {
      target: { value: "make ci-quick" },
    },
  );
  fireEvent.click(
    within(dialog).getByRole("button", { name: "Repó hozzáadása" }),
  );
  fireEvent.change(within(dialog).getByRole("textbox", { name: "Cím" }), {
    target: { value: " http://gitea/new-app.git " },
  });
  fireEvent.click(
    within(dialog).getByRole("button", { name: "Repó hozzáadása" }),
  );
  fireEvent.click(
    within(dialog).getAllByRole("button", { name: "Repó törlése" })[1]!,
  );
  fireEvent.click(
    within(dialog).getByRole("button", { name: "Tesztparancs hozzáadása" }),
  );
  fireEvent.change(within(dialog).getByRole("textbox", { name: "Parancs" }), {
    target: { value: "go test -json ./..." },
  });
  fireEvent.change(within(dialog).getByRole("combobox", { name: "Kimenet" }), {
    target: { value: "go-json" },
  });
  fireEvent.click(
    within(dialog).getByRole("button", { name: "Tesztparancs hozzáadása" }),
  );
  fireEvent.click(within(dialog).getByRole("button", { name: "Mentés" }));
  await waitFor(() =>
    expect(
      calls.some((c) => c.method === "POST" && c.path === "/projects"),
    ).toBe(true),
  );
  expect(calls.find((c) => c.method === "POST")!.body).toEqual({
    name: "new-app",
    description: "",
    merge_style: "merge",
    types: ["cli"],
    channel_id: "c1",
    commands: { ci_quick: "make ci-quick" },
    test_commands: [
      { level: "unit", command: "go test -json ./...", format: "go-json" },
    ],
    repos: [
      {
        url: "http://gitea/new-app.git",
        default_branch: "main",
        provider: "gitea",
      },
    ],
  });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});
