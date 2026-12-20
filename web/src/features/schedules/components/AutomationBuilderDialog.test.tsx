// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { identityKeys } from "@/features/identity";
import type { Schemas } from "@/shared/api";
import SchedulesPage from "../pages/SchedulesPage";
import { buildInputTemplate, validateToolInput } from "./AutomationBuilderDialog";

type Actor = Schemas["Actor"];
const owner: Actor = { id: "me", kind: "human", handle: "norbi", display_name: "Norbi", role: "owner", state: "active", created_at: "" };
const member: Actor = { ...owner, id: "m1", handle: "anna", display_name: "Anna", role: "member" };
const agent: Actor = { id: "ag1", kind: "agent", handle: "helper", display_name: "Helper", role: "member", state: "active", created_at: "" };
const json = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status, headers: { "Content-Type": "application/json" } });

function setupPage(actor: Actor = owner) {
  const calls: { method: string; path: string; body: unknown }[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req = input instanceof Request ? input : new Request(new URL(input, "http://localhost"), init);
      const path = new URL(req.url).pathname;
      const raw = req.method === "POST" || req.method === "PATCH" ? await req.text() : "";
      const body = raw ? JSON.parse(raw) : null;
      calls.push({ method: req.method, path, body });
      if (path.endsWith("/channels")) return json({ channels: [{ id: "c1", kind: "public", name: "general", is_member: true, unread: 0, mentions: 0 }] });
      if (path.endsWith("/auth/session")) return json({ actor, csrf_token: "x" });
      if (path.endsWith("/schedules/preview")) return json({ cron: body.cron ?? "", timezone: body.timezone, next_runs: ["2026-11-02T08:00:00Z"] });
      if (path.endsWith("/workshop/connectors"))
        return json({
          connectors: [
            {
              id: "conn1",
              slug: "jira",
              title: "Jira",
              kind: "mcp",
              base_url: "https://jira.example/mcp",
              auth: "none",
              approval_off: false,
              state: "ok",
              has_secret: false,
              created_at: "",
              updated_at: "",
              tools: [
                {
                  name: "search",
                  description: "Search issues",
                  risk: "read",
                  effective_risk: "read",
                  input_schema: { type: "object", properties: { q: { type: "string" }, limit: { type: "integer" } }, required: ["q"] },
                },
              ],
            },
          ],
          secrets_available: true,
        });
      if (path.endsWith("/automations") && req.method === "POST") {
        const isHook = body.trigger?.kind === "webhook";
        return json(
          {
            id: "auto-new",
            created_by: actor.id,
            title: body.title,
            state: "active",
            trigger: body.trigger,
            action: body.action,
            output: body.output,
            run_count: 0,
            last_error: "",
            has_webhook: isHook,
            ...(isHook ? { webhook_path: "/api/v1/hooks/ext/w1/st1/secret-token" } : {}),
            created_at: "",
            updated_at: "",
          },
          201,
        );
      }
      if (path.endsWith("/automations") && req.method === "GET")
        return json({
          automations: [
            {
              id: "a1",
              created_by: actor.id,
              drafted_by: "ag1",
              title: "Jira daily",
              state: "active",
              trigger: { kind: "cron", cron: "0 9 * * 1-5", timezone: "Europe/Budapest", catch_up: "once" },
              action: { kind: "run_tool", connector_slug: "jira", tool: "search", input: { q: "open" } },
              output: { channel_id: "c1" },
              next_run_at: "2026-11-02T08:00:00Z",
              run_count: 2,
              last_error: "",
              has_webhook: false,
              created_at: "",
              updated_at: "",
            },
            {
              id: "a-hook-draft",
              created_by: actor.id,
              drafted_by: "ag1",
              title: "Drafted deploy hook",
              state: "active",
              trigger: { kind: "webhook" },
              action: { kind: "post_message", body: "hooked" },
              output: { channel_id: "c1" },
              run_count: 0,
              last_error: "",
              has_webhook: false,
              created_at: "",
              updated_at: "",
            },
          ],
        });
      if (path.endsWith("/automations/a-hook-draft/webhook") && req.method === "POST")
        return json({ path: "/api/v1/hooks/ext/w1/st-draft/created-token" });
      if (path.endsWith("/automations/a1/runs"))
        return json({ runs: [{ id: "ar1", due_at: "2026-11-01T08:00:00Z", started_at: "2026-11-01T08:00:01Z", state: "done", late: false, manual: false, error: "", message_id: "m9" }] });
      if (path.endsWith("/schedules")) return json({ schedules: [] });
      return json({});
    }),
  );
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  qc.setQueryData(
    identityKeys.actors,
    new Map<string, Actor>([
      [actor.id, actor],
      [agent.id, agent],
    ]),
  );
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <SchedulesPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return calls;
}

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

