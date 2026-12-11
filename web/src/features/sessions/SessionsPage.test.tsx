// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { initI18n } from "@/shared/i18n";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import hu from "./locales/hu.json";
import en from "./locales/en.json";
import SessionsPage from "./pages/SessionsPage";
import { ThreadSessionBadge } from "./components/ThreadSessionBadge";

initI18n({ hu: { sessions: hu, common: { close: "Bezárás" } }, en: { sessions: en, common: { close: "Close" } } });

afterEach(() => vi.unstubAllGlobals());

const actorMap = [
  { id: "a-1", handle: "coder-1", display_name: "Coder 1", kind: "agent", role: "member", state: "active", created_at: "2026-12-08T00:00:00Z" },
  { id: "u-1", handle: "norbi", display_name: "Norbi", kind: "human", role: "admin", state: "active", created_at: "2026-12-08T00:00:00Z" },
];

describe("SessionsPage", () => {
  test("lists active sessions when feature focus is enabled and forwards filters", async () => {
    const calls = stubApi((c) => {
      if (c.path === "/version") return json({ version: "dev", license: "AGPL-3.0-only", source_url: "https://x", features: { focus: true } });
      if (c.path === "/actors") return json({ actors: actorMap });
      if (c.path === "/sessions") {
        return json({
          sessions: [
            {
              id: "s-1",
              workspace_id: "w-1",
              thread_root_id: "t-1",
              channel_id: "c-1",
              owner_agent_id: "a-1",
              name: "fix-oauth-callback",
              unnamed: false,
              status: "active",
              goal: "Fix OAuth callback on prod",
              current_version: 2,
              stale: true,
              handover_pending: false,
              created_at: "2026-12-08T10:00:00Z",
              updated_at: "2026-12-08T11:00:00Z",
            },
          ],
        });
      }
      return undefined;
    });

    renderWithProviders(<SessionsPage />);
    expect(await screen.findByText("fix-oauth-callback")).toBeTruthy();
    expect(screen.getAllByText("@coder-1").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText(/v2/)).toBeTruthy();

    fireEvent.change(screen.getByLabelText(/Keresés|Search/), { target: { value: "oauth" } });
    await waitFor(() => expect(calls.some((c) => c.path === "/sessions" && c.query.get("q") === "oauth")).toBe(true));
  });

  test("renders ThreadSessionBadge when focus is enabled and opens detail sheet", async () => {
    stubApi((c) => {
      if (c.path === "/version") return json({ version: "dev", license: "AGPL-3.0-only", source_url: "https://x", features: { focus: true } });
      if (c.path === "/auth/session") return json({ actor: actorMap[1], csrf_token: "csrf" });
      if (c.path === "/actors") return json({ actors: actorMap });
      if (c.path === "/threads/t-1/sessions") {
        return json({
          sessions: [
            {
              id: "s-1",
              workspace_id: "w-1",
              thread_root_id: "t-1",
              channel_id: "c-1",
              owner_agent_id: "a-1",
              name: "fix-oauth-callback",
              unnamed: false,
              status: "waiting",
              current_version: 1,
              stale: false,
              handover_pending: false,
              created_at: "2026-12-08T10:00:00Z",
              updated_at: "2026-12-08T11:00:00Z",
            },
          ],
        });
      }
      if (c.path === "/sessions/s-1") {
        return json({
          session: {
            id: "s-1",
            workspace_id: "w-1",
            thread_root_id: "t-1",
            channel_id: "c-1",
            owner_agent_id: "a-1",
            name: "fix-oauth-callback",
            unnamed: false,
            status: "waiting",
            current_version: 1,
            stale: false,
            handover_pending: false,
            created_at: "2026-12-08T10:00:00Z",
            updated_at: "2026-12-08T11:00:00Z",
          },
          latest_state: {
            id: "v-1",
            session_id: "s-1",
            version: 1,
            goal: "Fix OAuth",
            status: "waiting",
            progress: ["Reproduced locally"],
            next: ["Verify prod callback"],
            links: [],
            notes: "",
            updated_by_id: "a-1",
            updated_by_handle: "coder-1",
            created_at: "2026-12-08T10:00:00Z",
          },
          versions: [],
          log: [],
          name_history: [],
        });
      }
      return undefined;
    });

    renderWithProviders(<ThreadSessionBadge threadRootId="t-1" />);
    const btn = await screen.findByRole("button", { name: /fix-oauth-callback/ });
    fireEvent.click(btn);
    expect(await screen.findByText("Fix OAuth")).toBeTruthy();
  });
});
