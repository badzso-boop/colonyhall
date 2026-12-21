// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import { identityKeys } from "@/features/identity";
import { TooltipProvider } from "@/shared/ui";
import ActivityPage from "./ActivityPage";

const me = { id: "me", kind: "human", handle: "norbi", display_name: "Norbi", role: "owner", state: "active", created_at: "" };
const agent = { id: "ag", kind: "agent", handle: "backend", display_name: "Backend", role: "member", state: "active", created_at: "" };
const items = [
  { id: "a1", kind: "mention", created_at: "2026-11-14T10:00:00Z", read: false, available: true, channel_id: "c1", channel_name: "general", channel_kind: "public", message_id: "m1", actor_id: "ag", excerpt: "@norbi nézd meg" },
  { id: "a2", kind: "reaction", created_at: "2026-11-14T09:00:00Z", read: true, available: false, emoji: "👍", actor_id: "ag" },
];

function Where() {
  const l = useLocation();
  return <p data-testid="where">{l.pathname + l.search}</p>;
}

test("lists what concerns me; opening an item marks it read and jumps to the message", async () => {
  const calls: Array<{ method: string; path: string; body: unknown }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const u = new URL(req.url);
      calls.push({ method: req.method, path: u.pathname + u.search, body: req.method === "GET" ? null : await req.clone().json().catch(() => null) });
      if (req.method === "GET") return new Response(JSON.stringify({ items, unread_count: 1 }), { headers: { "Content-Type": "application/json" } });
      return new Response(JSON.stringify({ marked: 1 }), { headers: { "Content-Type": "application/json" } });
    }),
  );
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  qc.setQueryData(identityKeys.session, { actor: me, csrf_token: "" });
  qc.setQueryData(identityKeys.actors, new Map([[me.id, me], [agent.id, agent]]));
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={["/activity"]}>
        <Routes>
          <Route path="*" element={<><ActivityPage /><Where /></>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  expect(await screen.findByText("@backend megemlített")).toBeTruthy();
  expect(screen.getByText("Ehhez már nincs hozzáférésed.")).toBeTruthy();
  fireEvent.click(screen.getByText("@backend megemlített"));
  await waitFor(() => expect(calls.some((c) => c.method === "POST" && (c.body as { item_ids?: string[] })?.item_ids?.[0] === "a1")).toBe(true));
  expect(screen.getByTestId("where").textContent).toBe("/c/c1?msg=m1");
  vi.unstubAllGlobals();
});

test("issue 127: the Threads filter shows the threads with their replies, and there is no mark-all button", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const u = new URL(req.url);
      const json = (b: unknown) => new Response(JSON.stringify(b), { headers: { "Content-Type": "application/json" } });
      if (u.pathname.endsWith("/me/threads")) {
        const msg = (id: string, author: string, body: string, extra = {}) => ({ id, channel_id: "c1", author_id: author, kind: "text", body, mentions: [], reply_count: 0, created_at: "2026-11-14T10:00:00Z", ...extra });
        return json({
          unread_threads: 0,
          threads: [{ root: msg("r1", "me", "Mikor deployolunk?", { reply_count: 1 }), channel_id: "c1", channel_name: "ops", channel_kind: "public", unread_replies: 0, mentioned: false, latest_replies: [msg("x1", "ag", "Holnap reggel.", { thread_root_id: "r1" })] }],
        });
      }
      return json({ items, unread_count: 1 });
    }),
  );
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  qc.setQueryData(identityKeys.session, { actor: me, csrf_token: "" });
  qc.setQueryData(identityKeys.actors, new Map([[me.id, me], [agent.id, agent]]));
  render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <MemoryRouter initialEntries={["/activity"]}>
          <Routes>
            <Route path="*" element={<><ActivityPage /><Where /></>} />
          </Routes>
        </MemoryRouter>
      </TooltipProvider>
    </QueryClientProvider>,
  );
  await screen.findByText("@backend megemlített");
  expect(screen.queryByRole("button", { name: /Mind olvasottnak/ })).toBeNull();
  expect(screen.queryByRole("radio", { name: "Szálválasz" })).toBeNull();
  fireEvent.click(screen.getByRole("radio", { name: "Szálak" }));
  expect(await screen.findByText("Holnap reggel.")).toBeTruthy();
  expect(screen.getByText("Mikor deployolunk?")).toBeTruthy();
  expect(screen.getByTestId("where").textContent).toBe("/activity?view=threads");
  vi.unstubAllGlobals();
});
