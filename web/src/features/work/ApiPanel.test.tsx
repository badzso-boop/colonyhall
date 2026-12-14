// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import { ApiPanel, newRequestPath } from "./components/ApiPanel";
import { CliPanel } from "./components/CliPanel";
import { caseForFile, previewPath, substituteVars } from "./model";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const collection = {
  ref: "plan/p12-kviz",
  requests: ["bruno/results/list.bru", "bruno/results/save.bru"],
  environments: [
    {
      name: "preview",
      vars: [
        { name: "baseUrl", value: "http://localhost:8080", enabled: true },
      ],
      secrets: ["token"],
    },
  ],
  scenarios: ["tests/cli/quiz.yaml"],
  pull_url: "https://git.example.com/pulls/31",
  truncated: false,
};

const saveReq = {
  path: "bruno/results/save.bru",
  ref: "plan/p12-kviz",
  sha: "blob1",
  raw: "",
  name: "Save a result",
  seq: 1,
  method: "post",
  url: "{{baseUrl}}/api/results",
  body_mode: "json",
  body: '{"score": 7}',
  headers: [
    { name: "Authorization", value: "Bearer {{token}}", enabled: true },
  ],
  asserts: [{ name: "res.status", value: "eq 201", enabled: true }],
  docs: "",
};

const testRun = (id: string, format: string, command = "bru run") => ({
  id,
  format,
  command,
  status: "failed",
  commit: "abcdef1234",
  created_at: "2026-12-12T10:00:00Z",
  finished_at: "2026-12-12T10:01:00Z",
});

const testCase = (
  file: string,
  name: string,
  status: string,
  message = "",
) => ({
  id: file + name,
  run_id: "r1",
  seq: 1,
  file,
  name,
  status,
  duration_ms: 3,
  message,
  location: "",
  retried: false,
  attachments: [],
  created_at: "",
});

function stub(
  extra?: (c: {
    method: string;
    path: string;
    body: unknown;
  }) => Response | undefined,
) {
  return stubApi((c) => {
    const out = extra?.(c);
    if (out) return out;
    if (c.path === "/plans/p1/api/collection") return json(collection);
    if (c.path === "/plans/p1/api/request") return json(saveReq);
    if (c.path === "/plans/p1/api/scenario")
      return json({
        path: "tests/cli/quiz.yaml",
        ref: "plan/p12-kviz",
        name: "quiz CLI",
        steps: [
          { name: "help", run: "quiz --help", expect: "Usage", exit: 0 },
          { name: "wrong", run: "quiz nope", exit: 2 },
        ],
      });
    if (c.path === "/previews")
      return json({
        previews: [
          { id: "pv-other", name: "other", state: "running", channel_id: "c9" },
          { id: "pv1", name: "web", state: "running", channel_id: "c1" },
          { id: "pv2", name: "old", state: "stopped", channel_id: "c1" },
        ],
      });
    if (c.path === "/test-runs")
      return json({
        test_runs: [
          testRun("r3", "junit", "mvn test"),
          testRun(
            "r2",
            "junit",
            "colony scenario run -junit cli.xml tests/cli/quiz.yaml",
          ),
          testRun("r1", "bruno-json"),
        ],
      });
    if (c.path === "/test-runs/r1/cases")
      return json({
        cases: [
          testCase(
            "results/save.bru",
            "Save a result",
            "failed",
            "expected 201, got 500",
          ),
        ],
      });
    if (c.path === "/test-runs/r3/cases")
      return json({
        cases: [testCase("tests/cli/quiz.yaml", "help", "failed")],
      });
    if (c.path === "/test-runs/r2/cases")
      return json({
        cases: [testCase("tests/cli/quiz.yaml", "help", "passed")],
      });
    return undefined;
  });
}

test("substituteVars, previewPath and caseForFile", () => {
  expect(
    substituteVars("{{baseUrl}}/a/{{ id }}?t={{x}}", {
      baseUrl: "http://h:1",
      id: "7",
    }),
  ).toEqual({
    text: "http://h:1/a/7?t={{x}}",
    missing: ["x"],
  });
  expect(previewPath("http://localhost:8080/api/results?x=1")).toBe(
    "/api/results?x=1",
  );
  expect(previewPath("api/results")).toBe("/api/results");
  const cases = [
    { file: "results/save.bru", name: "Save" },
    { file: "tests/cli/quiz.yaml", name: "help" },
  ];
  expect(caseForFile(cases, "bruno/results/save.bru")?.name).toBe("Save");
  expect(caseForFile(cases, "bruno/other/save.bru")).toBeUndefined();
  expect(caseForFile(cases, "tests/cli/quiz.yaml", "help")).toBeDefined();
  expect(caseForFile(cases, "tests/cli/quiz.yaml", "other")).toBeUndefined();
});

