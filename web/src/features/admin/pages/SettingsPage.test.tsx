// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { Schemas } from "@/shared/api";
import { json, renderWithProviders, stubApi, type ApiCall } from "@/shared/testing";
import SettingsPage from "./SettingsPage";

type Actor = Schemas["Actor"];
const actor = (id: string, role: Actor["role"], kind: Actor["kind"] = "human"): Actor => ({ id, kind, handle: id, display_name: id, role, state: "active", created_at: "" });

afterEach(() => vi.unstubAllGlobals());

function fakeApi(focus = false) {
  const me = actor("norbi", "owner");
  return stubApi(({ method, path }) => {
    if (path === "/version") return json({ version: "dev", license: "AGPL-3.0-only", source_url: "https://x", features: { focus } });
    if (method === "GET" && path === "/focus/budget")
      return json({
        settings: {
          timezone: "Europe/Budapest", daily_share_cap: 20, five_hour_start_limit: 80, weekly_reserve: 90, updated_at: "2026-12-10T10:00:00Z",
          supervisor: { stall_after_s_min: 180, stall_after_m_min: 1440, failed_runs_signal: 2, chatter_limit: 20, chatter_window_min: 10, question_timeout_min: 15, worker_offline_reassign_min: 10 },
        },
        accounts: [], overrides: [], waiting: [],
      });
    if (method === "PATCH" && path === "/focus/budget/settings") return json({});
    if (path === "/auth/session") return json({ actor: me, csrf_token: "x" });
    if (path === "/actors") return json({ actors: [me, actor("scribe", "member", "agent")] });
    if (path === "/channels") return json({ channels: [{ id: "ch1", name: "general", kind: "public", created_at: "" }, { id: "dm1", name: "dm", kind: "dm", created_at: "" }] });
    if (method === "GET" && path === "/settings/compaction") return json({ compact_threshold_tokens: 350_000, compactor_agent_id: null });
    if (method === "GET" && path === "/settings/language") return json({ language: "hu" });
    if (method === "PUT" && path === "/settings/language") return json({ language: "en" });
    if (method === "GET" && path === "/settings/file-fetch") return json({ max_image_mb: 10, max_file_mb: 25 });
    if (method === "GET" && path === "/delegation-settings") return json({ grant_idle_minutes: 60, grant_max_hours: 12 });
    if (method === "GET" && path === "/delegation-grants")
      return json({ grants: [{ id: "g1", agent_a_handle: "coder", agent_b_handle: "reviewer", approver_handle: "norbi", effective_expires_at: "2026-12-01T12:00:00Z" }] });
    if (method === "GET" && path === "/admin/status") return json({ emergency_stop: { active: false }, system: { gitea_configured: true, gitea_webhook_configured: false, max_upload_mb: 25 } });
    if (method === "GET" && path === "/git/mappings") return json({ mappings: [{ repo: "colony-agents/demo", channel_id: "ch1", created_at: "2026-11-01T10:00:00Z" }] });
    if (method === "GET" && path === "/settings/currency") return json({ usd_huf: 350, updated_at: "2026-11-01T10:00:00Z" });
    if (method === "GET" && path === "/settings/prices")
      return json({
        prices: [
          { id: "p2", model: "claude-opus-*", input_per_mtok: 5, output_per_mtok: 25, cache_read_per_mtok: 0.5, cache_write_per_mtok: 6.25, valid_from: "2026-11-01T00:00:00Z" },
          { id: "p1", model: "claude-opus-*", input_per_mtok: 15, output_per_mtok: 75, cache_read_per_mtok: 1.5, cache_write_per_mtok: 18.75, valid_from: "2026-01-01T00:00:00Z" },
        ],
      });
    if (method === "GET" && path === "/workspace/break-glass") return json({ break_glass: [] });
    if (method === "DELETE") return new Response(null, { status: 204 });
    return undefined;
  });
}

const sent = (calls: ApiCall[], method: string, path: string) => calls.find((c) => c.method === method && c.path === path)?.body;

test("compaction: a preset and a scribe, listed before saving", async () => {
  const calls = fakeApi();
  renderWithProviders(<SettingsPage />, { path: "/admin/settings" });
  const presets = await screen.findByRole("group", { name: "Javasolt küszöbök" });
  const save = screen.getByRole("button", { name: "Mentés" }) as HTMLButtonElement;
  expect(save.disabled).toBe(true); // nothing changed yet
  fireEvent.click(within(presets).getAllByRole("button")[2]!); // 500 000
  const scribe = screen.getByRole("combobox", { name: /^Írnok agent/ });
  await waitFor(() => expect(within(scribe).getByRole("option", { name: "@scribe" })).toBeTruthy());
  fireEvent.change(scribe, { target: { value: "scribe" } });
  const changes = screen.getByRole("status");
  expect(within(changes).getByText("Írnok: nincs → @scribe")).toBeTruthy();
  expect(within(changes).getAllByRole("listitem")).toHaveLength(2);
  fireEvent.click(save);
  await waitFor(() => expect(sent(calls, "PUT", "/settings/compaction")).toEqual({ compact_threshold_tokens: 500_000, compactor_agent_id: "scribe" }));
});

