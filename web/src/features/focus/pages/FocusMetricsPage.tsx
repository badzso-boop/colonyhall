// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState, type FormEvent } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { ArrowLeft, BarChart3, CheckCircle2, Compass, Plus } from "lucide-react";
import { useFeature, useSession } from "@/features/identity";
import { Badge, Button, Dialog, EmptyState, Input, PageHeader, Select, Skeleton, toast } from "@/shared/ui";
import { useCreateABBaseline, useFocusMetrics, type ABBaseline, type PlanMetric } from "../api";

function formatDuration(seconds: number): string {
  if (!seconds || seconds <= 0) return "0m";
  const mins = Math.round(seconds / 60);
  if (mins < 60) return `${mins}m`;
  const hrs = Math.floor(mins / 60);
  const rem = mins % 60;
  return rem > 0 ? `${hrs}h ${rem}m` : `${hrs}h`;
}

function BaselineDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (v: boolean) => void }) {
  const { t } = useTranslation("focus");
  const { t: tc } = useTranslation("common");
  const mut = useCreateABBaseline();
  const [title, setTitle] = useState("");
  const [size, setSize] = useState("M");
  const [humanMsgs, setHumanMsgs] = useState("0");
  const [interruptions, setInterruptions] = useState("0");
  const [runsCount, setRunsCount] = useState("0");
  const [leadMinutes, setLeadMinutes] = useState("0");
  const [repairs, setRepairs] = useState("0");
  const [costUsd, setCostUsd] = useState("0");
  const [note, setNote] = useState("");

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!title.trim()) return;
    mut.mutate(
      {
        title: title.trim(),
        size,
        human_messages: Number(humanMsgs) || 0,
        interruptions: Number(interruptions) || 0,
        runs_count: Number(runsCount) || 0,
        lead_seconds: (Number(leadMinutes) || 0) * 60,
        repair_prs_14d: Number(repairs) || 0,
        cost_usd: Number(costUsd) || 0,
        note: note.trim(),
      },
      {
        onSuccess: () => {
          toast(t("metrics.dialog.savedToast"));
          setTitle("");
          setNote("");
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
      title={t("metrics.dialog.title")}
      closeLabel={tc("close")}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>{t("metrics.dialog.cancel")}</Button>
          <Button type="submit" form="ab-baseline-form" variant="primary" disabled={!title.trim()} loading={mut.isPending}>
            {t("metrics.dialog.save")}
          </Button>
        </>
      }
    >
      <form id="ab-baseline-form" onSubmit={submit} className="flex flex-col gap-3 text-meta">
        <label className="flex flex-col gap-1">
          <span className="font-medium text-fg">{t("metrics.dialog.nameLabel")}</span>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} required maxLength={140} />
        </label>
        <div className="grid grid-cols-2 gap-3">
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">{t("metrics.dialog.sizeLabel")}</span>
            <Select value={size} onChange={(e) => setSize(e.target.value)}>
              <option value="S">S</option>
              <option value="M">M</option>
              <option value="L">L</option>
            </Select>
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">{t("metrics.dialog.humanMessages")}</span>
            <Input type="number" min={0} value={humanMsgs} onChange={(e) => setHumanMsgs(e.target.value)} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">{t("metrics.dialog.interruptions")}</span>
            <Input type="number" min={0} value={interruptions} onChange={(e) => setInterruptions(e.target.value)} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">{t("metrics.dialog.runsCount")}</span>
            <Input type="number" min={0} value={runsCount} onChange={(e) => setRunsCount(e.target.value)} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">{t("metrics.dialog.leadMinutes")}</span>
            <Input type="number" min={0} value={leadMinutes} onChange={(e) => setLeadMinutes(e.target.value)} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="font-medium text-fg">{t("metrics.dialog.repairPRs")}</span>
            <Input type="number" min={0} value={repairs} onChange={(e) => setRepairs(e.target.value)} />
          </label>
        </div>
        <label className="flex flex-col gap-1">
          <span className="font-medium text-fg">{t("metrics.dialog.costUsd")}</span>
          <Input type="number" min={0} step="0.01" value={costUsd} onChange={(e) => setCostUsd(e.target.value)} />
        </label>
        <label className="flex flex-col gap-1">
          <span className="font-medium text-fg">{t("metrics.dialog.note")}</span>
          <Input value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} />
        </label>
      </form>
    </Dialog>
  );
}