test("ApiPanel lists the collection with the last bru run, sends a request to the plan's preview and saves an edit", async () => {
  const calls = stub((c) => {
    if (c.method === "POST" && c.path === "/previews/pv1/send")
      return json({
        status: 201,
        duration_ms: 12,
        headers: [{ name: "Content-Type", value: "application/json" }],
        body: '{"id":7}',
        binary: false,
        truncated: false,
        size: 8,
      });
    if (c.method === "PUT" && c.path === "/plans/p1/api/request")
      return json({
        commit: "c1",
        branch: "colony-api/p12-kviz-1",
        pull_url: "https://git.example.com/pulls/31",
      });
    return undefined;
  });
  renderWithProviders(<ApiPanel planId="p1" channelId="c1" />);

  const nav = await screen.findByRole("navigation", { name: "Kérések" });
  expect(screen.getByText("plan/p12-kviz")).toBeTruthy();
  expect(screen.getByRole("link", { name: /PR-je/ }).getAttribute("href")).toBe(
    "https://git.example.com/pulls/31",
  );
  // The plan channel's running preview is first.
  expect(
    (screen.getByRole("combobox", { name: "Előnézet" }) as HTMLInputElement)
      .value,
  ).toBe("pv1");
  fireEvent.click(within(nav).getByRole("button", { name: /save/ }));
  expect(await within(nav).findByText("hibás")).toBeTruthy();

  const url = await screen.findByRole("textbox", { name: "URL" });
  expect((url as HTMLInputElement).value).toBe("{{baseUrl}}/api/results");
  expect(screen.getByText("expected 201, got 500")).toBeTruthy();

  fireEvent.change(screen.getByLabelText("token"), {
    target: { value: "s3cret" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Küldés" }));
  expect(await screen.findByText(/"id": 7/)).toBeTruthy();
  const sent = calls.find((c) => c.path === "/previews/pv1/send")!;
  expect(sent.body).toEqual({
    method: "POST",
    path: "/api/results",
    headers: [
      { name: "Authorization", value: "Bearer s3cret" },
      { name: "Content-Type", value: "application/json" },
    ],
    body: '{"score": 7}',
  });

  const save = screen.getByRole("button", { name: "Mentés" });
  expect((save as HTMLButtonElement).disabled).toBe(true);
  fireEvent.change(url, { target: { value: "{{baseUrl}}/api/results/1" } });
  fireEvent.change(screen.getByRole("combobox", { name: "Metódus" }), {
    target: { value: "put" },
  });
  fireEvent.click(save);
  await waitFor(() => expect(calls.some((c) => c.method === "PUT")).toBe(true));
  expect(calls.find((c) => c.method === "PUT")!.body).toEqual({
    path: "bruno/results/save.bru",
    sha: "blob1",
    method: "put",
    url: "{{baseUrl}}/api/results/1",
    body_mode: "json",
    body: '{"score": 7}',
    headers: saveReq.headers,
    asserts: saveReq.asserts,
  });
});

test("newRequestPath makes a file under bruno/ from the folder and the name", () => {
  expect(newRequestPath("results", "Save a Result!")).toBe(
    "bruno/results/save-a-result.bru",
  );
  expect(newRequestPath("/a/ b /", "Árvíztűrő GET")).toBe(
    "bruno/a/b/arvizturo-get.bru",
  );
  expect(newRequestPath("", "ping")).toBe("bruno/ping.bru");
  expect(newRequestPath("results", "  ")).toBeUndefined();
  expect(newRequestPath("../x", "ping")).toBeUndefined();
  expect(newRequestPath("environments", "ping")).toBeUndefined();
  expect(newRequestPath("a/b/c", "ping")).toBe("bruno/a/b/c/ping.bru");
  expect(newRequestPath("a/b/c/d", "ping")).toBeUndefined();
});

test("ApiPanel adds a new request in the selected request's folder", async () => {
  const calls = stub((c) =>
    c.method === "POST" && c.path === "/plans/p1/api/request"
      ? json(
          {
            commit: "c2",
            branch: "colony-api/p12-kviz-1",
            pull_url: "https://git.example.com/pulls/31",
          },
          201,
        )
      : undefined,
  );
  renderWithProviders(<ApiPanel planId="p1" channelId="c1" />);
  const nav = await screen.findByRole("navigation", { name: "Kérések" });
  fireEvent.click(within(nav).getByRole("button", { name: /save/ }));
  await screen.findByRole("textbox", { name: "URL" });
  fireEvent.click(within(nav).getByRole("button", { name: "Új kérés" }));
  const dialog = await screen.findByRole("dialog");
  const folder = within(dialog).getByLabelText("Mappa a bruno/ alatt");
  expect((folder as HTMLInputElement).value).toBe("results");
  const create = within(dialog).getByRole("button", { name: "Létrehozás" });
  expect((create as HTMLButtonElement).disabled).toBe(true);
  fireEvent.change(within(dialog).getByLabelText("Név"), {
    target: { value: "Remove a result" },
  });
  fireEvent.change(within(dialog).getByRole("combobox", { name: "Metódus" }), {
    target: { value: "delete" },
  });
  fireEvent.change(within(dialog).getByRole("textbox", { name: "URL" }), {
    target: { value: "{{baseUrl}}/api/results/1" },
  });
  expect(
    within(dialog).getByText("Fájl: bruno/results/remove-a-result.bru"),
  ).toBeTruthy();
  fireEvent.click(create);
  await waitFor(() =>
    expect(
      calls.some(
        (c) => c.method === "POST" && c.path === "/plans/p1/api/request",
      ),
    ).toBe(true),
  );
  expect(
    calls.find(
      (c) => c.method === "POST" && c.path === "/plans/p1/api/request",
    )!.body,
  ).toEqual({
    path: "bruno/results/remove-a-result.bru",
    name: "Remove a result",
    method: "delete",
    url: "{{baseUrl}}/api/results/1",
    body_mode: "none",
  });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

test("ApiPanel deletes a request after a confirmation", async () => {
  const calls = stub((c) =>
    c.method === "DELETE" && c.path === "/plans/p1/api/request"
      ? json({
          commit: "c3",
          branch: "colony-api/p12-kviz-1",
          pull_url: "https://git.example.com/pulls/31",
        })
      : undefined,
  );
  renderWithProviders(<ApiPanel planId="p1" channelId="c1" />);
  const nav = await screen.findByRole("navigation", { name: "Kérések" });
  fireEvent.click(within(nav).getByRole("button", { name: /save/ }));
  fireEvent.click(await screen.findByRole("button", { name: "Kérés törlése" }));
  const dialog = await screen.findByRole("dialog");
  expect(
    within(dialog).getByText(/bruno\/results\/save.bru törlése/),
  ).toBeTruthy();
  expect(calls.some((c) => c.method === "DELETE")).toBe(false);
  fireEvent.click(
    within(dialog).getByRole("button", { name: "Kérés törlése" }),
  );
  await waitFor(() =>
    expect(calls.some((c) => c.method === "DELETE")).toBe(true),
  );
  const del = calls.find((c) => c.method === "DELETE")!;
  expect(Object.fromEntries(del.query)).toEqual({
    path: "bruno/results/save.bru",
    sha: "blob1",
  });
  expect(await screen.findByText("Válassz egy kérést")).toBeTruthy();
});

test("ApiPanel says when the server cannot read the repository", async () => {
  stub((c) =>
    c.path === "/plans/p1/api/collection"
      ? json(
          { title: "the plan's repository is not reachable", status: 409 },
          409,
        )
      : undefined,
  );
  renderWithProviders(<ApiPanel planId="p1" channelId="c1" />);
  expect(
    await screen.findByText(/nem tudja olvasni a terv repóját/),
  ).toBeTruthy();
});

test("CliPanel lists a scenario's steps with the last result and the commands", async () => {
  stub();
  renderWithProviders(<CliPanel planId="p1" />);
  const steps = await screen.findByRole("list", { name: "quiz CLI" });
  const items = within(steps).getAllByRole("listitem");
  expect(items).toHaveLength(2);
  expect(within(items[0]!).getByText("sikeres")).toBeTruthy();
  expect(within(items[0]!).getByText("$ quiz --help")).toBeTruthy();
  expect(within(items[1]!).getByText("nem futott")).toBeTruthy();
  expect(within(items[1]!).getByText("Kilépési kód: 2")).toBeTruthy();
  expect(
    screen.getByText(
      /colony scenario run -junit cli.xml tests\/cli\/quiz.yaml/,
    ),
  ).toBeTruthy();
});