test("buildInputTemplate and validateToolInput enforce JSON Schema", () => {
  const schema = { type: "object", properties: { q: { type: "string" }, limit: { type: "integer" } }, required: ["q"] };
  expect(JSON.parse(buildInputTemplate(schema))).toEqual({ q: "", limit: 0 });
  expect(validateToolInput('{"q":"open","limit":5}', schema).value).toEqual({ q: "open", limit: 5 });
  expect(validateToolInput("not json", schema).error).toBeTruthy();
  expect(validateToolInput('{"limit":5}', schema).error).toContain('Missing required field "q"');
  expect(validateToolInput('{"q":123}', schema).error).toContain('must be a string');
});

test("3-step automation builder: run_tool creates automation with schema-validated input, and unified list shows drafted-by and runs", async () => {
  const calls = setupPage(owner);
  expect(await screen.findByText("Jira daily")).toBeTruthy();
  expect(screen.getAllByText("Vázlat: @helper").length).toBeGreaterThanOrEqual(1);

  // Expand run history on automation row
  fireEvent.click(screen.getAllByRole("button", { name: "Futási előzmények" })[0]!);
  expect(await screen.findByRole("link", { name: "Üzenet megnyitása" })).toBeTruthy();

  // Open 3-step builder for a new run_tool automation
  fireEvent.click(screen.getByRole("button", { name: "Új automatizálás" }));
  fireEvent.change(await screen.findByRole("textbox", { name: "Név" }), { target: { value: "Reggeli riport" } });
  fireEvent.click(screen.getByRole("button", { name: "Tovább" }));

  // Step 2: pick MCP tool; invalid JSON disables Next
  fireEvent.click(await screen.findByRole("radio", { name: "MCP-eszköz futtatása" }));
  const jsonArea = await screen.findByRole("textbox", { name: /Eszköz bemenete/ });
  fireEvent.change(jsonArea, { target: { value: "{bad" } });
  expect((screen.getByRole("button", { name: "Tovább" }) as HTMLButtonElement).disabled).toBe(true);
  fireEvent.change(jsonArea, { target: { value: '{"q":"bug"}' } });
  fireEvent.click(screen.getByRole("button", { name: "Tovább" }));

  // Step 3: Where -> save
  fireEvent.click(await screen.findByRole("button", { name: "Automatizálás létrehozása" }));
  await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path.endsWith("/automations"))).toBe(true));
  const post = calls.find((c) => c.method === "POST" && c.path.endsWith("/automations"))!;
  expect(post.body).toMatchObject({
    title: "Reggeli riport",
    action: { kind: "run_tool", connector_slug: "jira", tool: "search", input: { q: "bug" } },
    output: { channel_id: "c1" },
  });
});

test("webhook automation shows its secret URL once after saving; member cannot pick run_tool", async () => {
  setupPage(member);
  fireEvent.click(await screen.findByRole("button", { name: "Új automatizálás" }));
  fireEvent.change(await screen.findByRole("textbox", { name: "Név" }), { target: { value: "Deploy hook" } });
  fireEvent.click(screen.getByRole("radio", { name: "Webhook" }));
  fireEvent.click(screen.getByRole("button", { name: "Tovább" }));

  // Member sees run_tool disabled
  expect((screen.getByRole("radio", { name: "MCP-eszköz futtatása" }) as HTMLButtonElement).disabled).toBe(true);
  fireEvent.change(screen.getByRole("textbox", { name: "Üzenet" }), { target: { value: "Deployed!" } });
  fireEvent.click(screen.getByRole("button", { name: "Tovább" }));
  fireEvent.click(screen.getByRole("button", { name: "Automatizálás létrehozása" }));

  // Webhook URL shown once
  const urlInput = await screen.findByDisplayValue(/\/api\/v1\/hooks\/ext\/w1\/st1\/secret-token/);
  expect(urlInput).toBeTruthy();
});

test("drafted webhook automation without token shows Create address and opens one-time URL dialog", async () => {
  const calls = setupPage(owner);
  expect(await screen.findByText("Drafted deploy hook")).toBeTruthy();

  const createBtn = screen.getByRole("button", { name: "Cím létrehozása" });
  fireEvent.click(createBtn);

  await waitFor(() =>
    expect(calls.some((c) => c.method === "POST" && c.path.endsWith("/automations/a-hook-draft/webhook"))).toBe(true),
  );
  const urlInput = await screen.findByDisplayValue(/\/api\/v1\/hooks\/ext\/w1\/st-draft\/created-token/);
  expect(urlInput).toBeTruthy();
});