function PlanMetricRow({ pm }: { pm: PlanMetric }) {
  const roles = Object.entries(pm.runs_by_role ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([r, n]) => `${r}:${n}`)
    .join(" ");
  return (
    <tr className="border-t border-border hover:bg-surface-sunken/60">
      <td className="px-3 py-2 font-medium">
        <Link to={`/focus/${pm.plan_id}`} className="text-accent hover:underline">
          {pm.plan_ref}
        </Link>{" "}
        <span className="text-fg-muted">{pm.plan_title}</span>
      </td>
      <td className="px-2 py-2 tabular">
        {pm.integrated_items}/{pm.total_items}
      </td>
      <td className="px-2 py-2 tabular">
        {pm.human_messages} ({pm.human_messages_per_task.toFixed(1)})
      </td>
      <td className="px-2 py-2 tabular">
        {pm.human_cards_non_f2} / {pm.human_cards_total}
      </td>
      <td className="px-2 py-2 tabular">
        {pm.questions_total > 0 ? `${pm.questions_answered_from_plan}/${pm.questions_total} (${pm.questions_plan_pct.toFixed(0)}%)` : "—"}
      </td>
      <td className="px-2 py-2 tabular">
        {pm.review_sendbacks} / {pm.test_sendbacks}
        {pm.first_try_accept_pct != null ? ` (${pm.first_try_accept_pct.toFixed(0)}%)` : ""}
      </td>
      <td className="px-2 py-2 tabular" title={roles}>
        {pm.runs_used} ({pm.estimated_runs_min}–{pm.estimated_runs_max})
      </td>
      <td className="px-2 py-2 font-mono text-meta tabular">
        {pm.weekly_pct_used.toFixed(1)}% · ${pm.cost_usd.toFixed(2)}
      </td>
      <td className="px-2 py-2 tabular">{pm.repair_prs_14d}</td>
      <td className="px-2 py-2 font-mono text-meta tabular">{formatDuration(pm.lead_time_seconds)}</td>
    </tr>
  );
}

