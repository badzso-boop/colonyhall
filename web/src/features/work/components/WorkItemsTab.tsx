// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import {
  Clock,
  ExternalLink,
  GitBranch,
  Layers,
  UserCheck,
} from "lucide-react";
import { useActors } from "@/features/identity";
import type { Plan } from "@/features/plans";
import { Badge, EmptyState, Skeleton } from "@/shared/ui";
import { useWorkItems, type WorkItem } from "../api";
import {
  actorLabel,
  formatElapsed,
  groupByWave,
  reviewSummary,
  testSummary,
  workStateTone,
} from "../model";
import { BreakdownApprovalCard } from "./BreakdownApprovalCard";
import { BudgetPacingPanel } from "./BudgetPacingPanel";

/** Focus "Munkák" tab (§12.3): wave-grouped table/cards + breakdown approval + plan run summary. */
export function WorkItemsTab({ plan }: { plan: Plan }) {
  const { t } = useTranslation("work");
  const workQuery = useWorkItems(plan.id);
  const actors = useActors().data;

  if (workQuery.isPending) {
    return (
      <div className="flex flex-col gap-2">
        <Skeleton className="h-12 w-full" />
        <Skeleton className="h-32 w-full" />
      </div>
    );
  }

  const run = workQuery.data?.run;
  const items = workQuery.data?.items ?? [];
  const waves = groupByWave(items);

  return (
    <div className="flex flex-col gap-4">
      {run ? (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface-sunken px-3 py-2 text-meta">
          <span className="font-medium text-fg">
            {t("summary.orchestrator")}:{" "}
            {actorLabel(actors, run.orchestrator_id)}
          </span>
          <Badge tone="neutral">
            {t("summary.parallelism", { count: run.parallelism })}
          </Badge>
          <Badge tone="neutral">
            {run.budget_runs
              ? t("summary.budget", {
                  used: run.runs_used,
                  limit: run.budget_runs,
                })
              : t("summary.budgetUnlimited", { used: run.runs_used })}
          </Badge>
          <span className="inline-flex items-center gap-1 font-mono text-fg-muted">
            <GitBranch className="size-3.5" aria-hidden />
            {t("summary.planBranch")}: {plan.plan_branch}
          </span>
          {run.target_environment ? (
            <Badge tone="info">
              {t("summary.environment", { env: run.target_environment })}
            </Badge>
          ) : null}
        </div>
      ) : null}

      {run ? (
        <BreakdownApprovalCard planId={plan.id} run={run} items={items} />
      ) : null}

      <BudgetPacingPanel planId={plan.id} />

      {items.length === 0 ? (
        <EmptyState
          icon={<Layers className="size-8" />}
          title={t("table.emptyTitle")}
          body={t("table.emptyBody")}
        />
      ) : (
        <div className="flex flex-col gap-4">
          {waves.map((group) => (
            <section
              key={group.wave}
              aria-label={t("table.wave", { wave: group.wave })}
              className="flex flex-col gap-2"
            >
              <h3 className="text-meta font-semibold tracking-wide text-fg-subtle uppercase">
                {t("table.wave", { wave: group.wave })}
              </h3>

              {/* Desktop table */}
              <div className="hidden overflow-x-auto rounded-md border border-border md:block">
                <table className="w-full border-collapse text-left text-ui">
                  <thead className="border-b border-border bg-surface-sunken text-meta text-fg-muted">
                    <tr>
                      <th className="px-3 py-2 font-medium">
                        {t("table.columns.number")}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t("table.columns.title")}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t("table.columns.worker")}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t("table.columns.state")}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t("table.columns.review")}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t("table.columns.test")}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t("table.columns.pr")}
                      </th>
                      <th className="px-3 py-2 text-right font-medium">
                        {t("table.columns.time")}
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border bg-surface">
                    {group.items.map((item) => (
                      <WorkTableRow
                        key={item.id}
                        planId={plan.id}
                        item={item}
                        worker={actorLabel(actors, item.assignee_id)}
                      />
                    ))}
                  </tbody>
                </table>
              </div>

              {/* Mobile card list */}
              <div className="flex flex-col gap-2 md:hidden">
                {group.items.map((item) => (
                  <WorkMobileCard
                    key={item.id}
                    planId={plan.id}
                    item={item}
                    worker={actorLabel(actors, item.assignee_id)}
                  />
                ))}
              </div>
            </section>
          ))}
        </div>
      )}
    </div>
  );
}

function ReviewCell({ item }: { item: WorkItem }) {
  const { t } = useTranslation("work");
  const r = reviewSummary(item);
  if (r.status === "none")
    return (
      <span className="text-fg-subtle">{t("table.reviewStatus.none")}</span>
    );
  const tone =
    r.status === "passed"
      ? "success"
      : r.status === "failed"
        ? "danger"
        : "warning";
  return (
    <Badge tone={tone}>
      {r.status === "failed"
        ? t("table.reviewStatus.failed", { count: r.blockingCount })
        : t(`table.reviewStatus.${r.status}`)}
    </Badge>
  );
}

