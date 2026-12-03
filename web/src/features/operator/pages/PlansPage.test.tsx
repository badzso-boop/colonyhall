// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import "../texts"; // the console loads its texts with its own chunk
import PlansPage from "./PlansPage";

const GiB = 1024 ** 3;
const plan = { id: "p1", name: "Alap", storage_bytes: 10 * GiB, cpu_cores: 2, memory_bytes: 4 * GiB, ext_calls_month: 0, workspaces: 3, created_at: "" };

afterEach(() => vi.unstubAllGlobals());

function fakeApi({ overQuota = false } = {}) {
  return stubApi(({ method, path, body }) => {
    if (method === "GET" && path === "/operator/plans") return json({ plans: [plan, { ...plan, id: "p2", name: "Régi", ext_calls_month: 5000, archived_at: "2026-10-01T00:00:00Z" }] });
    if (method === "POST" && path === "/operator/plans") return json({ ...plan, id: "p3" }, 201);
    if (method === "PATCH" && path === "/operator/plans/p1") {
      if (overQuota && !(body as { confirm_over_quota?: boolean }).confirm_over_quota) return json({ type: "plan_over_quota", title: "Over quota", detail: "Egy munkaterület túllépi." }, 409);
      return json(plan);
    }
    return undefined;
  });
}

test("the plans table shows sizes, the call budget and the archived plans", async () => {
  fakeApi();
  renderWithProviders(<PlansPage />);
  const table = await screen.findByRole("table", { name: "Csomagok" });
  const rows = within(table).getAllByRole("row");
  expect(within(rows[1]!).getByText("korlátlan")).toBeTruthy();
  expect(within(rows[2]!).getByText("archivált")).toBeTruthy();
});

test("a new plan needs valid numbers, then is created", async () => {
  const calls = fakeApi();
  renderWithProviders(<PlansPage />);
  fireEvent.click(await screen.findByRole("button", { name: "Új csomag" }));
  const dialog = await screen.findByRole("dialog");
  const save = within(dialog).getByRole("button", { name: "Mentés" }) as HTMLButtonElement;
  fireEvent.change(within(dialog).getByRole("textbox", { name: "Név" }), { target: { value: " Pro " } });
  fireEvent.change(within(dialog).getByRole("textbox", { name: "Tárhely (GB)" }), { target: { value: "20,5" } });
  fireEvent.change(within(dialog).getByRole("textbox", { name: "CPU-mag" }), { target: { value: "x" } });
  fireEvent.change(within(dialog).getByRole("textbox", { name: "Memória (GB)" }), { target: { value: "8" } });
  expect(save.disabled).toBe(true);
  fireEvent.change(within(dialog).getByRole("textbox", { name: "CPU-mag" }), { target: { value: "4" } });
  fireEvent.change(within(dialog).getByRole("textbox", { name: /^Műhely-hívások havonta/ }), { target: { value: "1000" } });
  expect(save.disabled).toBe(false);
  fireEvent.click(save);
  await waitFor(() =>
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ name: "Pro", storage_bytes: Math.round(20.5 * GiB), cpu_cores: 4, memory_bytes: 8 * GiB, ext_calls_month: 1000 }),
  );
});

test("an edit that would overfill a workspace needs an explicit confirmation", async () => {
  // jsdom has no ResizeObserver; the checkbox inside a form measures itself.
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  const calls = fakeApi({ overQuota: true });
  renderWithProviders(<PlansPage />);
  const table = await screen.findByRole("table", { name: "Csomagok" });
  fireEvent.click(within(within(table).getAllByRole("row")[1]!).getByRole("button", { name: "Szerkesztés" }));
  const dialog = await screen.findByRole("dialog", { name: "Alap szerkesztése" });
  expect((within(dialog).getByRole("textbox", { name: "Tárhely (GB)" }) as HTMLInputElement).value).toBe("10");
  fireEvent.change(within(dialog).getByRole("textbox", { name: "Tárhely (GB)" }), { target: { value: "1" } });
  const save = within(dialog).getByRole("button", { name: "Mentés" }) as HTMLButtonElement;
  fireEvent.click(save);
  const alert = await within(dialog).findByRole("alert");
  expect(alert.textContent).toContain("Egy munkaterület túllépi.");
  await waitFor(() => expect(save.disabled).toBe(true));
  fireEvent.click(within(alert).getByRole("checkbox"));
  fireEvent.click(save);
  await waitFor(() => expect(calls.filter((c) => c.method === "PATCH").at(-1)?.body).toMatchObject({ storage_bytes: GiB, archived: false, confirm_over_quota: true }));
});
