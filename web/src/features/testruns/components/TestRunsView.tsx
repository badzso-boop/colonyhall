// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { ArrowLeft, Bell, BellRing, ExternalLink, FlaskConical, Play, RotateCw, SquareTerminal } from "lucide-react";
import { AgentFileSheet } from "@/features/files";
import { useActors } from "@/features/identity";
import { TerminalPane } from "@/features/terminals";
import { useWidth } from "@/shared/hooks";
import { Badge, Button, EmptyState, Notice, Sheet, Skeleton, toast } from "@/shared/ui";
import { useTestCases, useTestRuns } from "../api";
import {
  buildFlakySet,
  diffCases,
  findPreviousRun,
  isRunningStatus,
  pickLevelRuns,
  runStatusTone,
  shortCommit,
} from "../model";
import { requestWatchPermission, useWatchRuns } from "../watch";
import { LevelBars } from "./LevelBars";
import { RunPicker } from "./RunPicker";
import { RunTestsDialog } from "./RunTestsDialog";
import { TestTree } from "./TestTree";

export interface TestRunsViewProps {
  projectId?: string;
  planId?: string;
  workItemId?: string;
  channelId?: string;
  defaultRef?: string;
  compact?: boolean;
  standaloneHref?: string;
}

/**
 * Reusable live test runs view (Focus plan §10.5, §12.3): per-level progress bars,
 * run picker & comparison, test tree with failure details/attachments, rerun dialog,
 * terminal output sheet, and phone compact mode with "Watch" notification.
 */
