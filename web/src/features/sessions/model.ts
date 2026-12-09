// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { Schemas } from "@/shared/api";
import type { BadgeTone } from "@/shared/ui";

export type Session = Schemas["Session"];
export type SessionDetail = Schemas["SessionDetail"];
export type SessionStateVersion = Schemas["SessionStateVersion"];
export type SessionLogEntry = Schemas["SessionLogEntry"];
export type SessionNameHistory = Schemas["SessionNameHistory"];
export type SessionStatus = Session["status"];
export type SessionLogKind = SessionLogEntry["kind"];

export const SESSION_STATUSES: SessionStatus[] = [
  "planning",
  "active",
  "waiting",
  "blocked",
  "paused",
  "done",
  "abandoned",
];

export const SESSION_LOG_KINDS: SessionLogKind[] = [
  "decision",
  "goal_changed",
  "scope_cut",
  "rule_exception",
  "handover",
  "status_change",
];

export const STATUS_TONES: Record<SessionStatus, BadgeTone> = {
  planning: "neutral",
  active: "info",
  waiting: "warning",
  blocked: "danger",
  paused: "warning",
  done: "success",
  abandoned: "neutral",
};

/** Returns true when the session still uses the fallback untitled name (§19.4). */
export function isSessionUntitled(session: Pick<Session, "name">): boolean {
  return session.name.startsWith("untitled-");
}

/** Collects distinct prior goal statements that differ from the current goal, oldest first (§19.11). */
export function priorGoals(
  versions: SessionStateVersion[],
  currentGoal: string,
): Array<{ version: number; goal: string }> {
  const ordered = [...versions].sort((a, b) => a.version - b.version);
  const out: Array<{ version: number; goal: string }> = [];
  const seen = new Set<string>();
  for (const v of ordered) {
    const g = v.goal.trim();
    if (!g || g === currentGoal.trim() || seen.has(g)) continue;
    seen.add(g);
    out.push({ version: v.version, goal: g });
  }
  return out;
}

export function filterLogEntries(entries: SessionLogEntry[], kind: string): SessionLogEntry[] {
  if (!kind || kind === "all") return entries;
  return entries.filter((e) => e.kind === kind);
}

export type StructuredReply = {
  result: string;
  changes: string[];
  open?: string;
  next?: string;
};

const RESULT_RE = /^\*\*Result:\*\*\s*(.+)$/m;
const SECTION_RE = /^\*\*(Result|Changes|Open|Next):\*\*\s*(.*)$/;

/** Parses §19.10 unified output format when both Result and Changes sections exist. */
export function parseStructuredReply(body: string): StructuredReply | null {
  if (!RESULT_RE.test(body) || !/^\*\*Changes:\*\*/m.test(body)) return null;
  const lines = body.split("\n");
  let current: "result" | "changes" | "open" | "next" | null = null;
  const resultLines: string[] = [];
  const changes: string[] = [];
  const openLines: string[] = [];
  const nextLines: string[] = [];

  for (const raw of lines) {
    const line = raw.trimEnd();
    const m = line.match(SECTION_RE);
    if (m) {
      const label = m[1] ?? "";
      const rest = (m[2] ?? "").trim();
      if (label === "Result") {
        current = "result";
        if (rest) resultLines.push(rest);
      } else if (label === "Changes") {
        current = "changes";
        if (rest) changes.push(rest);
      } else if (label === "Open") {
        current = "open";
        if (rest) openLines.push(rest);
      } else if (label === "Next") {
        current = "next";
        if (rest) nextLines.push(rest);
      }
      continue;
    }
    const trimmed = line.trim();
    if (!trimmed) continue;
    if (current === "result") resultLines.push(trimmed);
    else if (current === "changes") changes.push(trimmed.replace(/^(?:\d+\.|[-*])\s+/, ""));
    else if (current === "open") openLines.push(trimmed);
    else if (current === "next") nextLines.push(trimmed);
  }

  const result = resultLines.join(" ").trim();
  if (!result) return null;
  return {
    result,
    changes,
    open: openLines.length > 0 ? openLines.join("\n").trim() : undefined,
    next: nextLines.length > 0 ? nextLines.join("\n").trim() : undefined,
  };
}
