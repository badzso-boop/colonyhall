// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, CheckCircle2, Clock, Loader2, Square, XCircle } from "lucide-react";
import { cn } from "@/shared/lib";
import { Badge } from "@/shared/ui";
import type { TestRun, TestRunLevel, TestRunStatus } from "../api";
import { TEST_LEVELS, formatDuration, isRunningStatus, runStatusTone } from "../model";

function StatusIcon({ status }: { status: TestRunStatus }) {
  switch (status) {
    case "passed":
      return <CheckCircle2 className="size-3.5 shrink-0 text-success" aria-hidden />;
    case "failed":
    case "error":
      return <XCircle className="size-3.5 shrink-0 text-danger" aria-hidden />;
    case "running":
      return <Loader2 className="size-3.5 shrink-0 animate-spin text-info" aria-hidden />;
    case "queued":
      return <Clock className="size-3.5 shrink-0 text-warning" aria-hidden />;
    case "cancelled":
      return <Square className="size-3.5 shrink-0 text-fg-subtle" aria-hidden />;
  }
}

function useNowTick(active: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [active]);
  return now;
}

function effectiveDuration(run: TestRun, nowMs: number): number {
  if (run.status === "running" && run.started_at) {
    const start = new Date(run.started_at).getTime();
    if (Number.isFinite(start) && nowMs > start) return nowMs - start;
  }
  return run.duration_ms;
}

export interface LevelBarsProps {
  levelRuns: Record<TestRunLevel, TestRun | undefined>;
  selectedRunId?: string;
  compact?: boolean;
  onSelectRun: (runId: string) => void;
}

export function LevelBars({ levelRuns, selectedRunId, compact, onSelectRun }: LevelBarsProps) {
  const { t } = useTranslation("testruns");
  const anyRunning = TEST_LEVELS.some((lv) => levelRuns[lv]?.status === "running");
  const nowMs = useNowTick(anyRunning);

  return (
    <div role="list" aria-label={t("levels.label")} className={cn("flex flex-col", compact ? "gap-1.5" : "gap-2")}>
      {TEST_LEVELS.map((level) => {
        const run = levelRuns[level];
        if (!run) {
          return (
            <div
              key={level}
              role="listitem"
              className="flex items-center gap-3 rounded-md border border-border bg-surface-sunken px-3 py-2 text-meta text-fg-subtle"
            >
              <span className="w-24 shrink-0 font-medium text-fg-muted">{t(`levels.${level}`)}</span>
              <div className="h-2 flex-1 rounded-full bg-border" />
              <span className="shrink-0">{t("summary.noRun")}</span>
            </div>
          );
        }

        const done = run.passed + run.failed + run.skipped;
        const denom = Math.max(run.total, done);
        const passedPct = denom > 0 ? (run.passed / denom) * 100 : 0;
        const failedPct = denom > 0 ? (run.failed / denom) * 100 : 0;
        const skippedPct = denom > 0 ? (run.skipped / denom) * 100 : 0;
        const selected = run.id === selectedRunId;
        const duration = effectiveDuration(run, nowMs);

        return (
          <div key={level} role="listitem">
            <button
              type="button"
              aria-current={selected ? "true" : undefined}
              onClick={() => onSelectRun(run.id)}
              className={cn(
                "flex w-full flex-col gap-1.5 rounded-md border px-3 py-2 text-left transition-colors sm:flex-row sm:items-center sm:gap-3",
                selected ? "border-accent bg-accent-soft" : "border-border bg-surface hover:bg-surface-sunken",
              )}
            >
              <div className="flex items-center justify-between gap-2 sm:w-24 sm:shrink-0">
                <span className="text-ui font-medium text-fg">{t(`levels.${level}`)}</span>
                <span className="flex items-center gap-1 sm:hidden">
                  <StatusIcon status={run.status} />
                  <Badge tone={runStatusTone(run.status)}>{t(`status.${run.status}`)}</Badge>
                </span>
              </div>

              <div className="flex h-2 w-full flex-1 overflow-hidden rounded-full bg-surface-sunken" aria-hidden>
                {denom === 0 && isRunningStatus(run.status) ? (
                  <div className="h-full w-1/3 animate-pulse rounded-full bg-info" />
                ) : (
                  <>
                    {passedPct > 0 ? <div className="h-full bg-success" style={{ width: `${passedPct}%` }} /> : null}
                    {failedPct > 0 ? <div className="h-full bg-danger" style={{ width: `${failedPct}%` }} /> : null}
                    {skippedPct > 0 ? <div className="h-full bg-warning" style={{ width: `${skippedPct}%` }} /> : null}
                  </>
                )}
              </div>

              <div className="tabular flex flex-wrap items-center gap-2 text-meta">
                <span className="text-fg-muted">{t("summary.progress", { done, total: denom })}</span>
                {run.passed > 0 ? <span className="text-success">{t("summary.passed", { count: run.passed })}</span> : null}
                {run.failed > 0 ? <span className="font-semibold text-danger">{t("summary.failed", { count: run.failed })}</span> : null}
                {!compact && run.skipped > 0 ? <span className="text-fg-subtle">{t("summary.skipped", { count: run.skipped })}</span> : null}
                {run.flaky > 0 ? (
                  <Badge tone="warning">
                    <AlertTriangle className="size-3" aria-hidden />
                    {t("summary.flaky", { count: run.flaky })}
                  </Badge>
                ) : null}
                <span className="hidden items-center gap-1 sm:inline-flex">
                  <StatusIcon status={run.status} />
                  <Badge tone={runStatusTone(run.status)}>{t(`status.${run.status}`)}</Badge>
                </span>
                {duration > 0 ? <span className="text-fg-subtle">{formatDuration(duration)}</span> : null}
              </div>
            </button>
          </div>
        );
      })}
    </div>
  );
}
