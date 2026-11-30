// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useToasts } from "@/shared/ui";
import { conversationKeys } from "../api";
import type { Channel } from "../model";
import { MemberArchivedBar } from "./ChannelHeader";

const archived = { id: "d1", kind: "dm", name: "dm-x", is_member: true, unread: 0, mentions: 0, member_archived_at: "2026-11-01T10:00:00Z" } as Channel;

afterEach(() => {
  vi.unstubAllGlobals();
  useToasts.setState({ items: [] });
});

test("in place of the composer: says it is read-only for the viewer only, and unarchives it for them", async () => {
  const calls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req = input instanceof Request ? input : new Request(new URL(input, "http://localhost"), init);
      calls.push(`${req.method} ${new URL(req.url).pathname}`);
      if (req.method === "DELETE") return Response.json({ ...archived, member_archived_at: undefined });
      return Response.json({ channels: [{ ...archived, member_archived_at: undefined }] });
    }),
  );
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  qc.setQueryData(conversationKeys.channels, [archived]);
  render(
    <QueryClientProvider client={qc}>
      <MemberArchivedBar channel={archived} title="Anna" />
    </QueryClientProvider>,
  );
  expect(screen.getByRole("status").textContent).toContain("neked csak olvasható");
  expect(screen.queryByRole("textbox")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Visszaállítás" }));
  await waitFor(() => expect(calls).toContain("DELETE /api/v1/channels/d1/member-archive"));
  await waitFor(() => expect(qc.getQueryData<Channel[]>(conversationKeys.channels)?.[0]?.member_archived_at).toBeUndefined());
  expect(useToasts.getState().items.some((i) => i.text === "Visszaállítva: Anna")).toBe(true);
});