test("compaction: a threshold outside the range cannot be saved", async () => {
  fakeApi();
  renderWithProviders(<SettingsPage />, { path: "/admin/settings" });
  fireEvent.change(await screen.findByRole("spinbutton", { name: /^Küszöb/ }), { target: { value: "1000" } });
  expect((screen.getByRole("button", { name: "Mentés" }) as HTMLButtonElement).disabled).toBe(true);
});

test("language: the system messages' language, listed before saving", async () => {
  const calls = fakeApi();
  renderWithProviders(<SettingsPage />, { path: "/admin/settings?section=nyelv" });
  const select = await screen.findByRole("combobox", { name: /rendszerüzenetek nyelve/ });
  expect((screen.getByRole("button", { name: "Mentés" }) as HTMLButtonElement).disabled).toBe(true);
  fireEvent.change(select, { target: { value: "en" } });
  expect(screen.getByRole("status").textContent).toContain("Magyar → Angol");
  fireEvent.click(screen.getByRole("button", { name: "Mentés" }));
  await waitFor(() => expect(sent(calls, "PUT", "/settings/language")).toEqual({ language: "en" }));
});

test("file fetch limits: 1 to 2048 MB each", async () => {
  const calls = fakeApi();
  renderWithProviders(<SettingsPage />, { path: "/admin/settings?section=fajllekeres" });
  const image = await screen.findByRole("spinbutton", { name: /^Kép legfeljebb/ });
  fireEvent.change(image, { target: { value: "0" } });
  expect((screen.getByRole("button", { name: "Mentés" }) as HTMLButtonElement).disabled).toBe(true);
  fireEvent.change(image, { target: { value: "50" } });
  fireEvent.click(screen.getByRole("button", { name: "Mentés" }));
  await waitFor(() => expect(sent(calls, "PUT", "/settings/file-fetch")).toEqual({ max_image_mb: 50, max_file_mb: 25 }));
});

