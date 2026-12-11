// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { filterLogEntries, isSessionUntitled, parseStructuredReply, priorGoals, type SessionLogEntry, type SessionStateVersion } from "./model";

describe("sessions model", () => {
  test("isSessionUntitled detects untitled fallback names", () => {
    expect(isSessionUntitled({ name: "untitled-2026-12-08" })).toBe(true);
    expect(isSessionUntitled({ name: "fix-oauth-callback-prod" })).toBe(false);
  });

  test("priorGoals extracts distinct earlier goals differing from current goal", () => {
    const versions: SessionStateVersion[] = [
      {
        id: "v1",
        session_id: "s1",
        version: 1,
        goal: "Investigate login bug",
        status: "planning",
        progress: [],
        next: [],
        links: [],
        notes: "",
        updated_by_id: "a1",
        updated_by_handle: "coder-1",
        created_at: "2026-12-08T10:00:00Z",
      },
      {
        id: "v2",
        session_id: "s1",
        version: 2,
        goal: "Investigate login bug",
        status: "active",
        progress: ["Checked logs"],
        next: [],
        links: [],
        notes: "",
        updated_by_id: "a1",
        updated_by_handle: "coder-1",
        created_at: "2026-12-08T10:05:00Z",
      },
      {
        id: "v3",
        session_id: "s1",
        version: 3,
        goal: "Fix OAuth callback redirect",
        status: "active",
        progress: [],
        next: [],
        links: [],
        notes: "",
        updated_by_id: "a1",
        updated_by_handle: "coder-1",
        created_at: "2026-12-08T10:10:00Z",
      },
    ];
    expect(priorGoals(versions, "Fix OAuth callback redirect")).toEqual([
      { version: 1, goal: "Investigate login bug" },
    ]);
  });

  test("filterLogEntries filters by kind or returns all", () => {
    const entries: SessionLogEntry[] = [
      {
        id: "e1",
        session_id: "s1",
        seq: 1,
        kind: "decision",
        decision: "Use PKCE",
        rationale: "Public client",
        alternatives: "Implicit",
        refs: [],
        by_label: "@coder-1",
        promote: false,
        promotion_state: "none",
        created_at: "2026-12-08T10:00:00Z",
      },
      {
        id: "e2",
        session_id: "s1",
        seq: 2,
        kind: "scope_cut",
        decision: "Defer SAML",
        rationale: "Out of scope",
        alternatives: "",
        refs: [],
        by_label: "@coder-1",
        promote: false,
        promotion_state: "none",
        created_at: "2026-12-08T10:01:00Z",
      },
    ];
    expect(filterLogEntries(entries, "all")).toHaveLength(2);
    expect(filterLogEntries(entries, "scope_cut").map((e) => e.id)).toEqual(["e2"]);
  });

  test("parseStructuredReply parses §19.10 unified output and ignores regular text", () => {
    expect(parseStructuredReply("Hello world")).toBeNull();
    expect(parseStructuredReply("**Result:** Fixed.\n\n**Changes:**\n1. Updated handler\n2. Added test\n\n**Open:** Wait on staging\n**Next:** Deploy")).toEqual({
      result: "Fixed.",
      changes: ["Updated handler", "Added test"],
      open: "Wait on staging",
      next: "Deploy",
    });
  });
});
