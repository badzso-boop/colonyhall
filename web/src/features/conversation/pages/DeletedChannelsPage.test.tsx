// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import DeletedChannelsPage from "./DeletedChannelsPage";

afterEach(() => vi.unstubAllGlobals());

const admin = { id: "u1", kind: "human", handle: "norbi", display_name: "Norbi", role: "admin", state: "active", created_at: "" };

test("issue 131: Audit lists the deleted channels and restores one", async () => {
  const calls = stubApi(({ method, path, query }) => {
    if (path === "/auth/session") return json({ actor: admin, csrf_token: "x" });
    if (method === "GET" && path === "/channels" && query?.get("deleted") === "true")
      return json({ channels: [{ id: "c9", kind: "public", name: "old-room", is_member: false, unread: 0, mentions: 0, archived_at: "2026-12-21T10:00:00Z", deleted_at: "2026-12-21T10:00:00Z" }] });
    if (method === "POST" && path === "/channels/c9/restore")
      return json({ id: "c9", kind: "public", name: "old-room", is_member: false, unread: 0, mentions: 0, archived_at: "2026-12-21T10:00:00Z" });
    return undefined;
  });
  renderWithProviders(<DeletedChannelsPage />);
  expect(await screen.findByText("old-room")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Visszaállítás" }));
  await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/channels/c9/restore")).toBe(true));
});
