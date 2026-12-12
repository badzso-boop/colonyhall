// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { AlertCircle, BarChart3, PanelLeftClose, Plus } from "lucide-react";
import { planStateTone, type Plan, type PlanState } from "@/features/plans";
import { useCreateBudgetOverride } from "@/features/work";
import { cn } from "@/shared/lib";
import { Badge, Button, IconButton, Select, toast } from "@/shared/ui";
import { useDecideDeployApproval, type AttentionItem } from "../api";

export interface PlanSidebarProps {
  plans: Plan[];
  attention: AttentionItem[];
  selectedPlanId: string | undefined;
  onSelectPlan: (
    planId: string,
    preferredTab?:
      "plan" | "work" | "questions" | "acceptance" | "tests" | "log",
  ) => void;
  onCreatePlan: () => void;
  onCollapse?: () => void;
  className?: string;
}

function attentionLabel(t: TFunction<"focus">, item: AttentionItem): string {
  switch (item.kind) {
    case "delete_request":
      return t("attention.delete_request", {
        count: item.block_ids?.length ?? 1,
      });
    case "breakdown_proposed":
      return t("attention.breakdown_proposed");
    case "work_review":
      return t("attention.work_review", { ref: item.work_item_ref ?? "" });
    case "work_test":
      return t("attention.work_test", { ref: item.work_item_ref ?? "" });
    case "work_integration":
      return t("attention.work_integration", { ref: item.work_item_ref ?? "" });
    case "work_rounds":
      return t("attention.work_rounds", { ref: item.work_item_ref ?? "" });
    case "work_blocked":
      return t("attention.work_blocked", { ref: item.work_item_ref ?? "" });
    case "work_final_pr":
      return t("attention.work_final_pr");
    case "plan_acceptance":
      return t("attention.plan_acceptance");
    case "plan_paused":
      return t("attention.plan_paused");
    case "work_budget_exhausted":
      return t("attention.work_budget_exhausted");
    case "deploy_approval":
      return t("attention.deploy_approval", {
        env: item.environment_name ?? "",
      });
    case "question_digest":
      return t("attention.question_digest");
    case "rules_proposals":
      return t("attention.rules_proposals", { count: item.waiting_count ?? 1 });
    case "plan_ready_proposed":
    default:
      return t("attention.plan_ready_proposed");
  }
}

function attentionTab(
  item: AttentionItem,
): "plan" | "work" | "questions" | "acceptance" {
  if (item.kind === "question_digest") return "questions";
  if (item.kind === "plan_acceptance") return "acceptance";
  return item.kind === "delete_request" ||
    item.kind === "plan_ready_proposed" ||
    item.kind === "plan_paused"
    ? "plan"
    : "work";
}

