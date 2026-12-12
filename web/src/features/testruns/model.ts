// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { BadgeTone } from "@/shared/ui";
import type { TestAttachment, TestCase, TestCaseKey, TestCaseStatus, TestRun, TestRunLevel, TestRunStatus } from "./api";

export const TEST_LEVELS: readonly TestRunLevel[] = ["unit", "integration", "e2e"];

export type CaseFilter = "all" | "failed" | "flaky" | "changed";

export interface CaseDiff {
  newFailure: boolean;
  fixed: boolean;
  slower2x: boolean;
  prevDurationMs?: number;
}

export interface FileGroup {
  file: string;
  cases: TestCase[];
  passed: number;
  failed: number;
  skipped: number;
  flaky: number;
  newFailures: number;
  fixed: number;
  slower: number;
  durationMs: number;
}

export interface ParsedRunEvent {
  run_id: string;
  project_id?: string;
  plan_id?: string;
  work_item_id?: string;
  host_id?: string;
  source: string;
  level: TestRunLevel;
  ref?: string;
  commit?: string;
  status: TestRunStatus;
  exit_code?: number;
  total: number;
  passed: number;
  failed: number;
  skipped: number;
  flaky: number;
}

export interface ParsedCaseBrief {
  seq: number;
  file: string;
  name: string;
  status: TestCaseStatus;
  duration_ms: number;
  location?: string;
}

export interface ParsedCasesEvent {
  run_id: string;
  cases: ParsedCaseBrief[];
}

const VALID_LEVELS = new Set<string>(TEST_LEVELS);
const VALID_RUN_STATUSES = new Set<string>(["queued", "running", "passed", "failed", "error", "cancelled"]);
const VALID_CASE_STATUSES = new Set<string>(["passed", "failed", "skipped"]);

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function num(v: unknown): number {
  return typeof v === "number" && Number.isFinite(v) ? v : 0;
}

function optStr(v: unknown): string | undefined {
  return typeof v === "string" && v !== "" ? v : undefined;
}

export function parseRunEvent(data: unknown): ParsedRunEvent | null {
  if (!isRecord(data)) return null;
  const run_id = optStr(data.run_id);
  const level = optStr(data.level);
  const status = optStr(data.status);
  const source = optStr(data.source);
  if (!run_id || !level || !status || !source) return null;
  if (!VALID_LEVELS.has(level) || !VALID_RUN_STATUSES.has(status)) return null;
  return {
    run_id,
    project_id: optStr(data.project_id),
    plan_id: optStr(data.plan_id),
    work_item_id: optStr(data.work_item_id),
    host_id: optStr(data.host_id),
    source,
    level: level as TestRunLevel,
    ref: optStr(data.ref),
    commit: optStr(data.commit),
    status: status as TestRunStatus,
    exit_code: typeof data.exit_code === "number" ? data.exit_code : undefined,
    total: num(data.total),
    passed: num(data.passed),
    failed: num(data.failed),
    skipped: num(data.skipped),
    flaky: num(data.flaky),
  };
}

export function parseCasesEvent(data: unknown): ParsedCasesEvent | null {
  if (!isRecord(data)) return null;
  const run_id = optStr(data.run_id);
  if (!run_id || !Array.isArray(data.cases)) return null;
  const cases: ParsedCaseBrief[] = [];
  for (const item of data.cases) {
    if (!isRecord(item)) continue;
    const name = optStr(item.name);
    const status = optStr(item.status);
    if (!name || !status || !VALID_CASE_STATUSES.has(status)) continue;
    cases.push({
      seq: num(item.seq),
      file: typeof item.file === "string" ? item.file : "",
      name,
      status: status as TestCaseStatus,
      duration_ms: num(item.duration_ms),
      location: optStr(item.location),
    });
  }
  return { run_id, cases };
}

export function isRunningStatus(status: TestRunStatus): boolean {
  return status === "queued" || status === "running";
}

