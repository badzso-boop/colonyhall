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

const jira: Schemas["Connector"] = {
  id: "c1",
  slug: "jira",
  title: "Jira",
  kind: "mcp",
  base_url: "https://mcp.example.com/mcp",
  auth: "bearer",
  has_secret: true,
  secret_hint: "abcd",
  approval_off: false,
  state: "ok",
  created_at: "2026-11-17T09:00:00Z",
  updated_at: "2026-11-17T09:00:00Z",
  tools: [
    {
      name: "search",
      description: "Search issues",
      risk: "read",
      effective_risk: "read",
    },
    {
      name: "create_issue",
      description: "Create",
      risk: "write",
      effective_risk: "write",
    },
  ],
};

function show(
  owner: boolean,
  connectors: Schemas["Connector"][] = [jira],
  keys = true,
  oauthAvailable = true,
) {
  const calls: Array<{ method: string; path: string; body: unknown }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const path = new URL(req.url).pathname;
      if (req.method !== "GET") {
        const body = req.headers.get("Content-Type")?.includes("json")
          ? await req.json().catch(() => null)
          : null;
        calls.push({ method: req.method, path, body });
        if (path.endsWith("/oauth/start")) {
          return json({ authorize_url: "https://idp.example.com/authorize?state=abc" });
        }
        return json(
          jira,
          req.method === "POST" && path.endsWith("/connectors") ? 201 : 200,
        );
      }
      if (path.endsWith("/workshop/connectors"))
        return json({
          connectors,
          secrets_available: keys,
          oauth_available: oauthAvailable,
        });
      if (path.endsWith("/workshop/catalog"))
        return json({
          entries: [
            {
              id: "context7",
              title: "Context7",
              description_key: "catalog.entries.context7",
              url: "https://mcp.context7.com/mcp",
              auth: "bearer",
              docs_url: "https://context7.com/docs",
            },
          ],
        });
      if (path.endsWith("/actors")) return json({ actors: [] });
      if (path.endsWith("/me"))
        return json({ id: "u1", kind: "human", handle: "norbi", role: "owner", state: "active" });
      if (path.endsWith("/hosts"))
        return json({
          hosts: [
            { id: "h1", name: "my-box", color: "blue", state: "approved", owner_id: "u1", created_at: "2026-12-20T00:00:00Z", report: { roots: [], clients: [], rejected: [] }, agents: [] },
            { id: "h2", name: "other-box", color: "green", state: "approved", owner_id: "u2", created_at: "2026-12-20T00:00:00Z", report: { roots: [], clients: [], rejected: [] }, agents: [] },
          ],
        });
      return json({});
    }),
  );
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <ConnectorsTab owner={owner} />
    </QueryClientProvider>,
  );
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

test("a connector shows its secret only by its hint, and only the owner can switch the approval off", async () => {
  show(false);
  expect(await screen.findByText("Jira")).toBeTruthy();
  expect(screen.getByText(/…abcd/)).toBeTruthy();
  const sw = screen.getByRole("switch", {
    name: "Író és kifelé küldő hívások jóváhagyás nélkül",
  });
  expect(sw.hasAttribute("disabled")).toBe(true);
});

test("the owner switches the approval off", async () => {
  const calls = show(true);
  const sw = await screen.findByRole("switch", {
    name: "Író és kifelé küldő hívások jóváhagyás nélkül",
  });
  fireEvent.click(sw);
  await waitFor(() =>
    expect(calls).toContainEqual({
      method: "PUT",
      path: "/api/v1/workshop/connectors/c1/approval",
      body: { approval_off: true },
    }),
  );
});

