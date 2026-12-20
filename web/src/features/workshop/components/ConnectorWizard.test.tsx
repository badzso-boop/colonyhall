// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { Schemas } from "@/shared/api";
import { ConnectorWizard } from "./ConnectorWizard";

const json = (b: unknown, status = 200) =>
  new Response(JSON.stringify(b), {
    status,
    headers: { "Content-Type": "application/json" },
  });

const createdConn: Schemas["Connector"] = {
  id: "c9",
  slug: "context7",
  title: "Context7",
  kind: "mcp",
  base_url: "https://mcp.context7.com/mcp",
  auth: "bearer",
  has_secret: true,
  approval_off: false,
  state: "ok",
  created_at: "2026-12-20T10:00:00Z",
  updated_at: "2026-12-20T10:00:00Z",
  tools: [
    {
      name: "query_docs",
      description: "Query library docs",
      risk: "read",
      effective_risk: "read",
    },
  ],
};

function renderWizard(testOK = true) {
  const calls: Array<{ method: string; path: string; body: unknown }> = [];
  const onClose = vi.fn();
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const path = new URL(req.url).pathname;
      if (req.method !== "GET") {
        const body = req.headers.get("Content-Type")?.includes("json")
          ? await req.json().catch(() => null)
          : null;
        calls.push({ method: req.method, path, body });
        if (path.endsWith("/connectors/test")) {
          return json(
            testOK
              ? { ok: true, tools: createdConn.tools }
              : { ok: false, tools: [], error: "connection refused" },
          );
        }
        if (path.endsWith("/connectors")) {
          const b = body as { auth?: string };
          return json(
            b?.auth === "oauth"
              ? { ...createdConn, auth: "oauth", state: "needs_login", tools: [] }
              : createdConn,
            201,
          );
        }
        if (path.endsWith("/grants")) {
          return json({
            id: "g1",
            agent_id: (body as { agent_id: string }).agent_id,
            target_kind: "connector",
            target_id: createdConn.id,
            granted_by: "u1",
            created_at: "2026-12-20T10:00:00Z",
          });
        }
        return json({});
      }
      if (path.endsWith("/workshop/catalog")) {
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
            {
              id: "linear",
              title: "Linear",
              description_key: "catalog.entries.linear",
              url: "https://mcp.linear.app/mcp",
              auth: "oauth",
              docs_url: "https://linear.app/docs/mcp",
            },
          ],
        });
      }
      if (path.endsWith("/actors")) {
        return json({
          actors: [
            {
              id: "a1",
              kind: "agent",
              handle: "coder",
              display_name: "Coder Agent",
              role: "member",
              state: "active",
            },
            {
              id: "a2",
              kind: "agent",
              handle: "reviewer",
              display_name: "Reviewer",
              role: "member",
              state: "active",
            },
          ],
        });
      }
      return json({});
    }),
  );
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <ConnectorWizard secretsAvailable oauthAvailable onClose={onClose} />
    </QueryClientProvider>,
  );
  return { calls, onClose };
}

afterEach(() => vi.unstubAllGlobals());

test("catalog entry -> test -> save -> grant selected agents -> done with tool list", async () => {
  const { calls, onClose } = renderWizard(true);
  fireEvent.click(await screen.findByRole("button", { name: /Context7/ }));
  const saveBtn = screen.getByRole("button", {
    name: "Mentés és tovább",
  }) as HTMLButtonElement;
  expect(saveBtn.disabled).toBe(true);

  fireEvent.change(screen.getByLabelText(/^Titok/), {
    target: { value: "ctx7-token" },
  });
  fireEvent.click(
    screen.getByRole("button", { name: "Kapcsolat tesztelése" }),
  );
  expect(await screen.findByText(/Sikeres kapcsolat/)).toBeTruthy();
  expect(saveBtn.disabled).toBe(false);

  fireEvent.click(saveBtn);
  expect(await screen.findByText("@coder")).toBeTruthy();
  fireEvent.click(screen.getByRole("checkbox", { name: /@coder/ }));
  fireEvent.click(
    screen.getByRole("button", { name: "Engedélyezés és befejezés" }),
  );

  await waitFor(() =>
    expect(calls).toContainEqual({
      method: "POST",
      path: "/api/v1/workshop/grants",
      body: {
        agent_id: "a1",
        target_kind: "connector",
        target_id: "c9",
      },
    }),
  );
  expect(await screen.findByText("context7__query_docs")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Kész" }));
  expect(onClose).toHaveBeenCalled();
});

test("save anyway allows saving when the connection test fails", async () => {
  const { calls } = renderWizard(false);
  fireEvent.click(await screen.findByRole("button", { name: /Context7/ }));
  fireEvent.change(screen.getByLabelText(/^Titok/), {
    target: { value: "ctx7-token" },
  });
  fireEvent.click(
    screen.getByRole("button", { name: "Kapcsolat tesztelése" }),
  );
  expect(await screen.findByText("connection refused")).toBeTruthy();
  const saveBtn = screen.getByRole("button", {
    name: "Mentés és tovább",
  }) as HTMLButtonElement;
  expect(saveBtn.disabled).toBe(true);

  fireEvent.click(screen.getByRole("checkbox", { name: "Mentés mégis" }));
  expect(saveBtn.disabled).toBe(false);
  fireEvent.click(saveBtn);
  await waitFor(() =>
    expect(calls.some((c) => c.path === "/api/v1/workshop/connectors")).toBe(
      true,
    ),
  );
});

test("OAuth catalog entry leads straight to the sign-in step", async () => {
  renderWizard(true);
  fireEvent.click(await screen.findByRole("button", { name: /Linear/ }));
  const saveSignIn = screen.getByRole("button", {
    name: "Mentés és bejelentkezés",
  }) as HTMLButtonElement;
  expect(saveSignIn.disabled).toBe(false);
  fireEvent.click(saveSignIn);
  expect(
    await screen.findByRole("button", { name: "Bejelentkezés" }),
  ).toBeTruthy();
});
