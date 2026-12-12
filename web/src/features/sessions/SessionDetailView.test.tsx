// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { initI18n } from "@/shared/i18n";
import { json, renderWithProviders, stubApi } from "@/shared/testing";
import hu from "./locales/hu.json";
import en from "./locales/en.json";
import { SessionDetailView } from "./components/SessionDetailView";
import { StructuredReplyCard } from "./components/StructuredReplyCard";

initI18n({ hu: { sessions: hu, common: { close: "Bezárás" } }, en: { sessions: en, common: { close: "Close" } } });

afterEach(() => vi.unstubAllGlobals());

const actorList = [
  { id: "u-1", handle: "norbi", display_name: "Norbi", kind: "human", role: "admin", state: "active", created_at: "2026-12-08T00:00:00Z" },
  { id: "a-1", handle: "coder-1", display_name: "Coder 1", kind: "agent", role: "member", state: "active", created_at: "2026-12-08T00:00:00Z" },
  { id: "a-2", handle: "reviewer-1", display_name: "Reviewer 1", kind: "agent", role: "member", state: "active", created_at: "2026-12-08T00:00:00Z" },
];

function detailPayload() {
  return {
    session: {
      id: "s-1",
      workspace_id: "w-1",
      thread_root_id: "t-1",
      channel_id: "c-1",
      owner_agent_id: "a-1",
      name: "untitled-2026-12-08",
      unnamed: true,
      status: "blocked",
      current_version: 2,
      stale: false,
      handover_pending: false,
      created_at: "2026-12-08T10:00:00Z",
      updated_at: "2026-12-08T10:15:00Z",
    },
    latest_state: {
      id: "sv-2",
      session_id: "s-1",
      version: 2,
      goal: "New narrowed goal",
      status: "blocked",
      progress: ["Step 1 done"],
      blocker: { text: "Need prod secret", waiting_for: "@norbi", ref: "Q-42" },
      next: ["Apply migration"],
      links: [{ kind: "pr", ref: "#44" }],
      notes: "Notes here",
      updated_by_id: "a-1",
      updated_by_handle: "coder-1",
      created_at: "2026-12-08T10:15:00Z",
    },
    versions: [
      {
        id: "sv-1",
        session_id: "s-1",
        version: 1,
        goal: "Old broad goal",
        status: "active",
        progress: [],
        next: [],
        links: [],
        notes: "",
        updated_by_id: "a-1",
        updated_by_handle: "coder-1",
        created_at: "2026-12-08T10:00:00Z",
      },
      {
        id: "sv-2",
        session_id: "s-1",
        version: 2,
        goal: "New narrowed goal",
        status: "blocked",
        progress: ["Step 1 done"],
        blocker: { text: "Need prod secret", waiting_for: "@norbi", ref: "Q-42" },
        next: ["Apply migration"],
        links: [{ kind: "pr", ref: "#44" }],
        notes: "Notes here",
        updated_by_id: "a-1",
        updated_by_handle: "coder-1",
        created_at: "2026-12-08T10:15:00Z",
      },
    ],
    log: [
      {
        id: "log-1",
        session_id: "s-1",
        seq: 1,
        kind: "decision",
        decision: "Keep token in memory only",
        rationale: "No disk persistence",
        alternatives: "Cookie",
        refs: ["ADR-1"],
        by_label: "@coder-1",
        promote: true,
        promotion_state: "pending",
        created_at: "2026-12-08T10:10:00Z",
      },
    ],
    name_history: [
      {
        id: "nh-1",
        session_id: "s-1",
        old_name: "draft-name",
        new_name: "untitled-2026-12-08",
        changed_by_id: "a-1",
        created_at: "2026-12-08T10:02:00Z",
      },
    ],
  };
}

describe("SessionDetailView & StructuredReplyCard", () => {
  test("renders state, prior goal, promotes log entry, renames, pauses, hands over, takes over", async () => {
    const calls = stubApi((c) => {
      if (c.path === "/auth/session") return json({ actor: actorList[0], csrf_token: "csrf" });
      if (c.path === "/actors") return json({ actors: actorList });
      if (c.path === "/sessions/s-1") return json(detailPayload());
      if (c.path === "/sessions/s-1/takeover") return json({ session: detailPayload().session, markdown: "# Handover snapshot\n" });
      return undefined;
    });

    const onOpenThread = vi.fn();
    renderWithProviders(<SessionDetailView sessionId="s-1" onOpenThread={onOpenThread} />);

    expect(await screen.findByText("New narrowed goal")).toBeTruthy();
    expect(screen.getByText("Old broad goal").className).toContain("line-through");
    expect(screen.getByText(/Need prod secret/)).toBeTruthy();
    expect(screen.getByText("pr: #44")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /Szál megnyitása|Open thread/ }));
    expect(onOpenThread).toHaveBeenCalledWith("t-1");

    // Rename
    fireEvent.click(screen.getByLabelText(/Átnevezés|Rename/));
    const input = screen.getByLabelText(/Átnevezés|Rename/);
    fireEvent.change(input, { target: { value: "fix-oauth-prod" } });
    fireEvent.click(screen.getByRole("button", { name: /Mentés|Save/ }));
    await waitFor(() => expect(calls.some((c) => c.method === "PATCH" && c.path === "/sessions/s-1/name")).toBe(true));

    // Pause
    fireEvent.click(screen.getByRole("button", { name: /Szüneteltetés|Pause/ }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/sessions/s-1/pause")).toBe(true));

    // Takeover modal
    fireEvent.click(screen.getByRole("button", { name: /Átveszem emberként|Take over manually/ }));
    expect(await screen.findByText(/# Handover snapshot/)).toBeTruthy();
    fireEvent.click(screen.getByLabelText(/Bezárás|Close/));

    // Handover dialog
    fireEvent.click(screen.getByRole("button", { name: /Átadás más agentnek|Hand over/ }));
    fireEvent.click(screen.getByRole("button", { name: /Átadás indítása|Start handover/ }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/sessions/s-1/handover")).toBe(true));

    // Decision log tab & promote approve
    const logTab = screen.getByRole("tab", { name: /Döntési napló|Decision log/ });
    fireEvent.mouseDown(logTab);
    fireEvent.click(logTab);
    expect(await screen.findByText("Keep token in memory only")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Jóváhagyás|Approve/ }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/sessions/s-1/log/log-1/promote")).toBe(true));

    // History tab
    const histTab = screen.getByRole("tab", { name: /Előzmények|History/ });
    fireEvent.mouseDown(histTab);
    fireEvent.click(histTab);
    expect(await screen.findByText("draft-name")).toBeTruthy();
  });

  test("StructuredReplyCard toggles changes list", () => {
    renderWithProviders(
      <StructuredReplyCard body={"**Result:** All passed.\n\n**Changes:**\n1. Edited handler\n2. Added test\n\n**Open:** None\n**Next:** Merge"} />,
    );
    expect(screen.getByText(/All passed\./)).toBeTruthy();
    const toggle = screen.getByRole("button", { name: /Changes|Változtatások/ });
    expect(screen.queryByText("Edited handler")).toBeNull();
    fireEvent.click(toggle);
    expect(screen.getByText("Edited handler")).toBeTruthy();
  });
});
