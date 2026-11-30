// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter, Route, Routes, useLocation } from "react-router";
import { conversationKeys } from "@/features/conversation";
import { identityKeys } from "@/features/identity";
import type { Schemas } from "@/shared/api";
import { useThreadHost } from "@/shared/panes";
import SplitPage from "./SplitPage";
import { LAST_KEY, LOOKS_KEY, PRESETS_KEY, focusColumn } from "./useSplit";

// The columns' content is the conversation feature's; here only the frame is under test.
vi.mock("@/features/conversation", async (orig) => ({
  ...(await orig<typeof import("@/features/conversation")>()),
  ConversationView: function FakeConversation({ channelId, headerExtra }: { channelId: string; headerExtra?: ReactNode }) {
    const host = useThreadHost();
    return (
      <div data-testid={`conv-${channelId}`}>
        <button type="button" onClick={() => host.open(`t-${channelId}`)}>
          open thread {channelId}
        </button>
        {headerExtra}
      </div>
    );
  },
  ThreadPane: function FakeThread({ rootId }: { rootId: string }) {
    const host = useThreadHost();
    return (
      <div>
        <button type="button" data-testid={`thread-${rootId}`} onClick={() => host.close(rootId)}>
          close {rootId}
        </button>
        {host.actions?.(rootId)}
      </div>
    );
  },
}));

const json = (b: unknown) => new Response(JSON.stringify(b), { headers: { "Content-Type": "application/json" } });
const me = { id: "me", kind: "human", handle: "norbi", display_name: "Norbi", role: "member", state: "active", created_at: "2026-10-30T00:00:00Z" };
const channel = (id: string, name: string) => ({ id, kind: "public", name, is_member: true, unread: 0, mentions: 0, member_ids: ["me"] }) as Schemas["Channel"];

function Where() {
  const l = useLocation();
  return <p data-testid="where">{l.pathname + l.search}</p>;
}

