// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation, useNavigate } from "react-router";
import { dispatch } from "@/shared/api";
import { conversationKeys } from "@/features/conversation";
import { identityKeys } from "@/features/identity";
import { useNotifications } from "../store";
import { MessageNotifications } from "./MessageNotifications";

const me = { id: "me", kind: "human", handle: "norbi", display_name: "Norbi", role: "owner", state: "active", created_at: "" };
const agent = { id: "ag", kind: "agent", handle: "backend", display_name: "Backend", role: "member", state: "active", created_at: "" };
const channels = [
  { id: "c1", name: "general", kind: "public", is_member: true, unread: 0, mentions: 0 },
  { id: "d1", name: "dm-x", kind: "dm", is_member: true, unread: 0, mentions: 0, member_ids: ["me", "ag"] },
];

function Where() {
  const l = useLocation();
  const navigate = useNavigate();
  return (
    <>
      <p data-testid="where">{l.pathname + l.search}</p>
      <button type="button" onClick={() => void navigate(-1)}>
        back
      </button>
    </>
  );
}

function message(id: string, channel: string, body: string, mentions: string[] = []) {
  dispatch({
    type: "event",
    seq: 1,
    event_type: "message.created",
    actor_id: "ag",
    at: "",
    data: { message_id: id, channel_id: channel, author_id: "ag", kind: "text", body, mentions, created_at: new Date().toISOString() },
  });
}

function setup(start: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  qc.setQueryData(identityKeys.session, { actor: me, csrf_token: "x" });
  qc.setQueryData(identityKeys.actors, new Map([me, agent].map((a) => [a.id, a])));
  qc.setQueryData(conversationKeys.channels, channels);
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[start]}>
        <MessageNotifications />
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => useNotifications.setState({ items: [] }));

test("an agent's DM pops a card; clicking it opens the message, and back returns to the previous chat", async () => {
  setup("/c/c1");
  act(() => message("m1", "d1", "**Kész** a PR"));
  const card = await screen.findByRole("button", { name: /Backend.*Kész a PR/ });
  fireEvent.click(card);
  expect(screen.getByTestId("where").textContent).toBe("/c/d1?msg=m1");
  expect(screen.queryByText(/Kész a PR/)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "back" }));
  expect(screen.getByTestId("where").textContent).toBe("/c/c1");
});

test("a channel message without a mention, and a message in the open conversation, stay quiet", () => {
  setup("/c/d1");
  act(() => {
    message("m2", "c1", "csak szólok");
    message("m3", "d1", "itt vagy");
  });
  expect(useNotifications.getState().items).toEqual([]);
  act(() => message("m4", "c1", "@norbi nézd", ["me"]));
  expect(useNotifications.getState().items.map((n) => n.id)).toEqual(["m4"]);
});