export function runStatusTone(status: TestRunStatus): BadgeTone {
  switch (status) {
    case "passed":
      return "success";
    case "failed":
    case "error":
      return "danger";
    case "running":
      return "info";
    case "queued":
      return "warning";
    case "cancelled":
      return "neutral";
  }
}

export function caseStatusTone(status: TestCaseStatus): BadgeTone {
  switch (status) {
    case "passed":
      return "success";
    case "failed":
      return "danger";
    case "skipped":
      return "neutral";
  }
}

export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "0 ms";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  const totalSec = ms / 1000;
  if (totalSec < 60) return `${totalSec.toFixed(1)} s`;
  const mins = Math.floor(totalSec / 60);
  const secs = Math.floor(totalSec % 60);
  return `${mins}:${String(secs).padStart(2, "0")}`;
}

export function shortCommit(sha: string): string {
  const s = sha.trim();
  return s.length > 7 ? s.slice(0, 7) : s;
}

export function shortId(id: string): string {
  return id.length > 8 ? id.slice(0, 8) : id;
}

/** Picks the run to display for each of the 3 levels (selected run overrides its own level). */
export function pickLevelRuns(runs: TestRun[], selectedRunId?: string): Record<TestRunLevel, TestRun | undefined> {
  const out: Record<TestRunLevel, TestRun | undefined> = { unit: undefined, integration: undefined, e2e: undefined };
  for (const r of runs) {
    if (!out[r.level]) out[r.level] = r;
  }
  if (selectedRunId) {
    const sel = runs.find((r) => r.id === selectedRunId);
    if (sel) out[sel.level] = sel;
  }
  return out;
}

/** Finds the most recent run before `current` on the same level (and project if set). */
export function findPreviousRun(current: TestRun | undefined, runs: TestRun[]): TestRun | undefined {
  if (!current) return undefined;
  const idx = runs.findIndex((r) => r.id === current.id);
  const candidates = idx >= 0 ? runs.slice(idx + 1) : runs;
  return candidates.find(
    (r) =>
      r.id !== current.id &&
      r.level === current.level &&
      (!current.project_id || !r.project_id || r.project_id === current.project_id) &&
      r.status !== "queued",
  );
}

export function caseKey(file: string, name: string): string {
  return `${file}\0${name}`;
}

export function buildFlakySet(flaky: TestCaseKey[] | undefined): Set<string> {
  const set = new Set<string>();
  for (const k of flaky ?? []) set.add(caseKey(k.file, k.name));
  return set;
}

export function isCaseFlaky(c: TestCase, flakySet: Set<string>): boolean {
  return c.retried || flakySet.has(caseKey(c.file, c.name));
}

export function diffCases(current: TestCase[], previous: TestCase[] | undefined): Map<string, CaseDiff> {
  const out = new Map<string, CaseDiff>();
  if (!previous) return out;
  const prevMap = new Map<string, TestCase>();
  for (const c of previous) prevMap.set(caseKey(c.file, c.name), c);
  for (const c of current) {
    const prev = prevMap.get(caseKey(c.file, c.name));
    const newFailure = c.status === "failed" && prev?.status !== "failed";
    const fixed = c.status === "passed" && prev?.status === "failed";
    const slower2x = prev !== undefined && prev.duration_ms > 0 && c.duration_ms >= prev.duration_ms * 2;
    if (newFailure || fixed || slower2x) {
      out.set(caseKey(c.file, c.name), {
        newFailure,
        fixed,
        slower2x,
        prevDurationMs: prev?.duration_ms,
      });
    }
  }
  return out;
}

const CASE_STATUS_RANK: Record<TestCaseStatus, number> = { failed: 0, skipped: 1, passed: 2 };