/** Left column (desktop) & Attention tab (mobile): Needs-attention queue + filterable Plans list. */
export function PlanSidebar({
  plans,
  attention,
  selectedPlanId,
  onSelectPlan,
  onCreatePlan,
  onCollapse,
  className,
}: PlanSidebarProps) {
  const { t } = useTranslation("focus");
  const { t: tp } = useTranslation("plans");
  const navigate = useNavigate();
  const overrideMut = useCreateBudgetOverride();
  const deployMut = useDecideDeployApproval();
  const [stateFilter, setStateFilter] = useState<"all" | PlanState>("all");

  function decideDeploy(item: AttentionItem, approve: boolean) {
    if (!item.deploy_id) return;
    deployMut.mutate(
      { deployId: item.deploy_id, approve },
      {
        onSuccess: () => toast(t("attention.deployDecidedToast")),
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  function budgetAction(
    item: AttentionItem,
    kind: "today_extra" | "unlimited_today" | "dismiss_today",
    extraPct?: number,
  ) {
    overrideMut.mutate(
      {
        plan_id: item.plan_id,
        account_key: item.account_key,
        kind,
        extra_pct: extraPct,
      },
      {
        onSuccess: () => toast(t("attention.budgetUpdatedToast")),
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  const filteredPlans =
    stateFilter === "all"
      ? plans
      : plans.filter((p) => p.state === stateFilter);

  return (
    <div
      className={cn(
        "flex h-full flex-col gap-3 overflow-y-auto bg-surface p-3",
        className,
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <Button
          size="sm"
          variant="primary"
          icon={<Plus className="size-3.5" />}
          onClick={onCreatePlan}
        >
          {tp("create.button")}
        </Button>
        <div className="flex items-center gap-1">
          <Link
            to="/focus/metrics"
            aria-label={t("sidebar.metrics")}
            title={t("sidebar.metrics")}
            className="inline-grid size-7 place-items-center rounded-md text-fg-muted transition-colors hover:bg-surface-sunken hover:text-fg"
          >
            <BarChart3 className="size-4" aria-hidden />
          </Link>
          {onCollapse ? (
            <IconButton
              label={t("sidebar.collapse")}
              icon={<PanelLeftClose className="size-4" />}
              onClick={onCollapse}
            />
          ) : null}
        </div>
      </div>

      <section aria-label={t("sidebar.attention")}>
        <div className="mb-1.5 flex items-center justify-between gap-1">
          <h2 className="text-meta font-semibold tracking-wide text-fg-subtle uppercase">
            {t("sidebar.attention")}
          </h2>
          {attention.length > 0 ? (
            <Badge tone="warning">{attention.length}</Badge>
          ) : null}
        </div>
        {attention.length === 0 ? (
          <p className="text-meta text-fg-subtle">
            {t("sidebar.attentionEmpty")}
          </p>
        ) : (
          <ul className="flex flex-col gap-1.5">
            {attention.map((item) => (
              <li key={item.id}>
                <div
                  className={cn(
                    "flex w-full flex-col gap-1.5 rounded-md border px-2.5 py-2 text-left text-ui transition-colors",
                    selectedPlanId === item.plan_id
                      ? "border-warning bg-warning-soft"
                      : "border-border bg-surface hover:bg-surface-sunken",
                  )}
                >
                  <button
                    type="button"
                    onClick={() => {
                      if (item.kind === "deploy_approval" && item.project_id) {
                        navigate(`/projects/${item.project_id}`);
                        return;
                      }
                      if (item.kind === "rules_proposals" && item.project_id) {
                        navigate(`/projects/${item.project_id}?tab=rules`);
                        return;
                      }
                      onSelectPlan(item.plan_id, attentionTab(item));
                    }}
                    className="flex w-full flex-col gap-0.5 text-left"
                  >
                    <div className="flex items-center justify-between gap-1 text-meta font-medium">
                      <span className="flex items-center gap-1 text-warning">
                        <AlertCircle
                          className="size-3.5 shrink-0"
                          aria-hidden
                        />
                        {item.plan_ref}
                      </span>
                      <span>{attentionLabel(t, item)}</span>
                    </div>
                    <span className="truncate font-medium text-fg">
                      {item.work_item_title || item.plan_title}
                    </span>
                    {item.kind === "work_budget_exhausted" ? (
                      <span className="text-meta text-fg-muted">
                        {t("attention.budgetSummary", {
                          used: (item.budget_used_pct ?? 0).toFixed(0),
                          allow: (item.budget_allowance_pct ?? 0).toFixed(0),
                          count: item.waiting_count ?? 1,
                        })}
                      </span>
                    ) : item.kind === "question_digest" ? (
                      <span className="text-meta text-fg-muted">
                        {t("attention.questionDigestSummary", {
                          count: item.waiting_count ?? 0,
                        })}
                      </span>
                    ) : item.reason ? (
                      <span className="truncate text-meta text-fg-muted">
                        {item.reason}
                      </span>
                    ) : null}
                  </button>
                  {item.kind === "work_budget_exhausted" ? (
                    <div className="flex flex-wrap gap-1 pt-0.5">
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={overrideMut.isPending}
                        onClick={() => budgetAction(item, "today_extra", 10)}
                      >
                        {t("attention.budgetAdd10")}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={overrideMut.isPending}
                        onClick={() => budgetAction(item, "unlimited_today")}
                      >
                        {t("attention.budgetUnlimited")}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={overrideMut.isPending}
                        onClick={() => budgetAction(item, "dismiss_today")}
                      >
                        {t("attention.budgetTomorrow")}
                      </Button>
                    </div>
                  ) : null}
                  {item.kind === "deploy_approval" && item.deploy_id ? (
                    <div className="flex flex-wrap gap-1 pt-0.5">
                      <Button
                        size="sm"
                        variant="primary"
                        disabled={deployMut.isPending}
                        onClick={() => decideDeploy(item, true)}
                      >
                        {t("attention.deployApprove")}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={deployMut.isPending}
                        onClick={() => decideDeploy(item, false)}
                      >
                        {t("attention.deployReject")}
                      </Button>
                    </div>
                  ) : null}
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section
        aria-label={t("sidebar.plans")}
        className="flex min-h-0 flex-1 flex-col gap-2"
      >
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-meta font-semibold tracking-wide text-fg-subtle uppercase">
            {t("sidebar.plans")}
          </h2>
          <Select
            aria-label={t("sidebar.filterLabel")}
            className="h-7 w-auto text-meta"
            value={stateFilter}
            onChange={(e) =>
              setStateFilter(e.target.value as "all" | PlanState)
            }
          >
            <option value="all">{t("sidebar.filters.all")}</option>
            <option value="draft">{t("sidebar.filters.draft")}</option>
            <option value="ready">{t("sidebar.filters.ready")}</option>
            <option value="breakdown">{t("sidebar.filters.breakdown")}</option>
            <option value="in_progress">
              {t("sidebar.filters.in_progress")}
            </option>
            <option value="integration_test">
              {t("sidebar.filters.integration_test")}
            </option>
            <option value="acceptance">
              {t("sidebar.filters.acceptance")}
            </option>
            <option value="closed">{t("sidebar.filters.closed")}</option>
            <option value="paused">{t("sidebar.filters.paused")}</option>
            <option value="cancelled">{t("sidebar.filters.cancelled")}</option>
          </Select>
        </div>

        {filteredPlans.length === 0 ? (
          <p className="text-meta text-fg-subtle">{t("sidebar.plansEmpty")}</p>
        ) : (
          <ul className="flex flex-col gap-1">
            {filteredPlans.map((p) => {
              const selected = p.id === selectedPlanId;
              return (
                <li key={p.id}>
                  <button
                    type="button"
                    onClick={() => onSelectPlan(p.id)}
                    aria-current={selected ? "page" : undefined}
                    className={cn(
                      "flex w-full flex-col gap-1 rounded-md border px-2.5 py-2 text-left transition-colors",
                      selected
                        ? "border-accent bg-accent-soft"
                        : "border-transparent hover:bg-surface-sunken",
                    )}
                  >
                    <div className="flex items-center justify-between gap-1.5">
                      <span className="font-mono text-meta font-semibold text-fg-muted">
                        {p.ref}
                      </span>
                      <Badge tone={planStateTone(p.state)}>
                        {tp(`states.${p.state}`)}
                      </Badge>
                    </div>
                    <span className="truncate text-ui font-medium text-fg">
                      {p.title}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </section>
    </div>
  );
}
