// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertCircle, CheckCircle2, Play } from "lucide-react";
import { useActors } from "@/features/identity";
import { Button, Checkbox, Dialog, Input, Notice, Select, Switch, toast } from "@/shared/ui";
import { usePlanBudget, usePlanTransition, useStartPlanWork, type PlanDetail } from "../api";

/** "Mehet ▶" dialog: checks readiness and transitions draft -> ready, or launches F2 breakdown via POST /plans/{id}/go. */
export function PlanReadyDialog({
  open,
  onOpenChange,
  detail,
  onStarted,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  detail: PlanDetail;
  onStarted?: () => void;
}) {
  const { t } = useTranslation("plans");
  const actors = useActors().data;
  const budgetQuery = usePlanBudget(detail.plan.id, open);
  const transition = usePlanTransition();
  const startWork = useStartPlanWork();

  const [orchestratorId, setOrchestratorId] = useState("");
  const [workerIds, setWorkerIds] = useState<string[]>([]);
  const [parallelism, setParallelism] = useState("");
  const [budgetRuns, setBudgetRuns] = useState("");
  const [targetEnvironment, setTargetEnvironment] = useState("");
  const [approveBreakdown, setApproveBreakdown] = useState(true);

  const activeAgents = useMemo(
    () =>
      [...(actors?.values() ?? [])]
        .filter((a) => a.kind === "agent" && a.state !== "archived")
        .sort((a, b) => a.handle.localeCompare(b.handle)),
    [actors],
  );
  const orchestrators = useMemo(
    () => activeAgents.filter((a) => !a.agent_role || a.agent_role === "orchestrator" || a.agent_role === "general"),
    [activeAgents],
  );
  const workers = useMemo(
    () =>
      activeAgents.filter(
        (a) => a.id !== orchestratorId && (!a.agent_role || a.agent_role === "worker" || a.agent_role === "general"),
      ),
    [activeAgents, orchestratorId],
  );

  const blocked = detail.not_ready;
  const readyOk = detail.plan.state === "ready" || (detail.plan.state === "draft" && blocked.length === 0);
  const isGoMode = Boolean(orchestratorId) || detail.plan.state === "ready";
  const canGo = readyOk && Boolean(orchestratorId) && workerIds.length > 0;
  const canReadyOnly = detail.plan.state === "draft" && blocked.length === 0 && !orchestratorId && workerIds.length === 0;
  const canConfirm = isGoMode ? canGo : canReadyOnly;
  const pending = transition.isPending || startWork.isPending;

  function toggleWorker(id: string) {
    setWorkerIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  }

  function confirm() {
    if (isGoMode) {
      if (!canGo) return;
      const par = Number(parallelism);
      const bud = Number(budgetRuns);
      startWork.mutate(
        {
          planId: detail.plan.id,
          body: {
            orchestrator_id: orchestratorId,
            worker_ids: workerIds,
            parallelism: Number.isFinite(par) && par >= 1 ? par : undefined,
            budget_runs: Number.isFinite(bud) && bud >= 1 ? bud : undefined,
            target_environment: targetEnvironment.trim() || undefined,
            approve_breakdown: approveBreakdown,
          },
        },
        {
          onSuccess: () => {
            toast(t("ready.started", { ref: detail.plan.ref }));
            onOpenChange(false);
            onStarted?.();
          },
          onError: (err) => toast(err instanceof Error ? err.message : String(err), { tone: "danger" }),
        },
      );
      return;
    }

    transition.mutate(
      { planId: detail.plan.id, action: "ready" },
      {
        onSuccess: (p) => {
          toast(t("actions.updated", { state: t(`states.${p.state}`) }));
          onOpenChange(false);
        },
        onError: (err) => toast(err instanceof Error ? err.message : String(err), { tone: "danger" }),
      },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("ready.title", { ref: detail.plan.ref })}
      description={t("ready.summary")}
      closeLabel={t("ready.close")}
      size="lg"
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t("ready.cancel")}</Button>
          <Button variant="primary" icon={<Play className="size-4" />} disabled={!canConfirm} loading={pending} onClick={confirm}>
            {isGoMode ? t("ready.confirmGo") : t("ready.confirm")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 rounded-md border border-border bg-surface-sunken p-3 text-meta">
          <dt className="text-fg-muted">{t("ready.file")}</dt>
          <dd className="font-mono text-fg">{detail.plan.file_path}</dd>
          <dt className="text-fg-muted">{t("ready.branch")}</dt>
          <dd className="font-mono text-fg">{detail.plan.plan_branch}</dd>
        </dl>

        {blocked.length === 0 ? (
          <Notice tone="success" icon={<CheckCircle2 className="size-4" />}>
            {t("ready.checksOk")}
          </Notice>
        ) : (
          <Notice tone="warning" icon={<AlertCircle className="size-4" />}>
            <p className="font-medium">{t("ready.checksBlocked")}</p>
            <ul className="mt-1 list-disc space-y-0.5 pl-4 text-meta">
              {blocked.map((reason, idx) => (
                <li key={idx}>{reason}</li>
              ))}
            </ul>
          </Notice>
        )}

        <fieldset className="flex flex-col gap-3 rounded-lg border border-border bg-surface-sunken p-3">
          <legend className="px-1 text-meta font-semibold text-fg-muted">{t("ready.f2Section")}</legend>
          <p className="text-meta text-fg-subtle">{t("ready.f2Hint")}</p>

          <label className="flex flex-col gap-1 text-meta">
            <span className="font-medium text-fg">{t("ready.f2Orchestrator")}</span>
            <Select
              value={orchestratorId}
              onChange={(e) => {
                const next = e.target.value;
                setOrchestratorId(next);
                setWorkerIds((prev) => prev.filter((id) => id !== next));
              }}
            >
              <option value="">{t("ready.f2OrchestratorPlaceholder")}</option>
              {orchestrators.map((a) => (
                <option key={a.id} value={a.id}>
                  @{a.handle} ({a.display_name})
                </option>
              ))}
            </Select>
          </label>

          <div className="flex flex-col gap-1.5 text-meta">
            <span className="font-medium text-fg">{t("ready.f2Workers")}</span>
            {workers.length === 0 ? (
              <p className="text-meta text-fg-subtle">{t("ready.f2WorkersEmpty")}</p>
            ) : (
              <div className="grid max-h-36 grid-cols-1 gap-1.5 overflow-y-auto sm:grid-cols-2">
                {workers.map((w) => {
                  const checked = workerIds.includes(w.id);
                  const id = `plan-ready-worker-${w.id}`;
                  return (
                    <label
                      key={w.id}
                      htmlFor={id}
                      className="flex cursor-pointer items-center gap-2 rounded border border-border bg-surface px-2.5 py-1.5 text-ui"
                    >
                      <Checkbox id={id} checked={checked} onCheckedChange={() => toggleWorker(w.id)} />
                      <span className="truncate font-mono text-meta">@{w.handle}</span>
                    </label>
                  );
                })}
              </div>
            )}
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <label className="flex flex-col gap-1 text-meta">
              <span className="font-medium text-fg">{t("ready.f2Parallelism")}</span>
              <Input
                type="number"
                min={1}
                max={20}
                value={parallelism}
                onChange={(e) => setParallelism(e.target.value)}
                placeholder={String(Math.max(1, workerIds.length || 1))}
              />
            </label>
            <label className="flex flex-col gap-1 text-meta">
              <span className="font-medium text-fg">{t("ready.f2Budget")}</span>
              <Input
                type="number"
                min={1}
                value={budgetRuns}
                onChange={(e) => setBudgetRuns(e.target.value)}
                placeholder={t("ready.f2BudgetPlaceholder")}
              />
            </label>
            <label className="flex flex-col gap-1 text-meta">
              <span className="font-medium text-fg">{t("ready.f2Environment")}</span>
              <Input
                type="text"
                maxLength={100}
                value={targetEnvironment}
                onChange={(e) => setTargetEnvironment(e.target.value)}
                placeholder={t("ready.f2EnvironmentPlaceholder")}
              />
            </label>
          </div>

          <label className="flex items-center justify-between gap-2 text-meta">
            <span className="font-medium text-fg">{t("ready.f2ApproveBreakdown")}</span>
            <Switch checked={approveBreakdown} onCheckedChange={setApproveBreakdown} />
          </label>

          {budgetQuery.data && (budgetQuery.data.plan_estimate || (budgetQuery.data.accounts?.length ?? 0) > 0) ? (
            <div className="flex flex-col gap-1 rounded-md border border-border bg-surface p-2.5 text-meta text-fg-muted">
              <p>
                {t("ready.f2CostEstimate", {
                  min: budgetQuery.data.plan_estimate?.estimated_runs_min ?? 4,
                  max: budgetQuery.data.plan_estimate?.estimated_runs_max ?? 8,
                })}
              </p>
              {budgetQuery.data.plan_estimate && budgetQuery.data.plan_estimate.estimated_weekly_pct > 0 ? (
                <p>
                  {t("ready.f2CostMeasured", {
                    pct: budgetQuery.data.plan_estimate.estimated_weekly_pct.toFixed(1),
                    s: budgetQuery.data.plan_estimate.s_items,
                    m: budgetQuery.data.plan_estimate.m_items,
                  })}
                </p>
              ) : null}
              {(budgetQuery.data.accounts ?? []).map((acc) => (
                <p key={acc.account_key} className="font-mono">
                  {t("ready.f2AccountBudget", {
                    label: acc.label || acc.account_key,
                    used: acc.daily_used_pct.toFixed(0),
                    allow: acc.daily_allowance_pct.toFixed(0),
                    rem: acc.daily_remaining_pct.toFixed(0),
                  })}
                </p>
              ))}
            </div>
          ) : null}
        </fieldset>
      </div>
    </Dialog>
  );
}
