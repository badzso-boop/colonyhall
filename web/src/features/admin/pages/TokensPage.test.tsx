// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { Schemas } from "@/shared/api";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import TokensPage from "./TokensPage";

type Actor = Schemas["Actor"];
type Token = Schemas["Token"];
const actor = (id: string, role: Actor["role"], kind: Actor["kind"] = "human"): Actor => ({ id, kind, handle: id, display_name: id, role, state: "active", created_at: "" });
const token = (id: string, actorId: string, extra: Partial<Token> = {}): Token => ({ id, actor_id: actorId, label: id, created_at: "2026-11-01T10:00:00Z", ...extra });

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

function fakeApi(me: Actor) {
  const tokens: Record<string, Token[]> = {
    [me.id]: [token("laptop", me.id, { prefix: "col_ab12", last_used_at: "2026-11-30T09:00:00Z" }), token("regi", me.id, { revoked_at: "2026-11-02T10:00:00Z" })],
    bot: [token("bot-key", "bot")],
  };
  let n = 0;
  return stubApi(({ method, path, body }) => {
    if (path === "/auth/session") return json({ actor: me, csrf_token: "x" });
    if (path === "/actors") return json({ actors: [me, actor("bot", "member", "agent")] });
    const m = /^\/actors\/([^/]+)\/tokens$/.exec(path);
    if (m && method === "GET") return json({ tokens: tokens[m[1]!] ?? [] });
    if (m && method === "POST") {
      const tok = token(`new-${++n}`, m[1]!, { label: (body as { label: string }).label });
      tokens[m[1]!] = [tok, ...(tokens[m[1]!] ?? [])];
      return json({ token: tok, secret: `col_secret_${n}` }, 201);
    }
    if (method === "DELETE" && path.startsWith("/tokens/")) return new Response(null, { status: 204 });
    return undefined;
  });
}

test("an admin lists their tokens, issues one and sees its secret once", async () => {
  const calls = fakeApi(actor("adminka", "admin"));
  renderWithProviders(<TokensPage />);
  expect(await screen.findByText("laptop")).toBeTruthy();
  expect(screen.getByText("col_ab12…")).toBeTruthy();
  expect(screen.getByText("Visszavonva")).toBeTruthy();
  expect(screen.queryByText("Tulajdonosi kulcs cseréje")).toBeNull(); // the owner's wizard only

  fireEvent.click(screen.getByRole("button", { name: "Új token" }));
  const dialog = await screen.findByRole("dialog");
  const issue = within(dialog).getByRole("button", { name: "Létrehozás" }) as HTMLButtonElement;
  expect(issue.disabled).toBe(true);
  fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: "  ci  " } });
  fireEvent.click(issue);
  expect(await within(dialog).findByText("col_secret_1")).toBeTruthy();
  expect(calls.find((c) => c.method === "POST")?.body).toEqual({ label: "ci" });
});

test("revoking a token asks first, then deletes it", async () => {
  const calls = fakeApi(actor("adminka", "admin"));
  renderWithProviders(<TokensPage />);
  fireEvent.click(await screen.findByRole("button", { name: "Visszavonás" }));
  const dialog = await screen.findByRole("dialog", { name: "Visszavonod: laptop?" });
  fireEvent.click(within(dialog).getByRole("button", { name: "Visszavonás" }));
  await waitFor(() => expect(calls.some((c) => c.method === "DELETE" && c.path === "/tokens/laptop")).toBe(true));
});

test("another actor's tokens show after picking them", async () => {
  fakeApi(actor("adminka", "admin"));
  renderWithProviders(<TokensPage />);
  const pick = await screen.findByRole("combobox", { name: "Válassz szereplőt" });
  await waitFor(() => expect(within(pick).getByRole("option", { name: "@bot" })).toBeTruthy());
  fireEvent.change(pick, { target: { value: "bot" } });
  expect(await screen.findByText("bot-key")).toBeTruthy();
});

test("the owner's key rotation: a new key, the places, then the old key revoked", async () => {
  const calls = fakeApi(actor("norbi", "owner"));
  renderWithProviders(<TokensPage />);
  fireEvent.click(await screen.findByRole("button", { name: "Csere indítása" }));
  const wizard = screen.getByRole("region", { name: "Tulajdonosi kulcs cseréje" });
  const next = () => within(wizard).getByRole("button", { name: "Tovább" }) as HTMLButtonElement;
  expect(next().disabled).toBe(true);
  fireEvent.click(within(wizard).getByRole("button", { name: "Új kulcs létrehozása" }));
  expect(await within(wizard).findByText("col_secret_1")).toBeTruthy();
  expect((calls.find((c) => c.method === "POST")?.body as { label: string }).label).toMatch(/^owner-\d{4}-\d{2}-\d{2}$/);
  fireEvent.click(within(wizard).getByRole("checkbox"));
  await waitFor(() => expect(next().disabled).toBe(false));
  fireEvent.click(next());

  expect(await within(wizard).findByText(".env fájlok")).toBeTruthy();
  fireEvent.click(within(wizard).getAllByRole("checkbox")[0]!);
  fireEvent.click(next());

  // Step 3 offers the old, unrevoked key, never the new one.
  const revoke = await within(wizard).findByRole("button", { name: "Visszavonás" });
  expect(within(wizard).queryByText("new-1")).toBeNull();
  fireEvent.click(revoke);
  const dialog = await screen.findByRole("dialog");
  fireEvent.click(within(dialog).getByRole("button", { name: "Visszavonás" }));
  await waitFor(() => expect(calls.some((c) => c.method === "DELETE" && c.path === "/tokens/laptop")).toBe(true));
  fireEvent.click(within(wizard).getByRole("button", { name: "Befejezés" }));
  expect(await screen.findByText("A legutóbbi csere befejeződött. Bármikor indíthatsz újat.")).toBeTruthy();
});
