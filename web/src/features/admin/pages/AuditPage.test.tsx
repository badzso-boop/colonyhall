// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { Schemas } from "@/shared/api";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import AuditPage from "./AuditPage";

type Actor = Schemas["Actor"];
type Entry = Schemas["AuditEntry"];
const actor = (id: string, role: Actor["role"]): Actor => ({ id, kind: "human", handle: id, display_name: id, role, state: "active", created_at: "" });
const entry = (seq: number, extra: Partial<Entry>): Entry => ({ seq, actor_id: "norbi", action: "actor.created", target_type: "actor", target_id: "kollega", payload: {}, at: "2026-11-30T10:00:00Z", ...extra });

afterEach(() => vi.unstubAllGlobals());

function fakeApi(verify: Schemas["AuditVerify"]) {
  const me = actor("norbi", "owner");
  // 50 entries make a full page, so a second one is offered.
  const first = Array.from({ length: 50 }, (_, i) =>
    entry(100 - i, i === 0 ? { action: "channel.archived", target_type: "channel", target_id: "ch1", payload: { reason: "old" } } : i === 1 ? { actor_id: "ghost", target_type: "run", target_id: "0123456789abcdef" } : {}),
  );
  return stubApi(({ path, query }) => {
    if (path === "/auth/session") return json({ actor: me, csrf_token: "x" });
    if (path === "/actors") return json({ actors: [me, actor("kollega", "member")] });
    if (path === "/channels") return json({ channels: [{ id: "ch1", name: "general", kind: "public", created_at: "" }] });
    if (path === "/admin/audit/actions") return json({ actions: ["actor.created", "channel.archived"] });
    if (path === "/admin/audit/verify") return json(verify);
    if (path === "/admin/audit") return json({ entries: query.get("before") ? [entry(1, { action: "token.revoked", target_type: "token", target_id: "tok-1" })] : first });
    return undefined;
  });
}

test("the log names actors and channels, opens the details and loads older entries", async () => {
  const calls = fakeApi({ ok: true, checked: 51 });
  renderWithProviders(<AuditPage />);
  const table = await screen.findByRole("table");
  const rows = within(table).getAllByRole("row");
  expect((await within(rows[1]!).findByRole("link", { name: "#general" })).getAttribute("href")).toBe("/c/ch1");
  expect(within(rows[2]!).getByText("rendszer")).toBeTruthy(); // an unknown actor
  expect(within(rows[2]!).getByText("run · 01234567")).toBeTruthy();
  expect(await within(rows[3]!).findByText("@kollega")).toBeTruthy();

  fireEvent.click(within(rows[1]!).getByRole("button", { name: "Részletek" }));
  expect(await screen.findByText("Bejegyzés #100")).toBeTruthy();
  expect(screen.getByText("reason")).toBeTruthy();
  fireEvent.click(within(rows[3]!).getByRole("button", { name: "Részletek" }));
  expect(await screen.findByText("Nincs további adat.")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Továbbiak" }));
  expect(await screen.findByText("token.revoked")).toBeTruthy();
  expect(calls.some((c) => c.path === "/admin/audit" && c.query.get("before") === "51")).toBe(true);
});

test("the filters go to the server and into the export link", async () => {
  const calls = fakeApi({ ok: true, checked: 1 });
  renderWithProviders(<AuditPage />);
  await screen.findByRole("table");
  fireEvent.change(screen.getByRole("combobox", { name: "Szereplő" }), { target: { value: "kollega" } });
  fireEvent.change(screen.getByRole("combobox", { name: "Cél típusa" }), { target: { value: "channel" } });
  fireEvent.change(screen.getByLabelText("Ettől"), { target: { value: "2026-11-01" } });
  fireEvent.change(screen.getByLabelText("Eddig"), { target: { value: "2026-11-30" } });
  fireEvent.click(screen.getByRole("button", { name: "Mind" }));
  fireEvent.click(await screen.findByRole("checkbox", { name: "channel.archived" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "1 művelet" })).toBeTruthy());
  await waitFor(() => {
    const last = calls.filter((c) => c.path === "/admin/audit").at(-1)!;
    expect(last.query.get("actor_id")).toBe("kollega");
    expect(last.query.get("target_type")).toBe("channel");
    expect(last.query.getAll("action")).toEqual(["channel.archived"]);
    expect(last.query.get("from")).toBeTruthy();
    expect(last.query.get("to")).toBeTruthy();
  });
  const href = screen.getByRole("link", { name: "Exportálás (CSV)" }).getAttribute("href")!;
  expect(href).toMatch(/^\/api\/v1\/admin\/audit\/export\?/);
  expect(href).toContain("actor_id=kollega");
});

test("verifying the chain shows where it broke", async () => {
  fakeApi({ ok: false, checked: 10, broken_at: 99 });
  renderWithProviders(<AuditPage />);
  await screen.findByRole("table");
  fireEvent.click(screen.getByRole("button", { name: "Lánc ellenőrzése" }));
  expect(await screen.findByText("A lánc megsérült: az első módosított bejegyzés a #99.")).toBeTruthy();
});

test("a whole chain is reported as intact", async () => {
  fakeApi({ ok: true, checked: 51 });
  renderWithProviders(<AuditPage />);
  await screen.findByRole("table");
  fireEvent.click(screen.getByRole("button", { name: "Lánc ellenőrzése" }));
  expect(await screen.findByText("A lánc ép (51 bejegyzés).")).toBeTruthy();
});
