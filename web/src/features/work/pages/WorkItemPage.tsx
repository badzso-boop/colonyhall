// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router";
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  Compass,
  ExternalLink,
  FlaskConical,
  GitBranch,
  History,
  Layers,
  MessageSquare,
  PlayCircle,
  UserCheck,
  XCircle,
} from "lucide-react";
import { useActors, useFeature } from "@/features/identity";
import { usePlanDetail, usePlanDocument } from "@/features/plans";
import { useTestRuns } from "@/features/testruns";
import { Badge, Button, EmptyState, Input, Notice, PageHeader, Select, Skeleton, toast } from "@/shared/ui";
import {
  useAssignWorkItem,
  useCancelWorkItem,
  useIntegrateWorkItem,
  useWorkItem,
  useWorkItemEvents,
  useWorkItemRuns,
  useWorkItems,
  type WorkItem,
} from "../api";
import { WorkVerdictDialog } from "../components/WorkVerdictDialog";
import { actorLabel, formatDurationMs, resolveRefBlocks, workStateTone } from "../model";

/** Standalone task detail page (§12.3): /focus/:planId/work/:workItemId. */
export default function WorkItemPage() {
  const { planId = "", workItemId = "" } = useParams<{ planId: string; workItemId: string }>();
  const { t } = useTranslation("work");
  const focusOn = useFeature("focus");
  const actors = useActors().data;

  const itemQuery = useWorkItem(focusOn ? workItemId : undefined);
  const item = itemQuery.data;
  const resolvedPlanId = item?.plan_id ?? planId;

  const planDetail = usePlanDetail(focusOn && resolvedPlanId ? resolvedPlanId : undefined);
  const planDoc = usePlanDocument(focusOn && resolvedPlanId ? resolvedPlanId : undefined);
  const siblingsQuery = useWorkItems(resolvedPlanId || undefined, focusOn && Boolean(resolvedPlanId));
  const eventsQuery = useWorkItemEvents(workItemId || undefined, focusOn && Boolean(item));
  const runsQuery = useWorkItemRuns(item?.thread_root_id, focusOn && Boolean(item?.thread_root_id));
  const testRunsQuery = useTestRuns({ workItemId: item?.id }, focusOn && Boolean(item?.id));

  if (!focusOn) {
    return <EmptyState icon={<Compass className="size-8" />} title={t("detail.backToPlan")} body={t("detail.disabled")} />;
  }

  if (itemQuery.isPending) {
    return (
      <div className="p-4">
        <Skeleton className="h-48 w-full" />
      </div>
    );
  }

  if (!item) {
    return (
      <div className="flex flex-col gap-3 p-4">
        <Link to={resolvedPlanId ? `/focus/${resolvedPlanId}` : "/focus"} className="flex items-center gap-1 text-ui text-fg-muted hover:text-fg">
          <ArrowLeft aria-hidden className="size-4" />
          {t("detail.backToPlan")}
        </Link>
        <EmptyState icon={<Layers className="size-8" />} title={t("detail.notFound")} />
      </div>
    );
  }

  const plan = planDetail.data?.plan;
  const run = siblingsQuery.data?.run;
  const siblings = siblingsQuery.data?.items ?? [];
  const blocks = planDoc.data?.blocks ?? [];
  const resolvedRefs = resolveRefBlocks(item.refs, blocks);
  const events = eventsQuery.data ?? [];
  const agentRuns = runsQuery.data ?? [];
  const testRuns = testRunsQuery.data ?? [];
  const depItems = item.depends_on.map((depId) => siblings.find((s) => s.id === depId)).filter((x): x is WorkItem => Boolean(x));

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        icon={<Layers className="size-5" />}
        title={`${item.ref} · ${item.title}`}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {plan && item.thread_root_id ? (
              <Link
                to={`/c/${plan.channel_id}`}
                className="inline-flex items-center gap-1 text-ui text-fg-muted hover:text-fg"
              >
                <MessageSquare aria-hidden className="size-4" />
                {t("detail.openThread")}
              </Link>
            ) : null}
            <Link to={`/focus/${resolvedPlanId}`} className="inline-flex items-center gap-1 text-ui text-fg-muted hover:text-fg">
              <ArrowLeft aria-hidden className="size-4" />
              {t("detail.backToPlan")}
            </Link>
          </div>
        }
      />

      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex max-w-5xl flex-col gap-5 p-4">
          {/* Status & metadata bar */}
          <div className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface p-3">
            <Badge tone={workStateTone(item.state)}>{t(`states.${item.state}`)}</Badge>
            <Badge tone="neutral">{t("detail.size", { size: item.size })}</Badge>
            <Badge tone="neutral">{t("detail.wave", { wave: item.wave })}</Badge>
            {item.human_touch ? (
              <Badge tone="warning">
                <UserCheck className="mr-1 inline size-3" aria-hidden />
                {t("table.humanTouch")}
              </Badge>
            ) : null}
            {item.rounds > 0 ? <Badge tone="warning">{t("table.rounds", { count: item.rounds })}</Badge> : null}
            {item.rules_version ? <Badge tone="neutral">{t("detail.rulesVersion", { version: item.rules_version })}</Badge> : null}
            <span className="text-meta text-fg-muted">{actorLabel(actors, item.assignee_id)}</span>
            {item.branch ? (
              <span className="inline-flex items-center gap-1 font-mono text-meta text-fg-muted">
                <GitBranch className="size-3.5" aria-hidden />
                {item.branch}
              </span>
            ) : null}
            {plan?.plan_branch ? (
              <span className="font-mono text-meta text-fg-subtle">
                ({t("detail.planBranch")}: {plan.plan_branch})
              </span>
            ) : null}
            {item.commit_sha ? <span className="font-mono text-meta text-fg-muted">{t("detail.commit")}: {item.commit_sha.slice(0, 7)}</span> : null}
            {item.pr_url ? (
              <a href={item.pr_url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-meta text-accent hover:underline">
                {t("detail.pr")}
                <ExternalLink className="size-3" aria-hidden />
              </a>
            ) : null}
          </div>

          {item.state === "blocked" && item.blocked_reason ? (
            <Notice tone="danger" icon={<AlertTriangle className="size-4" />}>
              {t("detail.blockedBanner", { reason: item.blocked_reason })}
            </Notice>
          ) : null}

          {/* Manual F2 actions */}
          {item.state !== "integrated" && item.state !== "cancelled" ? (
            <WorkItemActions item={item} workerIds={run?.worker_ids ?? []} />
          ) : null}

          {/* Description, areas, deps, checklist */}
          <section className="flex flex-col gap-3 rounded-md border border-border bg-surface p-4">
            <h2 className="text-title font-semibold text-fg">{t("detail.description")}</h2>
            <p className="whitespace-pre-wrap text-ui text-fg">{item.description || t("detail.noDescription")}</p>

            {item.areas.length > 0 ? (
              <div className="flex flex-wrap items-center gap-1.5 text-meta">
                <span className="font-medium text-fg-muted">{t("detail.areas")}:</span>
                {item.areas.map((a) => (
                  <code key={a} className="rounded bg-surface-sunken px-1.5 py-0.5 font-mono text-fg">
                    {a}
                  </code>
                ))}
              </div>
            ) : null}

            {item.rule_sections.length > 0 ? (
              <div className="flex flex-wrap items-center gap-1.5 text-meta">
                <span className="font-medium text-fg-muted">{t("detail.ruleSections")}:</span>
                {item.rule_sections.map((s) => (
                  <Badge key={s} tone="neutral">
                    {s}
                  </Badge>
                ))}
              </div>
            ) : null}

            {depItems.length > 0 ? (
              <div className="flex flex-wrap items-center gap-1.5 text-meta">
                <span className="font-medium text-fg-muted">{t("detail.dependsOn")}:</span>
                {depItems.map((dep) => (
                  <Link
                    key={dep.id}
                    to={`/focus/${resolvedPlanId}/work/${dep.id}`}
                    className="inline-flex items-center gap-1 rounded border border-border bg-surface-sunken px-2 py-0.5 font-mono text-fg hover:border-accent"
                  >
                    {dep.ref}
                    <Badge tone={workStateTone(dep.state)}>{t(`states.${dep.state}`)}</Badge>
                  </Link>
                ))}
              </div>
            ) : null}

            {item.summary ? (
              <div className="rounded-md border border-border bg-surface-sunken p-3">
                <h3 className="text-meta font-semibold text-fg">{t("detail.summary")}</h3>
                <p className="mt-1 whitespace-pre-wrap text-ui text-fg">{item.summary}</p>
              </div>
            ) : null}

            {item.checklist.length > 0 ? (
              <div className="flex flex-col gap-1">
                <h3 className="text-meta font-semibold text-fg">{t("detail.checklist")}</h3>
                <ul className="flex flex-col gap-1 text-ui">
                  {item.checklist.map((c, idx) => (
                    <li key={idx} className="flex flex-wrap items-center gap-2">
                      <Badge tone={c.status === "ok" ? "success" : "neutral"}>{c.status}</Badge>
                      <span className="text-fg">{c.item}</span>
                      {c.note ? <span className="text-meta text-fg-muted">— {c.note}</span> : null}
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
          </section>

          {/* Plan references with block text */}
          {resolvedRefs.length > 0 ? (
            <section className="flex flex-col gap-2 rounded-md border border-border bg-surface p-4">
              <h2 className="text-title font-semibold text-fg">{t("detail.refs")}</h2>
              <div className="flex flex-col gap-2">
                {resolvedRefs.map(({ ref, block }) => (
                  <div key={ref} className="rounded-md border border-border bg-surface-sunken p-3">
                    <div className="flex items-center gap-2 text-meta font-semibold">
                      <Badge tone="info">{ref}</Badge>
                      {block ? <span className="font-mono text-fg-muted">§{block.number}</span> : null}
                    </div>
                    <p className="mt-1 whitespace-pre-wrap text-ui text-fg">{block ? block.text : t("detail.refMissing")}</p>
                  </div>
                ))}
              </div>
            </section>
          ) : null}

          {/* Findings */}
          {item.findings.length > 0 ? (
            <section className="flex flex-col gap-2 rounded-md border border-border bg-surface p-4">
              <h2 className="text-title font-semibold text-fg">{t("detail.findings")}</h2>
              <ul className="flex flex-col gap-2">
                {item.findings.map((f, idx) => (
                  <li key={idx} className="flex flex-col gap-1 rounded-md border border-border bg-surface-sunken p-3">
                    <div className="flex flex-wrap items-center gap-2 text-meta">
                      <Badge tone={f.severity === "blocking" ? "danger" : "warning"}>{t(`detail.severity.${f.severity}`)}</Badge>
                      {f.file ? (
                        <code className="font-mono text-fg">
                          {f.file}
                          {f.line ? `:${f.line}` : ""}
                        </code>
                      ) : null}
                      {f.ref ? <Badge tone="neutral">{f.ref}</Badge> : null}
                    </div>
                    <p className="text-ui text-fg">{f.reason}</p>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}

          {/* Agent runs */}
          <section className="flex flex-col gap-2 rounded-md border border-border bg-surface p-4">
            <h2 className="flex items-center gap-1.5 text-title font-semibold text-fg">
              <PlayCircle className="size-4" aria-hidden />
              {t("detail.runs")}
            </h2>
            {agentRuns.length === 0 ? (
              <p className="text-meta text-fg-muted">{t("detail.runsEmpty")}</p>
            ) : (
              <ul className="divide-y divide-border rounded-md border border-border">
                {agentRuns.map((r) => (
                  <li key={r.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-meta">
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge tone={r.status === "ok" ? "success" : "danger"}>{r.status}</Badge>
                      <span className="font-medium text-fg">{actorLabel(actors, r.agent_id)}</span>
                      <span className="font-mono text-fg-muted">{r.model}</span>
                    </div>
                    <div className="flex items-center gap-3 font-mono text-fg-muted">
                      <span>{formatDurationMs(r.duration_ms)}</span>
                      <span>{t("detail.runTokens", { tokens: r.input_tokens + r.output_tokens })}</span>
                      <span>{new Date(r.created_at).toLocaleString()}</span>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </section>

          {/* Test reports */}
          <section className="flex flex-col gap-2 rounded-md border border-border bg-surface p-4">
            <div className="flex items-center justify-between gap-2">
              <h2 className="flex items-center gap-1.5 text-title font-semibold text-fg">
                <FlaskConical className="size-4" aria-hidden />
                {t("detail.testReports")}
              </h2>
              {plan ? (
                <Link to={`/focus/${plan.id}/tests`} className="text-meta text-accent hover:underline">
                  {t("detail.openTestsPage")}
                </Link>
              ) : null}
            </div>
            {testRuns.length === 0 ? (
              <p className="text-meta text-fg-muted">{t("detail.testReportsEmpty")}</p>
            ) : (
              <ul className="divide-y divide-border rounded-md border border-border">
                {testRuns.map((tr) => (
                  <li key={tr.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-meta">
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge tone={tr.status === "passed" ? "success" : tr.status === "failed" || tr.status === "error" ? "danger" : "info"}>
                        {tr.status}
                      </Badge>
                      <Badge tone="neutral">{tr.level}</Badge>
                      <code className="font-mono text-fg">{tr.command}</code>
                    </div>
                    <div className="flex items-center gap-3 font-mono text-fg-muted">
                      <span>
                        {tr.passed}/{tr.total}
                      </span>
                      {tr.duration_ms ? <span>{formatDurationMs(tr.duration_ms)}</span> : null}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </section>

          {/* Event log */}
          <section className="flex flex-col gap-2 rounded-md border border-border bg-surface p-4">
            <h2 className="flex items-center gap-1.5 text-title font-semibold text-fg">
              <History className="size-4" aria-hidden />
              {t("detail.events")}
            </h2>
            {events.length === 0 ? (
              <p className="text-meta text-fg-muted">{t("detail.eventsEmpty")}</p>
            ) : (
              <ul className="flex flex-col gap-2">
                {events.map((ev) => (
                  <li
                    key={ev.id}
                    className="flex flex-col gap-1 rounded-md border border-border bg-surface-sunken px-3 py-2 text-meta"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Badge tone={ev.kind === "intervention" ? "warning" : "neutral"}>{t(`detail.eventKinds.${ev.kind}`)}</Badge>
                        {ev.from_state || ev.to_state ? (
                          <span className="font-mono text-fg">
                            {ev.from_state || "—"} → {ev.to_state || "—"}
                          </span>
                        ) : null}
                        <span className="text-fg-muted">{actorLabel(actors, ev.actor_id)}</span>
                      </div>
                      <span className="font-mono text-fg-subtle">{new Date(ev.created_at).toLocaleString()}</span>
                    </div>
                    {ev.note ? <p className="text-ui text-fg">{ev.note}</p> : null}
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}

function WorkItemActions({ item, workerIds }: { item: WorkItem; workerIds: string[] }) {
  const { t } = useTranslation("work");
  const actors = useActors().data;
  const assign = useAssignWorkItem();
  const integrate = useIntegrateWorkItem();
  const cancel = useCancelWorkItem();

  const [selectedWorker, setSelectedWorker] = useState(item.assignee_id ?? workerIds[0] ?? "");
  const [prUrl, setPrUrl] = useState(item.pr_url ?? "");
  const [verdict, setVerdict] = useState<{ mode: "review" | "test"; pass: boolean } | null>(null);

  return (
    <div className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface-sunken p-3">
      {item.state === "new" && workerIds.length > 0 ? (
        <>
          <Select aria-label={t("actions.assignLabel")} className="w-auto" value={selectedWorker} onChange={(e) => setSelectedWorker(e.target.value)}>
            {workerIds.map((id) => (
              <option key={id} value={id}>
                {actorLabel(actors, id)}
              </option>
            ))}
          </Select>
          <Button
            size="sm"
            variant="primary"
            disabled={!selectedWorker}
            loading={assign.isPending}
            onClick={() =>
              assign.mutate(
                { workItemId: item.id, workerId: selectedWorker },
                {
                  onSuccess: () => toast(t("actions.assignedToast")),
                  onError: (err) => toast(err instanceof Error ? err.message : String(err), { tone: "danger" }),
                },
              )
            }
          >
            {t("actions.assignButton")}
          </Button>
        </>
      ) : null}

      {item.state === "review" ? (
        <>
          <Button size="sm" variant="primary" icon={<CheckCircle2 className="size-3.5" />} onClick={() => setVerdict({ mode: "review", pass: true })}>
            {t("actions.reviewPass")}
          </Button>
          <Button size="sm" variant="danger" icon={<XCircle className="size-3.5" />} onClick={() => setVerdict({ mode: "review", pass: false })}>
            {t("actions.reviewFail")}
          </Button>
        </>
      ) : null}

      {item.state === "test" ? (
        <>
          <Button size="sm" variant="primary" icon={<CheckCircle2 className="size-3.5" />} onClick={() => setVerdict({ mode: "test", pass: true })}>
            {t("actions.testPass")}
          </Button>
          <Button size="sm" variant="danger" icon={<XCircle className="size-3.5" />} onClick={() => setVerdict({ mode: "test", pass: false })}>
            {t("actions.testFail")}
          </Button>
        </>
      ) : null}

      {item.state === "integration" ? (
        <>
          <Input
            aria-label={t("actions.prUrlPlaceholder")}
            className="max-w-xs"
            placeholder={t("actions.prUrlPlaceholder")}
            value={prUrl}
            onChange={(e) => setPrUrl(e.target.value)}
          />
          <Button
            size="sm"
            variant="primary"
            loading={integrate.isPending}
            onClick={() =>
              integrate.mutate(
                { workItemId: item.id, prUrl: prUrl.trim() || undefined },
                {
                  onSuccess: () => toast(t("actions.integratedToast")),
                  onError: (err) => toast(err instanceof Error ? err.message : String(err), { tone: "danger" }),
                },
              )
            }
          >
            {t("actions.integrate")}
          </Button>
        </>
      ) : null}

      <Button
        size="sm"
        variant="ghost"
        loading={cancel.isPending}
        onClick={() =>
          cancel.mutate(
            { workItemId: item.id },
            {
              onSuccess: () => toast(t("actions.cancelledToast")),
              onError: (err) => toast(err instanceof Error ? err.message : String(err), { tone: "danger" }),
            },
          )
        }
      >
        {t("actions.cancel")}
      </Button>

      {verdict ? (
        <WorkVerdictDialog
          open
          onOpenChange={(o) => {
            if (!o) setVerdict(null);
          }}
          item={item}
          mode={verdict.mode}
          initialPass={verdict.pass}
        />
      ) : null}
    </div>
  );
}