export function groupCasesByFile(
  cases: TestCase[],
  diff: Map<string, CaseDiff>,
  flakySet: Set<string>,
  filter: CaseFilter,
  query: string,
): FileGroup[] {
  const q = query.trim().toLowerCase();
  const filtered = cases.filter((c) => {
    const key = caseKey(c.file, c.name);
    const d = diff.get(key);
    const flaky = isCaseFlaky(c, flakySet);
    if (filter === "failed" && c.status !== "failed") return false;
    if (filter === "flaky" && !flaky) return false;
    if (filter === "changed" && !d) return false;
    if (q) {
      const hay = `${c.file} ${c.name} ${c.message} ${c.location}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  const byFile = new Map<string, FileGroup>();
  for (const c of filtered) {
    let g = byFile.get(c.file);
    if (!g) {
      g = {
        file: c.file,
        cases: [],
        passed: 0,
        failed: 0,
        skipped: 0,
        flaky: 0,
        newFailures: 0,
        fixed: 0,
        slower: 0,
        durationMs: 0,
      };
      byFile.set(c.file, g);
    }
    g.cases.push(c);
    if (c.status === "passed") g.passed++;
    else if (c.status === "failed") g.failed++;
    else g.skipped++;
    if (isCaseFlaky(c, flakySet)) g.flaky++;
    const d = diff.get(caseKey(c.file, c.name));
    if (d?.newFailure) g.newFailures++;
    if (d?.fixed) g.fixed++;
    if (d?.slower2x) g.slower++;
    g.durationMs += c.duration_ms;
  }

  const groups = Array.from(byFile.values());
  for (const g of groups) {
    g.cases.sort((a, b) => CASE_STATUS_RANK[a.status] - CASE_STATUS_RANK[b.status] || a.seq - b.seq);
  }
  groups.sort((a, b) => {
    const af = a.failed > 0 ? 0 : 1;
    const bf = b.failed > 0 ? 0 : 1;
    if (af !== bf) return af - bf;
    if (a.failed !== b.failed) return b.failed - a.failed;
    return a.file.localeCompare(b.file);
  });
  return groups;
}

export function parseLocation(raw: string): { file: string; line?: number } | null {
  const s = raw.trim();
  if (!s) return null;
  // Matches path:line or path:line:col (supporting Windows drive letters like C:\foo.ts:12).
  const m = /^(.*):(\d+)(?::\d+)?$/.exec(s);
  if (m?.[1]) {
    const line = Number(m[2]);
    return Number.isFinite(line) && line > 0 ? { file: m[1], line } : { file: m[1] };
  }
  return { file: s };
}

export type AttachmentKind = "image" | "video" | "trace" | "other";

export function classifyAttachment(att: TestAttachment): AttachmentKind {
  const ct = att.content_type.toLowerCase();
  const name = att.name.toLowerCase();
  if (ct.startsWith("image/") || /\.(png|jpe?g|webp|gif)$/.test(name)) return "image";
  if (ct.startsWith("video/") || /\.(webm|mp4|mov)$/.test(name)) return "video";
  if (name.includes("trace") || ct === "application/zip" || name.endsWith(".zip")) return "trace";
  return "other";
}

/** A test run's attachment is read through its run (Q-59 option A). */
export function attachmentUrl(runId: string, fileId: string): string {
  return `/api/v1/test-runs/${encodeURIComponent(runId)}/attachments/${encodeURIComponent(fileId)}`;
}

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function isUuid(s: string): boolean {
  return UUID_RE.test(s.trim());
}

export function resolvePlanId(param: string, plans: Array<{ id: string; ref: string }> | undefined): string | undefined {
  if (!param) return undefined;
  if (isUuid(param)) return param;
  const upper = param.trim().toUpperCase();
  return plans?.find((p) => p.ref.toUpperCase() === upper || p.id === param)?.id;
}

export function resolveProjectId(param: string, projects: Array<{ id: string; name: string }> | undefined): string | undefined {
  if (!param) return undefined;
  if (isUuid(param)) return param;
  const target = param.trim();
  return projects?.find((p) => p.name === target || p.id === target)?.id;
}
