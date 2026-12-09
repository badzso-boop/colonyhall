// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import type { QueryClient } from "@tanstack/react-query";
import { i18n } from "@/shared/i18n";
import { onResync, onUntypedEvent } from "@/shared/api";
import { testRunKeys, type TestCase, type TestCaseList, type TestRun } from "./api";
import { parseCasesEvent, parseRunEvent, type ParsedCaseBrief, type ParsedRunEvent } from "./model";
import { deliverWatchNotification, useWatchRuns } from "./watch";

function applyRunEvent(run: TestRun, ev: ParsedRunEvent): TestRun {
  if (run.id !== ev.run_id) return run;
  return {
    ...run,
    status: ev.status,
    exit_code: ev.exit_code ?? run.exit_code,
    total: ev.total,
    passed: ev.passed,
    failed: ev.failed,
    skipped: ev.skipped,
    flaky: ev.flaky,
    commit: ev.commit ?? run.commit,
    ref: ev.ref ?? run.ref,
  };
}

function briefToCase(runId: string, b: ParsedCaseBrief): TestCase {
  return {
    id: `${runId}:${b.seq}`,
    run_id: runId,
    seq: b.seq,
    file: b.file,
    name: b.name,
    status: b.status,
    duration_ms: b.duration_ms,
    message: "",
    location: b.location ?? "",
    retried: false,
    attachments: [],
    created_at: "",
  };
}

function mergeCases(list: TestCaseList | undefined, runId: string, incoming: ParsedCaseBrief[]): TestCaseList | undefined {
  if (!list) return undefined;
  const seen = new Set(list.cases.map((c) => c.seq));
  const added = incoming.filter((b) => !seen.has(b.seq)).map((b) => briefToCase(runId, b));
  if (added.length === 0) return list;
  return { ...list, cases: [...list.cases, ...added].sort((a, b) => a.seq - b.seq) };
}

function summarizeWatched(ev: ParsedRunEvent): string {
  return i18n.t(`testruns:watch.summary.${ev.status}`, {
    passed: ev.passed,
    failed: ev.failed,
    total: ev.total,
  });
}

export function registerTestRunEvents(qc: QueryClient): () => void {
  const handleRun = (data: unknown, invalidateList: boolean) => {
    const ev = parseRunEvent(data);
    if (!ev) return;
    qc.setQueriesData<TestRun[]>({ queryKey: ["testruns", "list"] }, (old) =>
      old ? old.map((r) => applyRunEvent(r, ev)) : old,
    );
    qc.setQueryData<TestRun>(testRunKeys.one(ev.run_id), (old) => (old ? applyRunEvent(old, ev) : old));
    if (invalidateList) {
      void qc.invalidateQueries({ queryKey: ["testruns", "list"] });
    }
    if (ev.status !== "queued" && ev.status !== "running") {
      void qc.invalidateQueries({ queryKey: testRunKeys.cases(ev.run_id) });
      const watched = useWatchRuns.getState().consume(ev.run_id);
      if (watched) {
        deliverWatchNotification(watched.label, summarizeWatched(ev), ev.status === "failed" || ev.status === "error");
      }
    }
  };

  const handleCases = (data: unknown) => {
    const ev = parseCasesEvent(data);
    if (!ev || ev.cases.length === 0) return;

    let addedPassed = 0;
    let addedFailed = 0;
    let addedSkipped = 0;
    for (const c of ev.cases) {
      if (c.status === "passed") addedPassed++;
      else if (c.status === "failed") addedFailed++;
      else addedSkipped++;
    }

    const bumpCounts = (run: TestRun): TestRun => {
      if (run.id !== ev.run_id) return run;
      const nextTotal = Math.max(run.total, run.passed + run.failed + run.skipped + ev.cases.length);
      return {
        ...run,
        total: nextTotal,
        passed: run.passed + addedPassed,
        failed: run.failed + addedFailed,
        skipped: run.skipped + addedSkipped,
      };
    };

    qc.setQueriesData<TestRun[]>({ queryKey: ["testruns", "list"] }, (old) => (old ? old.map(bumpCounts) : old));
    qc.setQueryData<TestRun>(testRunKeys.one(ev.run_id), (old) => (old ? bumpCounts(old) : old));
    qc.setQueryData<TestCaseList>(testRunKeys.cases(ev.run_id), (old) => mergeCases(old, ev.run_id, ev.cases));

    if (addedFailed > 0) {
      void qc.invalidateQueries({ queryKey: testRunKeys.cases(ev.run_id) });
    }
  };

  const offs = [
    onUntypedEvent("testrun.requested", (d) => handleRun(d, true)),
    onUntypedEvent("testrun.started", (d) => handleRun(d, true)),
    onUntypedEvent("testrun.cases", handleCases),
    onUntypedEvent("testrun.finished", (d) => handleRun(d, true)),
    onResync(() => void qc.invalidateQueries({ queryKey: testRunKeys.all })),
  ];
  return () => offs.forEach((off) => off());
}