test("a new connector uses the wizard, tests or saves anyway, and sends the secret once", async () => {
  const calls = show(true, []);
  fireEvent.click(await screen.findByRole("button", { name: "Új kapcsolat" }));
  fireEvent.click(await screen.findByRole("button", { name: /Egyéni szerver/ }));
  fireEvent.change(screen.getByRole("textbox", { name: "Név" }), {
    target: { value: "Könyvelő API" },
  });
  expect(
    (screen.getByRole("textbox", { name: /^Rövid név/ }) as HTMLInputElement)
      .value,
  ).toBe("konyvelo_api");
  fireEvent.change(screen.getByRole("combobox", { name: "Hitelesítés" }), {
    target: { value: "bearer" },
  });
  const saveBtn = screen.getByRole("button", {
    name: "Mentés és tovább",
  }) as HTMLButtonElement;
  expect(saveBtn.disabled).toBe(true);
  fireEvent.click(screen.getByRole("checkbox", { name: "Mentés mégis" }));
  expect(saveBtn.disabled).toBe(false);
  fireEvent.click(saveBtn);
  expect(await screen.findByText("Adj meg egy http(s) címet.")).toBeTruthy();
  expect(calls).toHaveLength(0);
  fireEvent.change(screen.getByRole("textbox", { name: /^Cím/ }), {
    target: { value: "https://books.example.com/mcp" },
  });
  fireEvent.change(screen.getByLabelText(/^Titok/), {
    target: { value: "tok-123" },
  });
  fireEvent.click(saveBtn);
  await waitFor(() =>
    expect(calls).toContainEqual({
      method: "POST",
      path: "/api/v1/workshop/connectors",
      body: {
        slug: "konyvelo_api",
        kind: "mcp",
        title: "Könyvelő API",
        base_url: "https://books.example.com/mcp",
        auth: "bearer",
        secret: "tok-123",
      },
    }),
  );
});

test("without the server's key only connectors without a secret can be added", async () => {
  show(true, [], false, false);
  expect(await screen.findByText(/COLONY_SECRET_KEYS/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Új kapcsolat" }));
  fireEvent.click(await screen.findByRole("button", { name: /Egyéni szerver/ }));
  expect(screen.getByText(/COLONY_PUBLIC_URL/)).toBeTruthy();
  const bearer = screen.getByRole("option", {
    name: "Bearer token",
  }) as HTMLOptionElement;
  expect(bearer.disabled).toBe(true);
  const oauth = screen.getByRole("option", {
    name: "OAuth bejelentkezés",
  }) as HTMLOptionElement;
  expect(oauth.disabled).toBe(true);
});

test("an OAuth connector shows sign-in button and needs_login badge", async () => {
  const oauthConn: Schemas["Connector"] = {
    ...jira,
    id: "c2",
    slug: "linear",
    title: "Linear",
    auth: "oauth",
    has_secret: false,
    secret_hint: undefined,
    state: "needs_login",
    last_error: "sign in again",
    tools: [],
  };
  const calls = show(true, [oauthConn], true, true);
  expect(await screen.findByText("bejelentkezés kell")).toBeTruthy();
  const btn = screen.getByRole("button", { name: "Újra bejelentkezés" });
  fireEvent.click(btn);
  await waitFor(() =>
    expect(calls).toContainEqual({
      method: "POST",
      path: "/api/v1/workshop/connectors/c2/oauth/start",
      body: null,
    }),
  );
});

test("a local stdio connector shows state badge and stderr logs panel", async () => {
  const stdioConn: Schemas["Connector"] = {
    ...jira,
    id: "c3",
    slug: "localfs",
    title: "Local FS",
    kind: "stdio",
    base_url: "",
    auth: "none",
    has_secret: false,
    secret_hint: undefined,
    host_id: "h1",
    host_name: "my-box",
    command: "npx",
    args: ["-y", "mcp-fs"],
    sandbox: true,
    stdio_state: "running",
    stdio_stderr: ["started ok", "listening on stdio"],
    tools: [],
  };
  show(true, [stdioConn], true, true);
  expect(await screen.findByText("Local FS")).toBeTruthy();
  expect(screen.getByText("fut")).toBeTruthy();
  expect(screen.getByText("Napló")).toBeTruthy();
  expect(screen.getByText(/listening on stdio/)).toBeTruthy();
});