function TestCell({ item }: { item: WorkItem }) {
  const { t } = useTranslation("work");
  const ts = testSummary(item);
  if (ts.status === "skipped")
    return (
      <span className="text-meta text-fg-subtle">
        {t("table.testStatus.skipped")}
      </span>
    );
  const tone =
    ts.status === "passed"
      ? "success"
      : ts.status === "failed"
        ? "danger"
        : "neutral";
  return (
    <Badge tone={tone}>
      {t(`table.testStatus.${ts.status}`, { kind: ts.kind })}
    </Badge>
  );
}

function ItemMarkers({ item }: { item: WorkItem }) {
  const { t } = useTranslation("work");
  return (
    <div className="flex flex-wrap items-center gap-1">
      {item.budget_wait_reason ? (
        <span title={item.budget_wait_until ?? undefined}>
          <Badge tone="warning">
            <Clock className="mr-1 inline size-3" aria-hidden />
            {t(`pacing.waitLabel.${item.budget_wait_reason}`)}
          </Badge>
        </span>
      ) : null}
      {item.human_touch ? (
        <Badge tone="warning">
          <UserCheck className="mr-1 inline size-3" aria-hidden />
          {t("table.humanTouch")}
        </Badge>
      ) : null}
      {item.rounds > 0 ? (
        <Badge tone="warning">
          {t("table.rounds", { count: item.rounds })}
        </Badge>
      ) : null}
      {item.open_questions > 0 ? (
        <Badge tone="info">
          {t("table.openQuestions", { count: item.open_questions })}
        </Badge>
      ) : null}
    </div>
  );
}

function WorkTableRow({
  planId,
  item,
  worker,
}: {
  planId: string;
  item: WorkItem;
  worker: string;
}) {
  const { t } = useTranslation("work");
  const elapsed = formatElapsed(
    item.started_at ?? item.assigned_at ?? item.created_at,
    undefined,
    t("units.min"),
    t("units.hour"),
    t("units.day"),
  );
  return (
    <tr className="transition-colors hover:bg-surface-sunken">
      <td className="px-3 py-2 font-mono text-meta font-semibold whitespace-nowrap text-fg-muted">
        <Link
          to={`/focus/${planId}/work/${item.id}`}
          className="hover:text-accent hover:underline"
        >
          {item.ref}
        </Link>
      </td>
      <td className="px-3 py-2">
        <div className="flex flex-col gap-1">
          <Link
            to={`/focus/${planId}/work/${item.id}`}
            className="font-medium text-fg hover:text-accent hover:underline"
          >
            {item.title}
          </Link>
          <ItemMarkers item={item} />
        </div>
      </td>
      <td className="px-3 py-2 text-meta whitespace-nowrap text-fg-muted">
        {worker}
      </td>
      <td className="px-3 py-2 whitespace-nowrap">
        <Badge tone={workStateTone(item.state)}>
          {t(`states.${item.state}`)}
        </Badge>
      </td>
      <td className="px-3 py-2 whitespace-nowrap">
        <ReviewCell item={item} />
      </td>
      <td className="px-3 py-2 whitespace-nowrap">
        <TestCell item={item} />
      </td>
      <td className="px-3 py-2 text-meta whitespace-nowrap">
        {item.pr_url ? (
          <a
            href={item.pr_url}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 text-accent hover:underline"
          >
            PR
            <ExternalLink className="size-3" aria-hidden />
          </a>
        ) : item.branch ? (
          <span className="font-mono text-fg-muted" title={item.branch}>
            {item.branch.split("/").pop()}
          </span>
        ) : (
          <span className="text-fg-subtle">—</span>
        )}
      </td>
      <td className="px-3 py-2 text-right font-mono text-meta whitespace-nowrap text-fg-muted">
        {elapsed}
      </td>
    </tr>
  );
}

function WorkMobileCard({
  planId,
  item,
  worker,
}: {
  planId: string;
  item: WorkItem;
  worker: string;
}) {
  const { t } = useTranslation("work");
  const elapsed = formatElapsed(
    item.started_at ?? item.assigned_at ?? item.created_at,
    undefined,
    t("units.min"),
    t("units.hour"),
    t("units.day"),
  );
  return (
    <Link
      to={`/focus/${planId}/work/${item.id}`}
      className="flex flex-col gap-1.5 rounded-md border border-border bg-surface p-3 transition-colors hover:bg-surface-sunken"
    >
      <div className="flex items-center justify-between gap-2">
        <span className="font-mono text-meta font-semibold text-fg-muted">
          {item.ref}
        </span>
        <div className="flex items-center gap-1.5">
          <Badge tone={workStateTone(item.state)}>
            {t(`states.${item.state}`)}
          </Badge>
          <span className="font-mono text-meta text-fg-subtle">{elapsed}</span>
        </div>
      </div>
      <div className="font-medium text-fg">{item.title}</div>
      <ItemMarkers item={item} />
      <div className="flex flex-wrap items-center gap-2 text-meta text-fg-muted">
        <span>{worker}</span>
        <ReviewCell item={item} />
        <TestCell item={item} />
      </div>
    </Link>
  );
}
