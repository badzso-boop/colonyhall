// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { App } from "./App";

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

const session = {
  actor: { id: "11111111-1111-1111-1111-111111111111", kind: "human", handle: "norbi", display_name: "Norbi", role: "owner", state: "active", created_at: "2026-10-30T00:00:00Z" },
  csrf_token: "csrf",
};

class NoopSocket {
  readyState = 0;
  onopen = null;
  onmessage = null;
  onclose = null;
  send() {}
  close() {}
}

beforeEach(() => vi.stubGlobal("WebSocket", NoopSocket));
afterEach(() => vi.unstubAllGlobals());

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  );
}

test("without a session, the app goes to /login and returns after signing in", async () => {
  let signedIn = false;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const path = new URL(req.url).pathname;
      if (path.endsWith("/auth/session")) return signedIn ? json(session) : json({ title: "Unauthorized" }, 401);
      if (path.endsWith("/actors")) return json({ actors: [session.actor] });
      if (path.endsWith("/channels")) return json({ channels: [] });
      if (path.endsWith("/sidebar/sections")) return json({ sections: [] });
      if (path.endsWith("/questions")) return json({ questions: [] });
      if (path.endsWith("/auth/login")) {
        const body = await req.json();
        if (body.handle !== "norbi" || body.password !== "jo") return json({ title: "Unauthorized" }, 401);
        signedIn = true;
        return json(session);
      }
      return json({});
    }),
  );
  renderAt("/c/abc");
  expect(await screen.findByRole("heading", { name: "Belépés" })).toBeTruthy();

  fireEvent.change(screen.getByLabelText("Felhasználónév"), { target: { value: "@Norbi" } });
  fireEvent.change(screen.getByLabelText("Jelszó"), { target: { value: "rossz" } });
  fireEvent.click(screen.getByRole("button", { name: "Belépés" }));
  expect(await screen.findByRole("alert")).toHaveProperty("textContent", "Hibás felhasználónév vagy jelszó.");

  fireEvent.change(screen.getByLabelText("Jelszó"), { target: { value: "jo" } });
  fireEvent.click(screen.getByRole("button", { name: "Belépés" }));
  await waitFor(() => expect(screen.queryByRole("heading", { name: "Belépés" })).toBeNull());
  // The shell: the user menu in the header and the home screen.
  expect(await screen.findByRole("button", { name: "Felhasználói menü" })).toBeTruthy();
  expect(await screen.findByText("Válassz egy beszélgetést")).toBeTruthy();
});

test("the style guide is public", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => json({ title: "Unauthorized" }, 401)));
  renderAt("/design");
  expect(await screen.findByRole("heading", { name: "Design system" })).toBeTruthy();
});

test("Ctrl+K opens the palette and ? the shortcut help with the registered shortcuts", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const path = new URL(req.url).pathname;
      if (path.endsWith("/auth/session")) return json(session);
      if (path.endsWith("/actors")) return json({ actors: [session.actor] });
      if (path.endsWith("/channels")) return json({ channels: [] });
      if (path.endsWith("/sidebar/sections")) return json({ sections: [] });
      if (path.endsWith("/questions")) return json({ questions: [] });
      return json({});
    }),
  );
  renderAt("/");
  await screen.findByRole("button", { name: "Felhasználói menü" });
  fireEvent.keyDown(window, { key: "k", ctrlKey: true });
  expect(await screen.findByRole("dialog", { name: "Parancspaletta" })).toBeTruthy();
  fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  fireEvent.keyDown(window, { key: "?", shiftKey: true });
  const help = await screen.findByRole("dialog", { name: "Billentyűparancsok" });
  expect(help.textContent).toContain("Parancspaletta megnyitása");
  expect(help.textContent).toContain("Következő olvasatlan beszélgetés");
  // The overlay state is global: leave nothing open for the next test.
  fireEvent.keyDown(help, { key: "Escape" });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

