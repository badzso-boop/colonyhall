// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertCircle, CheckCircle2, Play } from "lucide-react";
import { useActors } from "@/features/identity";
import {
  Button,
  Checkbox,
  Dialog,
  Input,
  Notice,
  Select,
  Switch,
  toast,
} from "@/shared/ui";
import {
  usePlanBudget,
  usePlanRun,
  usePlans,
  usePlanTransition,
  useStartPlanWork,
  type PlanDetail,
} from "../api";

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
  const [reviewerIds, setReviewerIds] = useState<string[]>([]);
  const [testerIds, setTesterIds] = useState<string[]>([]);
  const [documenterId, setDocumenterId] = useState("");
  const [supervisorId, setSupervisorId] = useState("");

  // Issue 127 follow-up: the team of the channel's latest started plan is the
  // default, shown as a summary; "Change team" opens the pickers.
  const plans = usePlans(undefined, open);
  const previous = useMemo(
    () =>
      (plans.data ?? [])
        .filter(
          (p) =>
            p.id !== detail.plan.id &&
            p.channel_id === detail.plan.channel_id &&
            p.state !== "draft" &&
            p.state !== "ready",
        )
        .sort((a, b) => b.number - a.number)[0],
    [plans.data, detail.plan.id, detail.plan.channel_id],
  );
  const previousRun = usePlanRun(previous?.id, open && Boolean(previous));
  const [prefilled, setPrefilled] = useState(false);
  const [editTeam, setEditTeam] = useState(false);
  const [fromPrevious, setFromPrevious] = useState(false);

  const activeAgents = useMemo(
    () =>
      [...(actors?.values() ?? [])]
        .filter((a) => a.kind === "agent" && a.state !== "archived")
        .sort((a, b) => a.handle.localeCompare(b.handle)),
    [actors],
  );
  const orchestrators = useMemo(
    () =>
      activeAgents.filter(
        (a) =>
          !a.agent_role ||
          a.agent_role === "orchestrator" ||
          a.agent_role === "general",
      ),
    [activeAgents],
  );
  const workers = useMemo(
    () =>
      activeAgents.filter(
        (a) =>
          a.id !== orchestratorId &&
          (!a.agent_role ||
            a.agent_role === "worker" ||
            a.agent_role === "general"),
      ),
    [activeAgents, orchestratorId],
  );

  // The roles of docs/27 3.1, as the server checks them: a reviewer is no worker; the documenter may review but
  // neither orchestrates nor codes; a tester and the supervisor have no other role in the plan.
  const fits = (a: { agent_role?: string | null }, role: string) =>
    !a.agent_role || a.agent_role === "general" || a.agent_role === role;
  const coding = (id: string) =>
    id === orchestratorId || workerIds.includes(id);
  const reviewers = activeAgents.filter(
    (a) =>
      fits(a, "reviewer") &&
      !coding(a.id) &&
      !testerIds.includes(a.id) &&
      a.id !== supervisorId,
  );
  const testers = activeAgents.filter(
    (a) =>
      fits(a, "tester") &&
      !coding(a.id) &&
      !reviewerIds.includes(a.id) &&
      a.id !== documenterId &&
      a.id !== supervisorId,
  );
  const documenters = activeAgents.filter(
    (a) =>
      fits(a, "documenter") &&
      !coding(a.id) &&
      !testerIds.includes(a.id) &&
      a.id !== supervisorId,
  );
  const supervisors = activeAgents.filter(
    (a) =>
      fits(a, "supervisor") &&
      !coding(a.id) &&
      !reviewerIds.includes(a.id) &&
      !testerIds.includes(a.id) &&
      a.id !== documenterId,
  );

  // Adjust state while rendering (React's pattern for state derived from a fetch), once per dialog.
  const run = previousRun.data;
  if (open && !prefilled && run && actors) {
    const alive = (id?: string | null) =>
      Boolean(id) && actors.has(id!) && actors.get(id!)?.state !== "archived";
    setPrefilled(true);
    if (alive(run.orchestrator_id)) {
      setOrchestratorId(run.orchestrator_id);
      setWorkerIds(run.worker_ids.filter(alive));
      setReviewerIds(run.reviewer_ids.filter(alive));
      setTesterIds(run.tester_ids.filter(alive));
      setDocumenterId(alive(run.documenter_id) ? run.documenter_id! : "");
      setSupervisorId(alive(run.supervisor_id) ? run.supervisor_id! : "");
      setApproveBreakdown(run.approve_breakdown);
      setFromPrevious(true);
    }
  }
  const handle = (id: string) => `@${actors?.get(id)?.handle ?? "?"}`;
  const handles = (list: string[]) =>
    list.length ? list.map(handle).join(", ") : t("ready.teamHuman");
  const showSummary =
    fromPrevious &&
    Boolean(orchestratorId) &&
    workerIds.length > 0 &&
    !editTeam;

  const blocked = detail.not_ready;
  const readyOk =
    detail.plan.state === "ready" ||
    (detail.plan.state === "draft" && blocked.length === 0);
  const isGoMode = Boolean(orchestratorId) || detail.plan.state === "ready";
  const canGo = readyOk && Boolean(orchestratorId) && workerIds.length > 0;
  const canReadyOnly =
    detail.plan.state === "draft" &&
    blocked.length === 0 &&
    !orchestratorId &&
    workerIds.length === 0;
  const canConfirm = isGoMode ? canGo : canReadyOnly;
  const pending = transition.isPending || startWork.isPending;

  const toggle =
    (set: (f: (prev: string[]) => string[]) => void) => (id: string) =>
      set((prev) =>
        prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
      );
  const inList = (list: { id: string }[]) => (id: string) =>
    list.some((a) => a.id === id);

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
            reviewer_ids: reviewerIds.filter(inList(reviewers)),
            tester_ids: testerIds.filter(inList(testers)),
            documenter_id:
              documenterId && inList(documenters)(documenterId)
                ? documenterId
                : undefined,
            supervisor_id:
              supervisorId && inList(supervisors)(supervisorId)
                ? supervisorId
                : undefined,
          },
        },
        {
          onSuccess: () => {
            toast(t("ready.started", { ref: detail.plan.ref }));
            onOpenChange(false);
            onStarted?.();
          },
          onError: (err) =>
            toast(err instanceof Error ? err.message : String(err), {
              tone: "danger",
            }),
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
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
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
          <Button onClick={() => onOpenChange(false)}>
            {t("ready.cancel")}
          </Button>
          <Button
            variant="primary"
            icon={<Play className="size-4" />}
            disabled={!canConfirm}
            loading={pending}
            onClick={confirm}
          >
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
          <legend className="px-1 text-meta font-semibold text-fg-muted">
            {t("ready.f2Section")}
          </legend>
          {showSummary ? (
            <div className="flex flex-col gap-2 text-meta">
              {previous ? (
                <p className="text-fg-subtle">
                  {t("ready.teamFrom", { ref: previous.ref })}
                </p>
              ) : null}
              <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
                <dt className="text-fg-muted">{t("ready.f2Orchestrator")}</dt>
                <dd className="font-mono text-fg">{handle(orchestratorId)}</dd>
                <dt className="text-fg-muted">{t("ready.f2Workers")}</dt>
                <dd className="font-mono text-fg">{handles(workerIds)}</dd>
                <dt className="text-fg-muted">{t("ready.teamReviewers")}</dt>
                <dd className="font-mono text-fg">{handles(reviewerIds)}</dd>
                <dt className="text-fg-muted">{t("ready.teamTesters")}</dt>
                <dd className="font-mono text-fg">{handles(testerIds)}</dd>
              </dl>
              <div>
                <Button size="sm" onClick={() => setEditTeam(true)}>
                  {t("ready.changeTeam")}
                </Button>
              </div>
            </div>
          ) : (
            <>
              <p className="text-meta text-fg-subtle">{t("ready.f2Hint")}</p>

              <label className="flex flex-col gap-1 text-meta">
                <span className="font-medium text-fg">
                  {t("ready.f2Orchestrator")}
                </span>
                <Select
                  value={orchestratorId}
                  onChange={(e) => {
                    const next = e.target.value;
                    setOrchestratorId(next);
                    setWorkerIds((prev) => prev.filter((id) => id !== next));
                  }}
                >
                  <option value="">
                    {t("ready.f2OrchestratorPlaceholder")}
                  </option>
                  {orchestrators.map((a) => (
                    <option key={a.id} value={a.id}>
                      @{a.handle} ({a.display_name})
                    </option>
                  ))}
                </Select>
              </label>

              <div className="flex flex-col gap-1.5 text-meta">
                <span className="font-medium text-fg">
                  {t("ready.f2Workers")}
                </span>
                <AgentChecks
                  agents={workers}
                  selected={workerIds}
                  onToggle={toggle(setWorkerIds)}
                  idPrefix="plan-ready-worker"
                  empty={t("ready.f2WorkersEmpty")}
                />
              </div>

              <div className="flex flex-col gap-1.5 text-meta">
                <span className="font-medium text-fg">
                  {t("ready.f2Reviewers")}
                </span>
                <span className="text-fg-subtle">
                  {t("ready.f2ReviewersHint")}
                </span>
                <AgentChecks
                  agents={reviewers}
                  selected={reviewerIds}
                  onToggle={toggle(setReviewerIds)}
                  idPrefix="plan-ready-reviewer"
                  empty={t("ready.f2RoleEmpty")}
                />
              </div>

              <div className="flex flex-col gap-1.5 text-meta">
                <span className="font-medium text-fg">
                  {t("ready.f2Testers")}
                </span>
                <span className="text-fg-subtle">
                  {t("ready.f2TestersHint")}
                </span>
                <AgentChecks
                  agents={testers}
                  selected={testerIds}
                  onToggle={toggle(setTesterIds)}
                  idPrefix="plan-ready-tester"
                  empty={t("ready.f2RoleEmpty")}
                />
              </div>
            </>
          )}

          <details className="text-meta">
            <summary className="cursor-pointer font-medium text-fg-muted">
              {t("ready.advanced")}
            </summary>
            <div className="mt-3 flex flex-col gap-3">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="flex flex-col gap-1 text-meta">
                  <span className="font-medium text-fg">
                    {t("ready.f2Documenter")}
                  </span>
                  <Select
                    value={documenterId}
                    onChange={(e) => setDocumenterId(e.target.value)}
                  >
                    <option value="">{t("ready.f2None")}</option>
                    {documenters.map((a) => (
                      <option key={a.id} value={a.id}>
                        @{a.handle}
                      </option>
                    ))}
                  </Select>
                </label>
                <label className="flex flex-col gap-1 text-meta">
                  <span className="font-medium text-fg">
                    {t("ready.f2Supervisor")}
                  </span>
                  <Select
                    value={supervisorId}
                    onChange={(e) => setSupervisorId(e.target.value)}
                  >
                    <option value="">{t("ready.f2None")}</option>
                    {supervisors.map((a) => (
                      <option key={a.id} value={a.id}>
                        @{a.handle}
                      </option>
                    ))}
                  </Select>
                </label>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <label className="flex flex-col gap-1 text-meta">
                  <span className="font-medium text-fg">
                    {t("ready.f2Parallelism")}
                  </span>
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
                  <span className="font-medium text-fg">
                    {t("ready.f2Budget")}
                  </span>
                  <Input
                    type="number"
                    min={1}
                    value={budgetRuns}
                    onChange={(e) => setBudgetRuns(e.target.value)}
                    placeholder={t("ready.f2BudgetPlaceholder")}
                  />
                </label>
                <label className="flex flex-col gap-1 text-meta">
                  <span className="font-medium text-fg">
                    {t("ready.f2Environment")}
                  </span>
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
                <span className="font-medium text-fg">
                  {t("ready.f2ApproveBreakdown")}
                </span>
                <Switch
                  checked={approveBreakdown}
                  onCheckedChange={setApproveBreakdown}
                />
              </label>
            </div>
          </details>

          {budgetQuery.data &&
          (budgetQuery.data.plan_estimate ||
            (budgetQuery.data.accounts?.length ?? 0) > 0) ? (
            <div className="flex flex-col gap-1 rounded-md border border-border bg-surface p-2.5 text-meta text-fg-muted">
              <p>
                {t("ready.f2CostEstimate", {
                  min: budgetQuery.data.plan_estimate?.estimated_runs_min ?? 4,
                  max: budgetQuery.data.plan_estimate?.estimated_runs_max ?? 8,
                })}
              </p>
              {budgetQuery.data.plan_estimate &&
              budgetQuery.data.plan_estimate.estimated_weekly_pct > 0 ? (
                <p>
                  {t("ready.f2CostMeasured", {
                    pct: budgetQuery.data.plan_estimate.estimated_weekly_pct.toFixed(
                      1,
                    ),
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

/** A checkbox list of agents for one role of the "Mehet" dialog. */
function AgentChecks({
  agents,
  selected,
  onToggle,
  idPrefix,
  empty,
}: {
  agents: { id: string; handle: string }[];
  selected: string[];
  onToggle: (id: string) => void;
  idPrefix: string;
  empty: string;
}) {
  if (agents.length === 0)
    return <p className="text-meta text-fg-subtle">{empty}</p>;
  return (
    <div className="grid max-h-36 grid-cols-1 gap-1.5 overflow-y-auto sm:grid-cols-2">
      {agents.map((a) => {
        const id = `${idPrefix}-${a.id}`;
        return (
          <label
            key={a.id}
            htmlFor={id}
            className="flex cursor-pointer items-center gap-2 rounded border border-border bg-surface px-2.5 py-1.5 text-ui"
          >
            <Checkbox
              id={id}
              checked={selected.includes(a.id)}
              onCheckedChange={() => onToggle(a.id)}
            />
            <span className="truncate font-mono text-meta">@{a.handle}</span>
          </label>
        );
      })}
    </div>
  );
}