function setup(url: string) {
  vi.stubGlobal("fetch", vi.fn(async () => json({})));
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  qc.setQueryData(conversationKeys.channels, [channel("c1", "homelab"), channel("c2", "colonyhall-dev"), channel("c3", "random")]);
  qc.setQueryData(conversationKeys.sections, []);
  qc.setQueryData(identityKeys.actors, new Map([[me.id, me]]));
  qc.setQueryData(identityKeys.session, { actor: me, csrf_token: "" });
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <Routes>
          <Route
            path="*"
            element={
              <>
                <SplitPage />
                <Where />
              </>
            }
          />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const where = () => decodeURIComponent(screen.getByTestId("where").textContent ?? "");

beforeEach(() => act(() => focusColumn(0)));
afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

test("without a layout in the address it reopens the last one, else two empty columns", () => {
  localStorage.setItem(LAST_KEY, JSON.stringify("c2~c1"));
  setup("/split");
  expect(where()).toBe("/split?cols=c2~c1");
  expect(screen.getByTestId("conv-c2")).toBeTruthy();
  expect(screen.getByTestId("conv-c1")).toBeTruthy();
});

test("an empty column picks its conversation; the one already shown is not offered", () => {
  setup("/split?cols=c1~");
  const picker = screen.getByRole("region", { name: "Üres oszlop" });
  expect((within(picker).getByRole("button", { name: /homelab/ }) as HTMLButtonElement).disabled).toBe(true);
  fireEvent.click(within(picker).getByRole("button", { name: /colonyhall-dev/ }));
  expect(where()).toBe("/split?cols=c1~c2");
  expect(localStorage.getItem(LAST_KEY)).toBe(JSON.stringify("c1~c2"));
});

test("threads open in their own column and close there", () => {
  setup("/split?cols=c1~c2");
  fireEvent.click(screen.getByRole("button", { name: "open thread c2" }));
  expect(where()).toBe("/split?cols=c1~c2.t-c2");
  fireEvent.click(screen.getByTestId("thread-t-c2"));
  expect(where()).toBe("/split?cols=c1~c2");
});

test("a layout is saved by name, loaded and deleted from the bar", () => {
  setup("/split?cols=c1~c2");
  fireEvent.click(screen.getByRole("button", { name: "Elrendezés mentése" }));
  fireEvent.change(screen.getByLabelText("Az elrendezés neve"), { target: { value: "homelab + dev" } });
  fireEvent.submit(screen.getByLabelText("Az elrendezés neve").closest("form")!);
  expect(JSON.parse(localStorage.getItem(PRESETS_KEY)!)).toEqual([{ name: "homelab + dev", cols: "c1~c2" }]);
  const chip = screen.getByRole("button", { name: "homelab + dev" });
  expect(chip.getAttribute("aria-pressed")).toBe("true");
  fireEvent.click(screen.getByRole("button", { name: "Oszlop hozzáadása" }));
  expect(where()).toBe("/split?cols=c1~c2~");
  expect(chip.getAttribute("aria-pressed")).toBe("false");
  fireEvent.click(chip);
  expect(where()).toBe("/split?cols=c1~c2");
  fireEvent.click(screen.getByRole("button", { name: "„homelab + dev” elrendezés törlése" }));
  expect(JSON.parse(localStorage.getItem(PRESETS_KEY)!)).toEqual([]);
});

test("with two columns a thread opens beside its conversation; its edge sets the width, remembered per conversation", () => {
  setup("/split?cols=c1~c2");
  fireEvent.click(screen.getByRole("button", { name: "open thread c1" }));
  const column = screen.getByRole("region", { name: "homelab" });
  expect(column.dataset.mode).toBe("side");
  expect(within(column).getByTestId("conv-c1")).toBeTruthy();
  expect(within(column).getByTestId("thread-t-c1")).toBeTruthy();
  const edge = within(column).getByRole("separator", { name: "A szál szélessége" });
  expect(edge.getAttribute("aria-valuenow")).toBe("40");
  fireEvent.keyDown(edge, { key: "ArrowLeft" });
  expect(edge.getAttribute("aria-valuenow")).toBe("45");
  expect(JSON.parse(localStorage.getItem(LOOKS_KEY)!)).toEqual({ c1: { share: 0.45 } });
  fireEvent.doubleClick(edge);
  expect(edge.getAttribute("aria-valuenow")).toBe("40");
});

test("with three columns a thread takes the whole column; back to the conversation and side by side again", () => {
  setup("/split?cols=c1~c2~c3");
  fireEvent.click(screen.getByRole("button", { name: "open thread c2" }));
  const column = screen.getByRole("region", { name: "colonyhall-dev" });
  expect(column.dataset.mode).toBe("full");
  const conv = within(column).getByTestId("conv-c2").parentElement!;
  const thread = within(column).getByTestId("thread-t-c2").parentElement!.parentElement!;
  expect(conv.hidden).toBe(true);
  expect(thread.hidden).toBe(false);
  // The tabs switch between the conversation and its thread, the thread stays open.
  fireEvent.click(within(column).getByRole("tab", { name: "colonyhall-dev" }));
  expect(conv.hidden).toBe(false);
  expect(thread.hidden).toBe(true);
  expect(where()).toBe("/split?cols=c1~c2.t-c2~c3");
  fireEvent.click(within(column).getByRole("tab", { name: "Szál" }));
  expect(thread.hidden).toBe(false);
  fireEvent.click(within(column).getByRole("button", { name: "Vissza a beszélgetésbe" }));
  expect(conv.hidden).toBe(false);
  fireEvent.click(within(column).getByRole("tab", { name: "Szál" }));
  // One column can still show its thread beside the conversation.
  fireEvent.click(within(column).getByRole("button", { name: "Egymás mellé a beszélgetéssel" }));
  expect(column.dataset.mode).toBe("side");
  expect(within(column).queryByRole("tablist")).toBeNull();
  expect(JSON.parse(localStorage.getItem(LOOKS_KEY)!)).toEqual({ c2: { mode: "side" } });
  expect(screen.getByRole("region", { name: "homelab" }).dataset.mode).toBeUndefined();
  // And back over the whole column from the menu.
  fireEvent.keyDown(within(column).getByRole("button", { name: "Oszlop műveletei" }), { key: "Enter" });
  fireEvent.click(screen.getByRole("menuitem", { name: "Szálak teljes oszlopban" }));
  expect(column.dataset.mode).toBe("full");
});

test("a column gets a colour of its own, shown on its top edge", () => {
  setup("/split?cols=c1~c2");
  const column = screen.getByRole("region", { name: "colonyhall-dev" });
  expect(within(column).queryByTestId("column-bar")).toBeNull();
  fireEvent.keyDown(within(column).getByRole("button", { name: "Oszlop műveletei" }), { key: "Enter" });
  fireEvent.keyDown(screen.getByRole("menuitem", { name: "Oszlop színe" }), { key: "ArrowRight" });
  fireEvent.click(screen.getByRole("menuitemradio", { name: "kék" }));
  expect(JSON.parse(localStorage.getItem(LOOKS_KEY)!)).toEqual({ c2: { hue: "blue" } });
  expect(within(column).getByTestId("column-bar")).toBeTruthy();
  expect(column.style.getPropertyValue("--col")).toBe("var(--color-hue-blue-solid)");
  // The focused column is marked even without a colour.
  const other = screen.getByRole("region", { name: "homelab" });
  expect(within(other).queryByTestId("column-bar")).toBeNull();
  fireEvent.pointerDown(other);
  expect(within(other).getByTestId("column-bar")).toBeTruthy();
});