test("Settings in the profile menu opens /settings, where a sidebar page is switched off on the server", async () => {
  let hidden: string[] = [];
  const puts: string[][] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const path = new URL(req.url).pathname;
      if (path.endsWith("/auth/session")) return json(session);
      if (path.endsWith("/actors")) return json({ actors: [session.actor] });
      if (path.endsWith("/channels")) return json({ channels: [] });
      if (path.endsWith("/sidebar/sections")) return json({ sections: [] });
      if (path.endsWith("/sidebar/preferences")) {
        if (req.method === "PUT") {
          hidden = (await req.json()).hidden_pages;
          puts.push(hidden);
        }
        return json({ hidden_pages: hidden });
      }
      if (path.endsWith("/questions")) return json({ questions: [] });
      return json({});
    }),
  );
  renderAt("/");
  const sidebar = await screen.findByRole("complementary", { name: "Oldalsáv" });
  const tasksLink = await within(sidebar).findByRole("link", { name: "Feladatok" });
  // The pages come after the conversations.
  const conversations = within(sidebar).getByRole("navigation");
  expect(conversations.compareDocumentPosition(tasksLink) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

  // Issue 127: Settings is in the profile picture's menu, not a header button.
  expect(screen.queryByRole("button", { name: "Beállítások" })).toBeNull();
  fireEvent.pointerDown(screen.getByRole("button", { name: "Felhasználói menü" }), { button: 0, ctrlKey: false, pointerType: "mouse" });
  fireEvent.click(await screen.findByRole("menuitem", { name: "Beállítások" }));
  expect(await screen.findByRole("heading", { name: "Oldalsáv" }, { timeout: 5000 })).toBeTruthy();
  fireEvent.click(screen.getByRole("switch", { name: "Feladatok" }));
  await waitFor(() => expect(within(sidebar).queryByRole("link", { name: "Feladatok" })).toBeNull());
  expect(within(sidebar).getByRole("link", { name: "Naptár" })).toBeTruthy();
  await waitFor(() => expect(puts).toEqual([["tasks"]]));

  fireEvent.click(screen.getByRole("button", { name: "Mindet mutat" }));
  expect(await within(sidebar).findByRole("link", { name: "Feladatok" })).toBeTruthy();
  await waitFor(() => expect(puts).toEqual([["tasks"], []]));
});

test("Settings allows switching Focus landing view and Home honors default_view=focus", async () => {
  let focusEnabled = true;
  let defaultView = "channels";
  vi.stubGlobal(
    "fetch",
    vi.fn(async (req: Request) => {
      const path = new URL(req.url).pathname;
      if (path.endsWith("/version")) return json({ version: "dev", features: { focus: true } });
      if (path.endsWith("/auth/session")) return json(session);
      if (path.endsWith("/actors")) return json({ actors: [session.actor] });
      if (path.endsWith("/channels")) return json({ channels: [] });
      if (path.endsWith("/sidebar/sections")) return json({ sections: [] });
      if (path.endsWith("/sidebar/preferences")) {
        if (req.method === "PUT") {
          const body = await req.json();
          if (typeof body.focus_enabled === "boolean") focusEnabled = body.focus_enabled;
          if (typeof body.default_view === "string") defaultView = body.default_view;
        }
        return json({ hidden_pages: [], focus_enabled: focusEnabled, default_view: defaultView });
      }
      if (path.endsWith("/plans")) return json({ plans: [] });
      if (path.endsWith("/focus/attention")) return json({ items: [] });
      if (path.endsWith("/questions")) return json({ questions: [] });
      return json({});
    }),
  );

  renderAt("/settings");
  const select = (await screen.findByLabelText("Alapértelmezett nézet")) as HTMLSelectElement;
  expect(select.value).toBe("channels");
  fireEvent.change(select, { target: { value: "focus" } });
  await waitFor(() => expect(defaultView).toBe("focus"));

  cleanup();
  renderAt("/");
  expect((await screen.findAllByRole("button", { name: "Új terv" }, { timeout: 5000 })).length).toBeGreaterThanOrEqual(1);
});
