// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { Schemas } from "@/shared/api";
import { usageRows } from "./api";

const host = (name: string, report: Partial<Schemas["HostReport"]>, state: "approved" | "revoked" = "approved") =>
  ({ id: name, name, color: "blue", state, created_at: "", report, agents: [] }) as unknown as Schemas["Host"];

test("issue 127: one row per machine and subscription, with the 5-hour and the weekly limit used", () => {
  const rows = usageRows([
    host("pc", { claude_limits: { five_hour: { utilization: 0.14, status: "allowed" }, seven_day: { utilization: 0.71, status: "allowed", resets_at: "2026-12-24T10:00:00Z" } } }),
    host("homelab", {
      claude_limits: { five_hour: { utilization: 0.5, status: "allowed" } },
      agy_usage: [{ name: "Gemini Models", five_hour: { remaining: 0.25 }, weekly: { remaining: 0.9 } }],
    }),
    host("idle", {}),
    host("old", { claude_limits: { five_hour: { utilization: 0.9, status: "allowed" } } }, "revoked"),
  ]);
  expect(rows.map((r) => [r.host, r.client, r.group, r.fiveHour, r.week])).toEqual([
    ["homelab", "claude", "", 50, null],
    ["homelab", "agy", "Gemini Models", 75, 10],
    ["pc", "claude", "", 14, 71],
  ]);
  expect(rows[2]!.weekResets).toBe("2026-12-24T10:00:00Z");
});
