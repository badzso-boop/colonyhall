// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import type { Schemas } from "@/shared/api";
import { identityKeys, type Actor } from "@/features/identity";
import { useToasts } from "@/shared/ui";
import { conversationKeys } from "../api";
import ArchivedPage from "./ArchivedPage";

const me = { id: "me", kind: "human", handle: "norbi", display_name: "Norbi", role: "member", state: "active", created_at: "" } as Actor;
const anna = { ...me, id: "anna", handle: "anna", display_name: "Anna" } as Actor;
const ch = (id: string, kind: Schemas["Channel"]["kind"], name: string, members: string[], archivedAt?: string): Schemas["Channel"] =>
  ({ id, kind, name, is_member: true, unread: 0, mentions: 0, member_ids: members, ...(archivedAt ? { member_archived_at: archivedAt } : {}) }) as Schemas["Channel"];
const channels = [
  ch("c1", "public", "general", ["me", "anna"]),
  ch("c2", "public", "old-project", ["me", "anna"], "2026-11-01T10:00:00Z"),
  ch("d1", "dm", "dm-x", ["me", "anna"], "2026-11-02T10:00:00Z"),
];

function Where() {
  const l = useLocation();
  return <p data-testid="where">{l.pathname + l.search}</p>;
}

function setup(path = "/archived") {
  const calls: string[] = [];
  // The server's state: unarchiving takes the mark off.
  let current = channels;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req = input instanceof Request ? input : new Request(new URL(input, "http://localhost"), init);
      const u = new URL(req.url);
      calls.push(`${req.method} ${u.pathname}${u.search}`);
      const m = u.pathname.match(/\/channels\/(\w+)\/member-archive$/);
      if (req.method === "DELETE" && m) {
        current = current.map((c) => (c.id === m[1] ? { ...c, member_archived_at: undefined } : c));
        return Response.json(current.find((c) => c.id === m[1]));
      }
      return Response.json({ channels: current });
    }),
  );
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  qc.setQueryData(identityKeys.actors, new Map([me, anna].map((a) => [a.id, a])));
  qc.setQueryData(identityKeys.session, { actor: me, csrf_token: "x" });
  qc.setQueryData(conversationKeys.channels, channels);
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/archived" element={<ArchivedPage />} />
        </Routes>
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { calls, qc };
}

afterEach(() => {
  vi.unstubAllGlobals();
  useToasts.setState({ items: [] });
});

test("lists only the conversations the viewer archived, each opening read-only by link", async () => {
  setup();
  expect(await screen.findByText("Anna")).toBeTruthy();
  expect(screen.getByText("#old-project")).toBeTruthy();
  expect(screen.queryByText("#general")).toBeNull();
  expect(screen.getByRole("link", { name: /old-project/ }).getAttribute("href")).toBe("/c/c2");
});

test("the filter keeps to the kind and is in the URL", async () => {
  setup("/archived?kind=channels");
  expect(await screen.findByText("#old-project")).toBeTruthy();
  expect(screen.queryByText("Anna")).toBeNull();
  fireEvent.mouseDown(screen.getByRole("tab", { name: "Közvetlen üzenetek" }));
  await waitFor(() => expect(screen.getByTestId("where").textContent).toBe("/archived?kind=dms"));
  expect(await screen.findByText("Anna")).toBeTruthy();
  expect(screen.queryByText("#old-project")).toBeNull();
});

test("unarchiving calls the viewer's own archive endpoint and takes it off the view", async () => {
  const { calls, qc } = setup("/archived?kind=channels");
  fireEvent.click(await screen.findByRole("button", { name: "Visszaállítás" }));
  await waitFor(() => expect(calls).toContain("DELETE /api/v1/channels/c2/member-archive"));
  await waitFor(() => expect(qc.getQueryData<Schemas["Channel"][]>(conversationKeys.channels)?.find((c) => c.id === "c2")?.member_archived_at).toBeUndefined());
  expect(await screen.findByText("Nincs archivált beszélgetésed")).toBeTruthy();
});