test("delegation: the grant lifetimes and revoking an active grant", async () => {
  const calls = fakeApi();
  renderWithProviders(<SettingsPage />, { path: "/admin/settings?section=feladatatadas" });
  fireEvent.change(await screen.findByRole("slider", { name: "Lejár, ha ennyi ideig csend van" }), { target: { value: "30" } });
  fireEvent.change(screen.getByRole("spinbutton", { name: "Leghosszabb élettartam (óra)" }), { target: { value: "24" } });
  fireEvent.click(screen.getByRole("button", { name: "Mentés" }));
  await waitFor(() => expect(sent(calls, "PUT", "/delegation-settings")).toEqual({ grant_idle_minutes: 30, grant_max_hours: 24 }));
  expect(await screen.findByText("@coder ↔ @reviewer")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Visszavonás" }));
  await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/delegation-grants/g1/revoke")).toBe(true));
});

test("gitea: the status, the mappings, adding one and removing one", async () => {
  const calls = fakeApi();
  renderWithProviders(<SettingsPage />, { path: "/admin/settings?section=gitea" });
  expect(await screen.findByText("colony-agents/demo")).toBeTruthy();
  expect(within(screen.getByRole("table")).getByText("#general")).toBeTruthy();
  const repo = screen.getByPlaceholderText("owner/repo");
  fireEvent.change(repo, { target: { value: "no-slash" } });
  expect(screen.getByText("A forma: owner/repo")).toBeTruthy();
  fireEvent.change(repo, { target: { value: "colony-agents/other" } });
  const channel = screen.getByRole("combobox", { name: "Csatorna" });
  expect(within(channel).queryByRole("option", { name: "#dm" })).toBeNull(); // no DMs
  fireEvent.change(channel, { target: { value: "ch1" } });
  fireEvent.click(screen.getByRole("button", { name: "Hozzáadás" }));
  await waitFor(() => expect(sent(calls, "POST", "/git/mappings")).toEqual({ repo: "colony-agents/other", channel_id: "ch1" }));

  fireEvent.click(screen.getByRole("button", { name: "colony-agents/demo eltávolítása" }));
  const dialog = await screen.findByRole("dialog", { name: "Eltávolítod: colony-agents/demo?" });
  fireEvent.click(within(dialog).getByRole("button", { name: "Eltávolítás" }));
  await waitFor(() => expect(calls.some((c) => c.method === "DELETE" && c.path === "/git/mappings/colony-agents/demo")).toBe(true));
});

test("prices: the rate, the history and a new price", async () => {
  const calls = fakeApi();
  renderWithProviders(<SettingsPage />, { path: "/admin/settings?section=arak" });
  expect(await screen.findByText("korábbi")).toBeTruthy(); // the older row of the same model
  const rate = screen.getByRole("spinbutton", { name: /^1 USD hány forint/ });
  await waitFor(() => expect((rate as HTMLInputElement).value).toBe("350"));
  fireEvent.change(rate, { target: { value: "360" } });
  fireEvent.click(screen.getAllByRole("button", { name: "Mentés" })[0]!);
  await waitFor(() => expect(sent(calls, "PUT", "/settings/currency")).toEqual({ usd_huf: 360 }));

  const add = screen.getByRole("button", { name: "Ár hozzáadása" }) as HTMLButtonElement;
  fireEvent.change(screen.getByRole("textbox", { name: /^Modell/ }), { target: { value: " claude-sonnet-* " } });
  expect(add.disabled).toBe(true);
  for (const [name, value] of [["Bemenet", "3"], ["Kimenet", "15"], ["Gyorsítótár olvasás", "0.3"], ["Gyorsítótár írás", "3.75"]] as const) {
    fireEvent.change(screen.getByRole("spinbutton", { name }), { target: { value } });
  }
  fireEvent.click(add);
  await waitFor(() =>
    expect(sent(calls, "POST", "/settings/prices")).toEqual({ model: "claude-sonnet-*", input_per_mtok: 3, output_per_mtok: 15, cache_read_per_mtok: 0.3, cache_write_per_mtok: 3.75 }),
  );
});

test("the section list switches sections: files and operator access", async () => {
  fakeApi();
  renderWithProviders(<SettingsPage />, { path: "/admin/settings" });
  const nav = await screen.findByRole("navigation", { name: "Szakaszok" });
  fireEvent.click(within(nav).getByRole("button", { name: "Fájlok" }));
  expect(await screen.findByText("25 MB")).toBeTruthy();
  fireEvent.click(within(nav).getByRole("button", { name: "Üzemeltetői hozzáférés" }));
  expect(await screen.findByText(/az üzemeltető hibakereséshez indoklással/)).toBeTruthy();
  expect(within(nav).getByRole("button", { name: "Üzemeltetői hozzáférés" }).getAttribute("aria-current")).toBe("page");
});

test("focus: the section only with Focus on; the supervisor's thresholds save apart from the budget", async () => {
  const calls = fakeApi(true);
  renderWithProviders(<SettingsPage />, { path: "/admin/settings?section=fokusz" });
  const timeout = await screen.findByRole("spinbutton", { name: /^A karmesternek szóló kérdés/ });
  fireEvent.change(timeout, { target: { value: "2" } });
  expect((screen.getByRole("button", { name: "Mentés" }) as HTMLButtonElement).disabled).toBe(true);
  fireEvent.change(timeout, { target: { value: "40" } });
  fireEvent.change(screen.getByRole("spinbutton", { name: /^Napi rész/ }), { target: { value: "25" } });
  expect(within(screen.getByRole("status")).getAllByRole("listitem")).toHaveLength(2);
  fireEvent.click(screen.getByRole("button", { name: "Mentés" }));
  await waitFor(() => expect(sent(calls, "PATCH", "/focus/budget/settings")).toEqual({ daily_share_cap: 25, supervisor: { question_timeout_min: 40 } }));
});

test("focus: the offline reassignment takes 0 (never) or 5 to 1440 minutes", async () => {
  const calls = fakeApi(true);
  renderWithProviders(<SettingsPage />, { path: "/admin/settings?section=fokusz" });
  const offline = await screen.findByRole("spinbutton", { name: /^Ha egy kódoló gépe ennyi perce offline/ });
  expect(screen.getByText("5–1440, 0: soha")).toBeTruthy();
  const save = () => screen.getByRole("button", { name: "Mentés" }) as HTMLButtonElement;
  fireEvent.change(offline, { target: { value: "3" } });
  expect(save().disabled).toBe(true);
  fireEvent.change(offline, { target: { value: "0" } });
  expect(save().disabled).toBe(false);
  fireEvent.click(save());
  await waitFor(() => expect(sent(calls, "PATCH", "/focus/budget/settings")).toEqual({ supervisor: { worker_offline_reassign_min: 0 } }));
});

test("focus: no section with Focus off", async () => {
  fakeApi(false);
  renderWithProviders(<SettingsPage />, { path: "/admin/settings" });
  await screen.findByRole("group", { name: "Javasolt küszöbök" });
  expect(screen.queryAllByRole("button", { name: "Fókusz" })).toHaveLength(0);
});
