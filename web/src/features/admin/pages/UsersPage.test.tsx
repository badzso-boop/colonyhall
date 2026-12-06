// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { Schemas } from "@/shared/api";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import UsersPage from "./UsersPage";

type Actor = Schemas["Actor"];
const actor = (id: string, role: Actor["role"], extra: Partial<Actor> = {}): Actor => ({ id, kind: "human", handle: id, display_name: id, role, state: "active", created_at: "", ...extra });

afterEach(() => vi.unstubAllGlobals());

function fakeApi(me: Actor) {
  return stubApi(({ method, path }) => {
    if (path === "/auth/session") return json({ actor: me, csrf_token: "x" });
    if (method === "GET" && path === "/admin/users")
      return json({
        users: [
          { actor: me, active_sessions: 1, last_active_at: "2026-11-30T10:00:00Z" },
          { actor: actor("kollega", "member", { display_name: "Kolléga" }), active_sessions: 0, last_login_at: "2026-11-29T08:00:00Z" },
          { actor: actor("regi", "admin", { state: "stopped" }), active_sessions: 0 },
        ],
      });
    if (method === "POST" && path === "/actors") return json(actor("uj", "member"), 201);
    return undefined;
  });
}

test("only the owner sees the users", async () => {
  fakeApi(actor("adminka", "admin"));
  renderWithProviders(<UsersPage />);
  expect(await screen.findByText("Csak a tulajdonos számára érhető el.")).toBeTruthy();
  expect(screen.queryByRole("table")).toBeNull();
});

test("the owner lists the users and acts on the others, not on themself", async () => {
  fakeApi(actor("norbi", "owner"));
  renderWithProviders(<UsersPage />);
  const table = await screen.findByRole("table");
  const rows = within(table).getAllByRole("row");
  expect(rows).toHaveLength(4); // header + 3
  expect(within(rows[1]!).getByText("te")).toBeTruthy();
  expect(within(rows[2]!).getByText("Kolléga")).toBeTruthy();
  expect(within(rows[2]!).getByText("soha")).toBeTruthy();
  expect(within(rows[3]!).getByText("Letiltva")).toBeTruthy();
  expect(within(rows[3]!).getByRole("button", { name: "Engedélyezés" })).toBeTruthy();
  expect(within(rows[2]!).getByRole("button", { name: "Letiltás" })).toBeTruthy();
});

test("a new user needs a valid handle and a long enough password, then shows the password once", async () => {
  const calls = fakeApi(actor("norbi", "owner"));
  renderWithProviders(<UsersPage />);
  fireEvent.click(await screen.findByRole("button", { name: "Új felhasználó" }));
  const dialog = await screen.findByRole("dialog");
  const create = within(dialog).getByRole("button", { name: "Létrehozás" });
  fireEvent.change(within(dialog).getByLabelText(/^Felhasználónév/), { target: { value: "Uj" } });
  fireEvent.change(within(dialog).getByLabelText("Jelszó"), { target: { value: "rovid" } });
  expect((create as HTMLButtonElement).disabled).toBe(true);
  fireEvent.click(within(dialog).getByRole("button", { name: "Generálás" }));
  const password = (within(dialog).getByLabelText("Jelszó") as HTMLInputElement).value;
  expect(password.length).toBeGreaterThanOrEqual(12);
  expect((create as HTMLButtonElement).disabled).toBe(false);
  fireEvent.click(create);
  await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/actors")).toBe(true));
  const sent = calls.find((c) => c.method === "POST" && c.path === "/actors")!.body as Record<string, string>;
  expect(sent).toMatchObject({ kind: "human", handle: "uj", role: "member", password });
  expect(await within(dialog).findByText(/@uj létrejött/)).toBeTruthy();
});

test("the role, password and state dialogs send their change", async () => {
  const calls = fakeApi(actor("norbi", "owner"));
  renderWithProviders(<UsersPage />);
  const table = await screen.findByRole("table");
  const kollega = within(table).getAllByRole("row")[2]!;

  fireEvent.click(within(kollega).getByRole("button", { name: "Szerepkör" }));
  let dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByRole("combobox"), { target: { value: "admin" } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Mentés" }));
  await waitFor(() => expect(calls.some((c) => c.method === "PUT" && c.path === "/actors/kollega/role")).toBe(true));
  expect(calls.find((c) => c.path === "/actors/kollega/role")!.body).toEqual({ role: "admin" });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

  fireEvent.click(within(kollega).getByRole("button", { name: "Jelszó visszaállítása" }));
  dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByLabelText("Jelszó"), { target: { value: "egy-eleg-hosszu-jelszo" } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Jelszó visszaállítása" }));
  await waitFor(() => expect(calls.some((c) => c.method === "PUT" && c.path === "/actors/kollega/password")).toBe(true));
  fireEvent.click(await within(dialog).findByRole("button", { name: "Kész" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

  fireEvent.click(within(kollega).getByRole("button", { name: "Letiltás" }));
  dialog = await screen.findByRole("dialog");
  fireEvent.click(within(dialog).getByRole("button", { name: "Letiltás" }));
  await waitFor(() => expect(calls.find((c) => c.method === "PUT" && c.path === "/actors/kollega/state")?.body).toEqual({ state: "stopped" }));
});