export function TestRunsView({
  projectId,
  planId,
  workItemId,
  channelId,
  defaultRef,
  compact: compactProp,
  standaloneHref,
}: TestRunsViewProps) {
  const { t } = useTranslation("testruns");
  const width = useWidth();
  const compact = compactProp ?? width === "narrow";
  const actors = useActors();

  const runsQuery = useTestRuns({ projectId, planId, workItemId, limit: 50 });
  const runs = useMemo(() => runsQuery.data ?? [], [runsQuery.data]);

  const [selectedRunId, setSelectedRunId] = useState<string | undefined>(undefined);
  const [compareMode, setCompareMode] = useState<string>("auto");
  const [runDialogOpen, setRunDialogOpen] = useState(false);
  const [terminalOpen, setTerminalOpen] = useState(false);
  const [terminalName, setTerminalName] = useState("");
  const [fileTarget, setFileTarget] = useState<{ file: string; line?: number } | null>(null);

  const activeRun = useMemo(() => {
    if (selectedRunId) {
      const found = runs.find((r) => r.id === selectedRunId);
      if (found) return found;
    }
    return runs[0];
  }, [runs, selectedRunId]);

  const levelRuns = useMemo(() => pickLevelRuns(runs, activeRun?.id), [runs, activeRun?.id]);

  const previousRun = useMemo(() => {
    if (!activeRun || compareMode === "none") return undefined;
    if (compareMode === "auto") return findPreviousRun(activeRun, runs);
    return runs.find((r) => r.id === compareMode);
  }, [activeRun, compareMode, runs]);

  const casesQuery = useTestCases(activeRun?.id, Boolean(activeRun));
  const prevCasesQuery = useTestCases(previousRun?.id, Boolean(previousRun));

  const cases = useMemo(() => casesQuery.data?.cases ?? [], [casesQuery.data?.cases]);
  const flakySet = useMemo(() => buildFlakySet(casesQuery.data?.flaky), [casesQuery.data?.flaky]);
  const diff = useMemo(
    () => (previousRun ? diffCases(cases, prevCasesQuery.data?.cases) : new Map()),
    [cases, prevCasesQuery.data?.cases, previousRun],
  );

  const diffCounts = useMemo(() => {
    let newFailures = 0;
    let fixed = 0;
    let slower = 0;
    for (const d of diff.values()) {
      if (d.newFailure) newFailures++;
      if (d.fixed) fixed++;
      if (d.slower2x) slower++;
    }
    return { newFailures, fixed, slower };
  }, [diff]);

  const runnerActor = activeRun?.runner_id ? actors.data?.get(activeRun.runner_id) : undefined;
  const canOpenTerminal = runnerActor?.kind === "agent";
  const canOpenFile = Boolean(canOpenTerminal && channelId);

  const watched = useWatchRuns((s) => (activeRun ? Boolean(s.watched[activeRun.id]) : false));
  const watchRun = useWatchRuns((s) => s.watch);
  const unwatchRun = useWatchRuns((s) => s.unwatch);

  const activeProjectId = projectId ?? activeRun?.project_id;
  const activePlanId = planId ?? activeRun?.plan_id;
  const activeWorkItemId = workItemId ?? activeRun?.work_item_id;

  function toggleWatch() {
    if (!activeRun) return;
    if (watched) {
      unwatchRun(activeRun.id);
      return;
    }
    requestWatchPermission();
    const label = `${t(`levels.${activeRun.level}`)}${activeRun.ref ? ` · ${activeRun.ref}` : ""}`;
    watchRun({ runId: activeRun.id, label });
    toast(t("watch.started"));
  }

  if (runsQuery.isPending) {
    return (
      <div className="flex flex-col gap-3">
        <Skeleton className="h-10 w-full" />
        <Skeleton className="h-24 w-full" />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-ui">
          {activeRun ? (
            <>
              <Badge tone={runStatusTone(activeRun.status)}>{t(`status.${activeRun.status}`)}</Badge>
              {activeRun.ref ? <span className="font-mono text-meta text-fg">{activeRun.ref}</span> : null}
              {activeRun.commit ? <span className="font-mono text-meta text-fg-muted">@ {shortCommit(activeRun.commit)}</span> : null}
            </>
          ) : (
            <span className="text-meta text-fg-muted">{t("tree.emptyRuns")}</span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {activeRun && isRunningStatus(activeRun.status) ? (
            <Button
              size="sm"
              variant={watched ? "secondary" : "ghost"}
              icon={watched ? <BellRing className="size-3.5" /> : <Bell className="size-3.5" />}
              aria-pressed={watched}
              onClick={toggleWatch}
            >
              {watched ? t("actions.watching") : t("actions.watch")}
            </Button>
          ) : null}

          {activeRun && canOpenTerminal ? (
            <Button
              size="sm"
              variant="ghost"
              icon={<SquareTerminal className="size-3.5" />}
              onClick={() => {
                setTerminalName("");
                setTerminalOpen(true);
              }}
            >
              {t("actions.terminal")}
            </Button>
          ) : null}

          {activeRun?.url ? (
            <a
              href={activeRun.url}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex h-8 items-center gap-1 rounded-md border border-border bg-surface px-2.5 text-meta font-medium text-fg hover:bg-surface-sunken"
            >
              <ExternalLink className="size-3.5" aria-hidden />
              {t("actions.openCi")}
            </a>
          ) : null}

          {standaloneHref ? (
            <Link
              to={standaloneHref}
              className="inline-flex h-8 items-center gap-1 rounded-md border border-border bg-surface px-2.5 text-meta font-medium text-fg hover:bg-surface-sunken"
            >
              <ExternalLink className="size-3.5" aria-hidden />
              {t("openStandalone")}
            </Link>
          ) : null}

          {activeProjectId ? (
            <Button
              size="sm"
              variant="primary"
              icon={activeRun ? <RotateCw className="size-3.5" /> : <Play className="size-3.5" />}
              onClick={() => setRunDialogOpen(true)}
            >
              {activeRun ? t("actions.rerun") : t("actions.run")}
            </Button>
          ) : null}
        </div>
      </div>

      <LevelBars
        levelRuns={levelRuns}
        selectedRunId={activeRun?.id}
        compact={compact}
        onSelectRun={(id) => {
          setSelectedRunId(id);
          setCompareMode("auto");
        }}
      />

      {runs.length > 0 ? (
        <RunPicker
          runs={runs}
          selectedRun={activeRun}
          compareMode={compareMode}
          diffCounts={diffCounts}
          onSelectRun={(id) => {
            setSelectedRunId(id);
            setCompareMode("auto");
          }}
          onChangeCompare={setCompareMode}
        />
      ) : null}

      {activeRun ? (
        casesQuery.isPending ? (
          <Skeleton className="h-32 w-full" />
        ) : cases.length === 0 ? (
          activeRun.source === "ci" ? (
            <Notice tone="info">{t("tree.ciSummary", { status: t(`status.${activeRun.status}`) })}</Notice>
          ) : activeRun.format === "raw" || activeRun.format === "" ? (
            <Notice tone={activeRun.status === "failed" || activeRun.status === "error" ? "danger" : "info"}>
              {t("tree.rawSummary", {
                command: activeRun.command || "—",
                code: activeRun.exit_code ?? "—",
              })}
            </Notice>
          ) : (
            <EmptyState icon={<FlaskConical className="size-7" />} title={t("tree.emptyCases")} />
          )
        ) : (
          <TestTree
            cases={cases}
            diff={diff}
            flakySet={flakySet}
            compact={compact}
            canOpenFile={canOpenFile}
            onOpenLocation={(file, line) => setFileTarget({ file, line })}
          />
        )
      ) : (
        <EmptyState
          icon={<FlaskConical className="size-8" />}
          title={t("tree.emptyRuns")}
          action={
            activeProjectId ? (
              <Button variant="primary" icon={<Play className="size-4" />} onClick={() => setRunDialogOpen(true)}>
                {t("actions.run")}
              </Button>
            ) : undefined
          }
        />
      )}

      {activeProjectId ? (
        <RunTestsDialog
          open={runDialogOpen}
          onOpenChange={setRunDialogOpen}
          projectId={activeProjectId}
          planId={activePlanId}
          workItemId={activeWorkItemId}
          defaultLevel={activeRun?.level}
          defaultRef={activeRun?.ref || defaultRef}
          onStarted={(created) => {
            if (created[0]) setSelectedRunId(created[0].id);
          }}
        />
      ) : null}

      {canOpenTerminal && runnerActor ? (
        <Sheet
          open={terminalOpen}
          onOpenChange={setTerminalOpen}
          title={t("terminal.title")}
          description={`@${runnerActor.handle}`}
          closeLabel={t("common:close")}
        >
          <div className="-m-4 flex h-[calc(100dvh-5rem)] flex-col sm:h-[calc(100dvh-4.5rem)]">
            {terminalName ? (
              <div className="border-b border-border px-3 py-1.5">
                <Button size="sm" variant="ghost" icon={<ArrowLeft className="size-3.5" />} onClick={() => setTerminalName("")}>
                  {t("terminal.backToList")}
                </Button>
              </div>
            ) : null}
            <div className="min-h-0 flex-1">
              <TerminalPane agentId={runnerActor.id} name={terminalName} onSelectTerminal={setTerminalName} />
            </div>
          </div>
        </Sheet>
      ) : null}

      {canOpenFile && runnerActor && channelId ? (
        <AgentFileSheet
          agentId={runnerActor.id}
          channelId={channelId}
          handle={runnerActor.handle}
          path={fileTarget?.file ?? null}
          lines={fileTarget?.line ? { start: fileTarget.line, end: fileTarget.line } : undefined}
          onClose={() => setFileTarget(null)}
        />
      ) : null}
    </div>
  );
}
