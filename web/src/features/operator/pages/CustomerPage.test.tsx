// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import type { Schemas } from "@/shared/api";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import "../texts"; // the console loads its texts with its own chunk
import CustomerPage from "./CustomerPage";

type Customer = Schemas["Customer"];
const GiB = 1024 ** 3;
const base: Customer = {
  id: "w1", name: "Acme", slug: "acme", state: "active", created_at: "2026-10-01T10:00:00Z", has_owner: false,
  invite: { created_at: "2026-11-28T10:00:00Z", expires_at: "2026-12-05T10:00:00Z", used: false, revoked: false },
  users: 3, agents: 2, hosts: 2, hosts_online: 1, storage: { used_bytes: 2 * GiB, quota_bytes: 10 * GiB, files_bytes: GiB, db_bytes: GiB, state: "ok" },
  plan_id: "p1", break_glass_open: true,
};
const plans = [
  { id: "p1", name: "Alap", storage_bytes: 10 * GiB, cpu_cores: 2, memory_bytes: 4 * GiB, ext_calls_month: 0, workspaces: 1, created_at: "" },
  { id: "p2", name: "Mini", storage_bytes: GiB, cpu_cores: 1, memory_bytes: GiB, ext_calls_month: 0, workspaces: 0, created_at: "" },
  { id: "p3", name: "Régi", storage_bytes: GiB, cpu_cores: 1, memory_bytes: GiB, ext_calls_month: 0, workspaces: 0, created_at: "", archived_at: "2026-10-01T00:00:00Z" },
];

beforeEach(() => vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} }));
afterEach(() => vi.unstubAllGlobals());

function fakeApi(customer: Customer) {
  return stubApi(({ method, path, query }) => {
    if (path === "/operator/auth/session") return json({ operator: { id: "o", handle: "ops", display_name: "Ops" }, csrf_token: "c", expires_at: "", dev_access: false, backup_codes_left: 10 });
    if (method === "GET" && path === "/operator/workspaces/w1") return json(customer);
    if (method === "GET" && path === "/operator/plans") return json({ plans });
    if (method === "GET" && path === "/operator/workspaces/w1/plan-check")
      return json({ fits: query.get("plan_id") !== "p2", used_bytes: 2 * GiB, new_quota_bytes: query.get("plan_id") === "p2" ? GiB : 10 * GiB });
    if (method === "GET" && path === "/operator/workspaces/w1/break-glass")
      return json({
        break_glass: [
          { id: "b1", operator_handle: "ops", open: true, dev_mode: true, reason: "Hibakeresés a futásoknál", opened_at: "2026-11-30T10:00:00Z", expires_at: "2026-11-30T11:00:00Z" },
          { id: "b2", operator_handle: "ops", open: false, closed_by: "owner", reason: "Korábbi", opened_at: "2026-11-20T10:00:00Z", expires_at: "2026-11-20T11:00:00Z", closed_at: "2026-11-20T10:30:00Z" },
        ],
      });
    if (method === "POST" && path === "/operator/workspaces/w1/invite") return json({ url: "https://acme.example/invite/abc", expires_at: "2026-12-10T10:00:00Z" });
    if (method === "POST" && path === "/operator/workspaces/w1/break-glass") return json({ url: "https://acme.example/break-glass/xyz", handoff_expires_at: "2026-12-03T10:01:00Z" });
    if (method === "DELETE") return new Response(null, { status: 204 });
    return undefined;
  });
}

const renderCustomer = () =>
  renderWithProviders(
    <Routes>
      <Route path="/w/:id" element={<CustomerPage />} />
    </Routes>,
    { path: "/w/w1" },
  );