/** Focus Metrics & A/B Comparison Page (§15.1–§15.3, §16.0, §19.13). */
export default function FocusMetricsPage() {
  const { t } = useTranslation("focus");
  const focusOn = useFeature("focus");
  const session = useSession();
  const role = session.data?.actor.role;
  const admin = role === "owner" || role === "admin";
  const metrics = useFocusMetrics(undefined, focusOn);
  const [addOpen, setAddOpen] = useState(false);

  if (!focusOn) {
    return (
      <div className="flex h-full items-center justify-center p-6">
        <EmptyState icon={<Compass className="size-8" />} title={t("title")} body={t("disabled")} />
      </div>
    );
  }

  const data = metrics.data;

  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader
        icon={<BarChart3 className="size-5" />}
        title={t("metrics.title")}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Link
              to="/focus"
              className="inline-flex h-8 items-center gap-1.5 rounded-md border border-border bg-surface px-2.5 text-meta font-medium text-fg hover:bg-surface-sunken"
            >
              <ArrowLeft className="size-3.5" aria-hidden />
              {t("metrics.backToFocus")}
            </Link>
            {admin ? (
              <Button size="sm" variant="primary" icon={<Plus className="size-3.5" />} onClick={() => setAddOpen(true)}>
                {t("metrics.addBaseline")}
              </Button>
            ) : null}
          </div>
        }
      />

      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        {metrics.isLoading || !data ? (
          <div className="mx-auto flex max-w-6xl flex-col gap-4">
            <Skeleton className="h-24 w-full" />
            <Skeleton className="h-44 w-full" />
            <Skeleton className="h-48 w-full" />
          </div>
        ) : (
          <div className="mx-auto flex max-w-6xl flex-col gap-6">
            {/* §16.0 Decision Gate */}
            <section aria-labelledby="metrics-gate-heading" className="flex flex-col gap-2 rounded-lg border border-border bg-surface p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 id="metrics-gate-heading" className="text-title font-semibold">
                  {t("metrics.gate.title")}
                </h2>
                <Badge tone={data.gate.gate_ready ? "success" : "neutral"}>
                  <CheckCircle2 className="mr-1 inline size-3.5" aria-hidden />
                  {data.gate.gate_ready ? t("metrics.gate.ready") : t("metrics.gate.pending")}
                </Badge>
              </div>
              <div className="grid grid-cols-2 gap-3 text-meta sm:grid-cols-4">
                <div className="rounded-md bg-surface-sunken p-2.5">
                  <div className="text-fg-muted">{t("metrics.gate.completedPlans")}</div>
                  <div className="mt-0.5 text-ui font-semibold tabular">
                    {data.gate.completed_plans} / ≥{data.gate.min_plans_required}
                  </div>
                </div>
                <div className="rounded-md bg-surface-sunken p-2.5">
                  <div className="text-fg-muted">{t("metrics.gate.humanCards")}</div>
                  <div className="mt-0.5 text-ui font-semibold tabular">
                    {data.gate.max_non_f2_cards_per_plan} / ≤{data.gate.max_cards_allowed}
                  </div>
                </div>
                <div className="rounded-md bg-surface-sunken p-2.5">
                  <div className="text-fg-muted">{t("metrics.gate.questionAccuracy")}</div>
                  <div className="mt-0.5 text-ui font-semibold tabular">
                    {data.gate.questions_correct_pct != null ? `${data.gate.questions_correct_pct.toFixed(0)}%` : t("metrics.gate.awaitingPart7")}
                  </div>
                </div>
                <div className="rounded-md bg-surface-sunken p-2.5">
                  <div className="text-fg-muted">{t("metrics.gate.runsRatio")}</div>
                  <div className="mt-0.5 text-ui font-semibold tabular">
                    {data.gate.max_runs_to_estimate_ratio.toFixed(2)}× / ≤{data.gate.max_ratio_allowed.toFixed(1)}×
                  </div>
                </div>
              </div>
            </section>

            {/* §15.2 / §15.3 A/B Comparison */}
            <section aria-labelledby="metrics-ab-heading" className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-4">
              <h2 id="metrics-ab-heading" className="text-title font-semibold">
                {t("metrics.ab.title")}
              </h2>
              <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
                {[
                  { label: t("metrics.ab.channelsCohort"), c: data.ab.channels },
                  { label: t("metrics.ab.focusCohort"), c: data.ab.focus },
                ].map(({ label, c }) => (
                  <div key={label} className="flex flex-col gap-2 rounded-md border border-border bg-surface-sunken p-3 text-meta">
                    <div className="flex items-center justify-between">
                      <span className="text-ui font-semibold text-fg">{label}</span>
                      <span className="text-fg-muted">{t("metrics.ab.samples", { count: c.sample_count, completed: c.completed_count })}</span>
                    </div>
                    <dl className="grid grid-cols-2 gap-x-4 gap-y-1">
                      <dt className="text-fg-muted">{t("metrics.ab.msgPerTask")}</dt>
                      <dd className="text-right font-mono tabular">{c.avg_human_messages_per_task.toFixed(1)}</dd>
                      <dt className="text-fg-muted">{t("metrics.ab.cardsPerItem")}</dt>
                      <dd className="text-right font-mono tabular">{c.avg_human_cards.toFixed(1)}</dd>
                      <dt className="text-fg-muted">{t("metrics.ab.leadTime")}</dt>
                      <dd className="text-right font-mono tabular">{formatDuration(c.avg_lead_time_seconds)}</dd>
                      <dt className="text-fg-muted">{t("metrics.ab.runsPerTask")}</dt>
                      <dd className="text-right font-mono tabular">{c.avg_runs_per_task.toFixed(1)}</dd>
                      <dt className="text-fg-muted">{t("metrics.ab.costUsd")}</dt>
                      <dd className="text-right font-mono tabular">${c.avg_cost_usd.toFixed(2)}</dd>
                      <dt className="text-fg-muted">{t("metrics.ab.repairs14d")}</dt>
                      <dd className="text-right font-mono tabular">{c.total_repair_prs_14d}</dd>
                    </dl>
                  </div>
                ))}
              </div>

              <div className="flex flex-col gap-2 text-meta">
                <h3 className="font-semibold text-fg-muted">{t("metrics.ab.baselinesTitle")}</h3>
                {data.ab.baselines.length === 0 ? (
                  <p className="text-fg-subtle">{t("metrics.ab.baselinesEmpty")}</p>
                ) : (
                  <ul className="divide-y divide-border rounded-md border border-border">
                    {data.ab.baselines.map((b: ABBaseline) => (
                      <li key={b.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                        <div className="flex items-center gap-2">
                          <Badge tone="neutral">{b.size}</Badge>
                          <span className="font-medium text-fg">{b.title}</span>
                          {b.note ? <span className="text-fg-muted">· {b.note}</span> : null}
                        </div>
                        <span className="font-mono text-fg-muted tabular">
                          {b.human_messages} msg · {b.interruptions} int · {b.runs_count} runs · {formatDuration(b.lead_seconds)} · {b.repair_prs_14d} PR
                        </span>
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              {data.ab.channel_threads.length > 0 ? (
                <div className="flex flex-col gap-2 text-meta">
                  <h3 className="font-semibold text-fg-muted">{t("metrics.ab.channelThreadsTitle")}</h3>
                  <ul className="divide-y divide-border rounded-md border border-border">
                    {data.ab.channel_threads.map((th) => (
                      <li key={th.thread_root_id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                        <span className="truncate font-medium text-fg">
                          #{th.channel_name} · {th.title}
                        </span>
                        <span className="font-mono text-fg-muted tabular">
                          {th.human_messages} msg · {th.interruptions} int · {th.runs_count} runs · {formatDuration(th.lead_seconds)}
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
            </section>

            {/* §15.1 Per-plan metrics */}
            <section aria-labelledby="metrics-plans-heading" className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-4">
              <h2 id="metrics-plans-heading" className="text-title font-semibold">
                {t("metrics.plans.title")}
              </h2>
              {data.plans.length === 0 ? (
                <p className="text-ui text-fg-muted">{t("metrics.plans.empty")}</p>
              ) : (
                <div className="overflow-x-auto rounded-md border border-border">
                  <table className="w-full border-collapse text-left text-meta">
                    <thead className="bg-surface-sunken text-fg-muted">
                      <tr>
                        <th className="px-3 py-2">{t("metrics.plans.plan")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.tasks")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.humanMsgs")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.cards")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.questions")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.sendbacks")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.runs")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.quotaCost")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.repairs")}</th>
                        <th className="px-2 py-2">{t("metrics.plans.lead")}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {data.plans.map((pm) => (
                        <PlanMetricRow key={pm.plan_id} pm={pm} />
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>

            {/* §19.13 Session metrics */}
            <section aria-labelledby="metrics-sessions-heading" className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-4">
              <h2 id="metrics-sessions-heading" className="text-title font-semibold">
                {t("metrics.sessions.title")}
              </h2>
              <div className="grid grid-cols-1 gap-3 text-meta sm:grid-cols-2 lg:grid-cols-4">
                <div className="rounded-md bg-surface-sunken p-3">
                  <div className="text-fg-muted">{t("metrics.sessions.staleRatio")}</div>
                  <div className="mt-1 text-title font-semibold tabular">{data.sessions.stale_ratio_pct.toFixed(1)}%</div>
                  <div className="text-fg-subtle">
                    {t("metrics.sessions.staleTarget", { stale: data.sessions.stale_sessions, total: data.sessions.total_sessions })}
                  </div>
                </div>
                <div className="rounded-md bg-surface-sunken p-3">
                  <div className="text-fg-muted">{t("metrics.sessions.startContext")}</div>
                  <div className="mt-1 text-title font-semibold tabular">{data.sessions.avg_start_context_with_session} tok</div>
                  <div className="text-fg-subtle">
                    {t("metrics.sessions.startContextDetail", {
                      withTok: data.sessions.avg_start_context_with_session,
                      withN: data.sessions.samples_with_session,
                      withoutTok: data.sessions.avg_start_context_without_session,
                      withoutN: data.sessions.samples_without_session,
                    })}
                  </div>
                </div>
                <div className="rounded-md bg-surface-sunken p-3">
                  <div className="text-fg-muted">{t("metrics.sessions.blockedWait")}</div>
                  <div className="mt-1 text-title font-semibold tabular">{formatDuration(data.sessions.blocked_to_answer_median_seconds)}</div>
                  <div className="text-fg-subtle">
                    {t("metrics.sessions.blockedDetail", {
                      median: formatDuration(data.sessions.blocked_to_answer_median_seconds),
                      avg: formatDuration(data.sessions.blocked_to_answer_avg_seconds),
                      samples: data.sessions.blocked_answer_samples,
                    })}
                  </div>
                </div>
                <div className="rounded-md bg-surface-sunken p-3">
                  <div className="text-fg-muted">{t("metrics.sessions.untitled")}</div>
                  <div className="mt-1 text-title font-semibold tabular">{data.sessions.untitled_sessions}</div>
                  <div className="text-fg-subtle">
                    {t("metrics.sessions.untitledDetail", {
                      untitled: data.sessions.untitled_sessions,
                      total: data.sessions.total_sessions,
                      pct: data.sessions.untitled_pct.toFixed(0),
                    })}
                  </div>
                </div>
              </div>
            </section>
          </div>
        )}
      </div>
      <BaselineDialog open={addOpen} onOpenChange={setAddOpen} />
    </div>
  );
}
