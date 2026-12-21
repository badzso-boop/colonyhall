// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { Schemas } from "@/shared/api";
import { ConnectorsTab } from "./ConnectorsTab";

const json = (b: unknown, status = 200) =>
  new Response(JSON.stringify(b), {
    status,
    headers: { "Content-Type": "application/json" },
  });

const me: Schemas["Actor"] = {
  id: "u1",
  kind: "human",
  handle: "norbi",
  display_name: "Norbi",
  role: "owner",
  state: "active",
  created_at: "2026-11-17T09:00:00Z",
};

const customConn: Schemas["Connector"] = {
  id: "cm1",
  slug: "myproj",
  title: "My Custom MCP",
  kind: "stdio",
  base_url: "",
  auth: "none",
  has_secret: false,
  approval_off: false,
  state: "ok",
  host_id: "h1",
  host_name: "dev-box",
  command: "node",
  args: ["dist/index.js"],
  custom_project: true,
  active_version: 2,
  stdio_state: "running",
  stdio_active_version: 2,
  stdio_build_output: ["$ npm ci", "Version 2 ready."],
  tools: [],
  created_at: "2026-11-17T09:00:00Z",
  updated_at: "2026-11-17T09:00:00Z",
};

const versions: Schemas["ConnectorVersion"][] = [
  {
    id: "v2",
    connector_id: "cm1",
    version: 2,
    source_kind: "archive",
    archive_sha256: "222222222222",
    archive_format: "zip",
    runtime: "node",
    start_command: "node",
    start_args: ["dist/index.js"],
    risk_accepted_by: "u1",
    risk_accepted_at: "2026-11-17T10:00:00Z",
    created_by: "u1",
    created_at: "2026-11-17T10:00:00Z",
  },
  {
    id: "v1",
    connector_id: "cm1",
    version: 1,
    source_kind: "archive",
    archive_sha256: "111111111111",
    archive_format: "zip",
    runtime: "node",
    start_command: "node",
    start_args: ["index.js"],
    risk_accepted_by: "u1",
    risk_accepted_at: "2026-11-17T09:00:00Z",
    created_by: "u1",
    created_at: "2026-11-17T09:00:00Z",
  },
];

function setup(connectors: Schemas["Connector"][] = [customConn]) {
  const calls: Array<{ method: string; path: string }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req =
        input instanceof Request
          ? input
          : new Request(new URL(input, "http://localhost"), init);
      const path = new URL(req.url).pathname;
      calls.push({ method: req.method, path });
      if (path.endsWith("/auth/session")) return json({ actor: me, csrf_token: "tok" });
      if (path.endsWith("/hosts"))
        return json({
          hosts: [
            {
              id: "h1",
              name: "dev-box",
              color: "teal",
              state: "approved",
              owner_id: "u1",
              created_at: "",
              agents: [],
              report: { roots: ["/home/norbi"], clients: [], rejected: [], local_mcp: "enabled", custom_mcp: "enabled" },
            },
          ],
        });
      if (path.endsWith("/workshop/connectors") && req.method === "GET")
        return json({
          connectors,
          secrets_available: true,
          oauth_available: true,
          custom_mcp_available: true,
        });
      if (path.endsWith("/workshop/connectors") && req.method === "POST")
        return json({ ...customConn, id: "cm-new" }, 201);
      if (path.endsWith("/workshop/connectors/inspect-archive"))
        return json({
          sha256: "abcdef123456",
          format: "zip",
          archive_bytes: 512,
          unpacked_bytes: 1024,
          file_count: 3,
          runtime: "python",
          install_command: "pip install -r requirements.txt",
          start_command: "python3",
          start_args: ["server.py"],
        });
      if (path.endsWith("/versions") && req.method === "GET")
        return json({ versions });
      if (path.endsWith("/versions") && req.method === "POST")
        return json(versions[0], 201);
      if (path.endsWith("/activate") && req.method === "POST")
        return json(versions[1]);
      return json({});
    }),
  );
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <ConnectorsTab owner />
    </QueryClientProvider>,
  );
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

test("custom MCP project shows versions, build output, and supports rollback to v1", async () => {
  const calls = setup();
  expect(await screen.findByText("My Custom MCP")).toBeTruthy();
  expect(screen.getByText(/\$ npm ci/)).toBeTruthy();

  // Roll back from v2 to v1
  const rollbackBtn = await screen.findByRole("button", { name: "Visszaállás: v1" });
  fireEvent.click(rollbackBtn);
  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "POST" &&
          c.path.endsWith("/workshop/connectors/cm1/versions/1/activate"),
      ),
    ).toBe(true),
  );
});

test("upload dialog inspects archive, auto-fills runtime/commands, and requires risk acceptance", async () => {
  const calls = setup([]);
  const openBtn = await screen.findByRole("button", { name: "Saját MCP-projekt" });
  fireEvent.click(openBtn);

  fireEvent.change(screen.getByPlaceholderText("My MCP Server"), {
    target: { value: "Py Tool" },
  });
  const hostSelect = screen.getByRole("combobox", { name: /Gép/ });
  await screen.findByRole("option", { name: "dev-box" });
  fireEvent.change(hostSelect, { target: { value: "h1" } });

  const fileInput = screen.getByLabelText("Projekt archívum");
  const zipFile = new File(["PK\x03\x04dummy"], "pytool.zip", {
    type: "application/zip",
  });
  fireEvent.change(fileInput, { target: { files: [zipFile] } });

  // Auto-filled from inspect-archive response
  expect(await screen.findByDisplayValue("python3")).toBeTruthy();
  expect(screen.getByDisplayValue("pip install -r requirements.txt")).toBeTruthy();

  // Clicking submit without accepting risk shows error and does NOT create connector
  fireEvent.click(screen.getByRole("button", { name: "Feltöltés és indítás" }));
  expect(
    await screen.findByText(
      "Az indítás előtt el kell fogadnod a kockázati figyelmeztetést.",
    ),
  ).toBeTruthy();
  expect(calls.some((c) => c.method === "POST" && c.path.endsWith("/workshop/connectors"))).toBe(false);

  // Accept risk and submit -> creates connector and uploads version 1
  fireEvent.click(screen.getByRole("checkbox", { name: /saját felelősségemre/ }));
  fireEvent.click(screen.getByRole("button", { name: "Feltöltés és indítás" }));
  await waitFor(() =>
    expect(
      calls.some(
        (c) =>
          c.method === "POST" &&
          c.path.endsWith("/workshop/connectors/cm-new/versions"),
      ),
    ).toBe(true),
  );
});