test("the details, the open break-glass and its history", async () => {
  const calls = fakeApi(base);
  renderCustomer();
  expect(await screen.findByRole("heading", { name: "Acme" })).toBeTruthy();
  expect(screen.getByText("acme")).toBeTruthy();
  expect(screen.getByText("1 / 2 online")).toBeTruthy();
  expect(await screen.findByText(/^Alap · /)).toBeTruthy();
  expect(await screen.findByText("Hibakeresés a futásoknál")).toBeTruthy();
  expect(screen.getByText("A tulajdonos lezárta")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Lezárás" }));
  await waitFor(() => expect(calls.some((c) => c.method === "DELETE" && c.path === "/operator/workspaces/w1/break-glass/b1")).toBe(true));
});

test("a new owner invite is shown once", async () => {
  const calls = fakeApi(base);
  renderCustomer();
  fireEvent.click(await screen.findByRole("button", { name: "Új meghívó" }));
  const dialog = await screen.findByRole("dialog", { name: "Új meghívó: Acme" });
  fireEvent.click(within(dialog).getByRole("button", { name: "Link létrehozása" }));
  expect(await within(dialog).findByText("https://acme.example/invite/abc")).toBeTruthy();
  expect(calls.some((c) => c.method === "POST" && c.path === "/operator/workspaces/w1/invite")).toBe(true);
});

test("suspending needs a reason", async () => {
  const calls = fakeApi(base);
  renderCustomer();
  fireEvent.click(await screen.findByRole("button", { name: "Felfüggesztés" }));
  const dialog = await screen.findByRole("dialog", { name: "Felfüggesztés: Acme" });
  const submit = within(dialog).getByRole("button", { name: "Felfüggesztés" }) as HTMLButtonElement;
  expect(submit.disabled).toBe(true);
  fireEvent.change(within(dialog).getByRole("textbox"), { target: { value: " nem fizetett " } });
  fireEvent.click(submit);
  await waitFor(() => expect(calls.find((c) => c.path === "/operator/workspaces/w1/suspend")?.body).toEqual({ reason: "nem fizetett" }));
});

test("a suspended customer is restored", async () => {
  const calls = fakeApi({ ...base, state: "suspended", suspended_at: "2026-11-30T10:00:00Z", suspended_reason: "teszt", has_owner: true });
  renderCustomer();
  expect(await screen.findByText(/^Felfüggesztve \(/)).toBeTruthy();
  expect(screen.getByText("teszt")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Új meghívó" })).toBeNull(); // it has an owner
  fireEvent.click(screen.getByRole("button", { name: "Visszaállítás" }));
  const dialog = await screen.findByRole("dialog");
  fireEvent.click(within(dialog).getByRole("button", { name: "Visszaállítás" }));
  await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/operator/workspaces/w1/restore")).toBe(true));
});

test("a plan below the usage needs a confirmation; archived plans are not offered", async () => {
  const calls = fakeApi(base);
  renderCustomer();
  fireEvent.click(await screen.findByRole("button", { name: "Csomag" }));
  const dialog = await screen.findByRole("dialog", { name: "Acme csomagja" });
  const select = within(dialog).getByRole("combobox");
  await waitFor(() => expect(within(select).getAllByRole("option")).toHaveLength(3)); // none, Alap, Mini
  expect(await within(dialog).findByText(/^Jelenlegi használat .*belefér/)).toBeTruthy();
  fireEvent.change(select, { target: { value: "p2" } });
  expect(await within(dialog).findByText(/^Jelenlegi használat .*megtelik/)).toBeTruthy();
  const assign = within(dialog).getByRole("button", { name: "Beállítás" }) as HTMLButtonElement;
  expect(assign.disabled).toBe(true);
  fireEvent.click(within(dialog).getByRole("checkbox"));
  await waitFor(() => expect(assign.disabled).toBe(false));
  fireEvent.click(assign);
  await waitFor(() => expect(calls.find((c) => c.method === "PUT" && c.path === "/operator/workspaces/w1/plan")?.body).toEqual({ plan_id: "p2", confirm_over_quota: true }));
});

test("break-glass needs a 20-character reason and a time within the limit", async () => {
  const calls = fakeApi(base);
  renderCustomer();
  fireEvent.click(await screen.findByRole("button", { name: "Vészhozzáférés" }));
  const dialog = await screen.findByRole("dialog", { name: "Vészhozzáférés: Acme" });
  const open = within(dialog).getByRole("button", { name: "Vészhozzáférés" }) as HTMLButtonElement;
  fireEvent.change(within(dialog).getByRole("textbox", { name: /^Indoklás/ }), { target: { value: "rövid" } });
  expect(open.disabled).toBe(true);
  fireEvent.change(within(dialog).getByRole("textbox", { name: /^Indoklás/ }), { target: { value: "A futások lépései nem látszanak." } });
  fireEvent.change(within(dialog).getByRole("textbox", { name: /^Időtartam/ }), { target: { value: "500" } });
  expect(open.disabled).toBe(true);
  fireEvent.change(within(dialog).getByRole("textbox", { name: /^Időtartam/ }), { target: { value: "30" } });
  fireEvent.click(open);
  expect(await within(dialog).findByRole("link", { name: "Megnyitás új lapon" })).toBeTruthy();
  expect(calls.find((c) => c.method === "POST" && c.path === "/operator/workspaces/w1/break-glass")?.body).toEqual({ reason: "A futások lépései nem látszanak.", minutes: 30 });
});
