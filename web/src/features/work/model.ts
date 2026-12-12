// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { Actor } from "@/features/identity";
import type { PlanBlock } from "@/features/plans";
import type { TestReport, WorkItem, WorkItemState } from "./api";

/** Design-token Badge tone per work item state. */
export function workStateTone(
  state: WorkItemState,
): "neutral" | "info" | "success" | "warning" | "danger" {
  switch (state) {
    case "integrated":
      return "success";
    case "in_progress":
    case "assigned":
      return "info";
    case "review":
    case "test":
    case "integration":
    case "fix":
      return "warning";
    case "blocked":
    case "cancelled":
      return "danger";
    case "new":
    default:
      return "neutral";
  }
}

export interface WaveGroup {
  wave: number;
  items: WorkItem[];
}

/** Groups work items by wave ascending, then by item number ascending. */
export function groupByWave(items: WorkItem[]): WaveGroup[] {
  const map = new Map<number, WorkItem[]>();
  for (const it of items) {
    const bucket = map.get(it.wave);
    if (bucket) {
      bucket.push(it);
    } else {
      map.set(it.wave, [it]);
    }
  }
  return [...map.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([wave, list]) => ({
      wave,
      items: [...list].sort((a, b) => a.number - b.number),
    }));
}

export type ReviewStatus = "none" | "pending" | "failed" | "passed";

export interface ReviewSummary {
  status: ReviewStatus;
  blockingCount: number;
  suggestedCount: number;
}

/** Summarizes an item's review status and findings counts for the Tasks table. */
export function reviewSummary(item: WorkItem): ReviewSummary {
  let blockingCount = 0;
  let suggestedCount = 0;
  for (const f of item.findings) {
    if (f.severity === "blocking") blockingCount++;
    else suggestedCount++;
  }
  if (item.state === "review") {
    return { status: "pending", blockingCount, suggestedCount };
  }
  if (item.state === "fix" && blockingCount > 0) {
    return { status: "failed", blockingCount, suggestedCount };
  }
  if (
    item.state === "test" ||
    item.state === "integration" ||
    item.state === "integrated"
  ) {
    return { status: "passed", blockingCount, suggestedCount };
  }
  return { status: "none", blockingCount, suggestedCount };
}

export type TestStatus = "skipped" | "pending" | "passed" | "failed";

export interface TestSummary {
  status: TestStatus;
  kind: string;
}

/** Summarizes an item's testing step for the Tasks table. */
export function testSummary(item: WorkItem): TestSummary {
  const kind = item.test_kind || "";
  if (item.skip_test || !kind) {
    return { status: "skipped", kind };
  }
  if (item.state === "integration" || item.state === "integrated") {
    return { status: "passed", kind };
  }
  if (
    item.state === "fix" &&
    item.findings.some((f) => f.severity === "blocking")
  ) {
    return { status: "failed", kind };
  }
  return { status: "pending", kind };
}

export interface ResolvedPlanRef {
  ref: string;
  block?: PlanBlock;
}

/** Resolves item.refs (§N.M, K1, E1, or block UUID) against the plan document's blocks. */
export function resolveRefBlocks(
  refs: string[],
  blocks: PlanBlock[],
): ResolvedPlanRef[] {
  return refs.map((raw) => {
    const trimmed = raw.trim();
    const num = trimmed.replace(/^§/, "");
    const lower = trimmed.toLowerCase();
    const match = blocks.find(
      (b) =>
        b.id === trimmed ||
        (b.ref && b.ref.toLowerCase() === lower) ||
        b.number === num,
    );
    return { ref: trimmed, block: match };
  });
}

/** Formats elapsed time since an ISO timestamp (e.g. "12m", "3h", "2d"). */
export function formatElapsed(
  iso?: string,
  nowMs = Date.now(),
  unitMin = "p",
  unitHour = "ó",
  unitDay = "n",
): string {
  if (!iso) return "—";
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return "—";
  const diffMin = Math.max(0, Math.floor((nowMs - ms) / 60000));
  if (diffMin < 60) return `${diffMin}${unitMin}`;
  const diffHours = Math.floor(diffMin / 60);
  if (diffHours < 24) return `${diffHours}${unitHour}`;
  return `${Math.floor(diffHours / 24)}${unitDay}`;
}

/** Formats a run duration in milliseconds cleanly. */
export function formatDurationMs(ms: number): string {
  if (ms < 1000) return `${ms} ms`;
  const sec = ms / 1000;
  if (sec < 60) return `${sec.toFixed(1)} s`;
  const min = Math.floor(sec / 60);
  const rem = Math.round(sec % 60);
  return `${min}m ${rem}s`;
}

/** Resolves an actor handle or display name from the actors map. */
export function actorLabel(
  actors: Map<string, Actor> | undefined,
  id?: string,
): string {
  if (!id) return "—";
  const a = actors?.get(id);
  if (!a) return id.slice(0, 8);
  return a.kind === "agent" ? `@${a.handle}` : a.display_name || `@${a.handle}`;
}

/** The tester's latest result for an E point (docs/27 10.1): the plan branch's integration test wins over an item's test. */
export interface TesterResult {
  ok: boolean;
  actual?: string;
  environment: string;
  planLevel: boolean;
}

export function testerResults(
  reports: TestReport[],
): Map<string, TesterResult> {
  const out = new Map<string, TesterResult>();
  const ordered = [...reports].sort((a, b) =>
    a.created_at.localeCompare(b.created_at),
  );
  // Items first, then the plan branch: a later write wins, so the plan's latest report is the last word.
  for (const planLevel of [false, true]) {
    for (const r of ordered) {
      if (!r.work_item_id !== planLevel) continue;
      for (const st of r.steps) {
        if (!st.ref) continue;
        out.set(st.ref.toUpperCase(), {
          ok: st.ok,
          actual: st.actual ?? undefined,
          environment: r.environment,
          planLevel,
        });
      }
    }
  }
  return out;
}

/** Replaces Bruno's {{name}} variables; returns the text and the names without a value. */
export function substituteVars(
  text: string,
  vars: Record<string, string>,
): { text: string; missing: string[] } {
  const missing = new Set<string>();
  const out = text.replace(
    /\{\{\s*([\w.-]+)\s*\}\}/g,
    (whole, name: string) => {
      if (Object.hasOwn(vars, name)) return vars[name]!;
      missing.add(name);
      return whole;
    },
  );
  return { text: out, missing: [...missing] };
}

/** The path and query a request URL has in the preview: an absolute URL's own, else the URL with a leading slash. */
export function previewPath(url: string): string {
  const trimmed = url.trim();
  if (/^https?:\/\//i.test(trimmed)) {
    try {
      const u = new URL(trimmed);
      return u.pathname + u.search;
    } catch {
      return "/";
    }
  }
  return trimmed.startsWith("/") ? trimmed : "/" + trimmed;
}

/**
 * The case of a test report about a file of the repository: Bruno names its requests relative to the collection
 * (results/save.bru for bruno/results/save.bru).
 */
export function caseForFile<T extends { file: string; name: string }>(
  cases: T[],
  path: string,
  name?: string,
): T | undefined {
  return cases.find(
    (c) =>
      (c.file === path || (c.file !== "" && path.endsWith("/" + c.file))) &&
      (name === undefined || c.name === name),
  );
}
