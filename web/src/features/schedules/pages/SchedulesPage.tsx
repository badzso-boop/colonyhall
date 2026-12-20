// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { Fragment, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import {
  Bot,
  CalendarClock,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  Link2,
  MessageSquare,
  Pause,
  Pencil,
  Play,
  Plus,
  Sparkles,
  Wrench,
  XCircle,
  Zap,
} from "lucide-react";
import { conversationTitle, useChannels } from "@/features/conversation";
import { useActors, useSession } from "@/features/identity";
import { localeOf } from "@/shared/i18n";
import { useLocalStorage } from "@/shared/hooks";
import { cn, fullTime, openScheduleBuilder, relativeTime } from "@/shared/lib";
import { Badge, Button, Dialog, EmptyState, IconButton, Input, PageHeader, Skeleton, toast } from "@/shared/ui";
import {
  useAutomationRuns,
  useAutomations,
  useCancelSchedule,
  useDeleteAutomation,
  usePauseAutomation,
  usePauseSchedule,
  useResumeAutomation,
  useResumeSchedule,
  useRotateAutomationWebhook,
  useRunAutomationNow,
  useRunScheduleNow,
  useScheduleRuns,
  useSchedules,
  type Automation,
  type Schedule,
  type ScheduleRun,
} from "../api";
import { AutomationBuilderDialog } from "../components/AutomationBuilderDialog";
import { describeRule, parseCron } from "../rule";

type Filter = "active" | "paused" | "done" | "canceled";
const tone = {
  active: "success",
  paused: "warning",
  draft: "info",
  done: "neutral",
  canceled: "danger",
  deleted: "danger",
} as const;
const runTone: Record<ScheduleRun["state"], "success" | "danger" | "warning" | "info" | "neutral"> = {
  done: "success",
  failed: "danger",
  skipped: "warning",
  awaiting_approval: "warning",
  running: "info",
  pending: "neutral",
};

function messageLink(channelId: string, threadRootId: string | undefined, messageId: string): string {
  const params = new URLSearchParams();
  if (threadRootId) params.set("thread", threadRootId);
  params.set("msg", messageId);
  return `/c/${channelId}?${params.toString()}`;
}

export function RunHistoryPanel({
  runs,
  isPending,
  channelId,
  threadRootId,
}: {
  runs?: ScheduleRun[];
  isPending: boolean;
  channelId: string;
  threadRootId?: string;
}) {
  const { t, i18n } = useTranslation("schedules");
  const locale = localeOf(i18n.language);
  const now = new Date();
  if (isPending) return <Skeleton className="h-6 w-1/2" />;
  if (!runs || runs.length === 0) return <p className="text-meta text-fg-subtle">{t("runsEmpty")}</p>;
  return (
    <ul className="flex flex-col gap-1.5">
      {runs.map((r) => (
        <li key={r.id} className="flex flex-wrap items-center gap-2 text-meta">
          <Badge tone={runTone[r.state]}>{t(`runState.${r.state}`)}</Badge>
          {r.manual ? <Badge tone="info">{t("runManual")}</Badge> : null}
          {r.late ? <Badge tone="warning">{t("runLate")}</Badge> : null}
          <time dateTime={r.started_at} title={`${fullTime(r.started_at, locale)} (${relativeTime(r.started_at, now, locale)})`} className="tabular-nums text-fg-muted">
            {new Date(r.started_at).toLocaleString(locale, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" })}
          </time>
          {r.message_id ? (
            <Link to={messageLink(channelId, threadRootId, r.message_id)} className="text-accent hover:underline">
              {t("openMessage")}
            </Link>
          ) : null}
          {r.error ? <span className="text-danger">{r.error}</span> : null}
        </li>
      ))}
    </ul>
  );
}

function ScheduleRunsRow({ schedule }: { schedule: Schedule }) {
  const runs = useScheduleRuns(schedule.id, 10);
  return (
    <tr className="bg-surface-sunken/50">
      <td colSpan={9} className="px-4 py-2.5">
        <RunHistoryPanel runs={runs.data} isPending={runs.isPending} channelId={schedule.channel_id} threadRootId={schedule.thread_root_id} />
      </td>
    </tr>
  );
}

function AutomationRunsRow({ automation }: { automation: Automation }) {
  const runs = useAutomationRuns(automation.id, 10);
  return (
    <tr className="bg-surface-sunken/50">
      <td colSpan={9} className="px-4 py-2.5">
        <RunHistoryPanel runs={runs.data} isPending={runs.isPending} channelId={automation.output.channel_id} threadRootId={automation.output.thread_root_id} />
      </td>
    </tr>
  );
}

type UnifiedRow = { kind: "schedule"; item: Schedule } | { kind: "automation"; item: Automation };

function matchesFilter(row: UnifiedRow, filter: Filter): boolean {
  if (row.kind === "schedule") return row.item.state === filter;
  const st = row.item.state;
  if (filter === "active") return st === "active";
  if (filter === "paused") return st === "paused" || st === "draft";
  if (filter === "done") return st === "done";
  return st === "deleted";
}

/** Schedules & Automations: one unified list with edit, pause/resume, run-now, history, and builders. */
export default function SchedulesPage() {
  const { t, i18n } = useTranslation("schedules");
  const locale = localeOf(i18n.language);
  const schedList = useSchedules();
  const autoList = useAutomations();
  const channels = useChannels();
  const actors = useActors();
  const session = useSession();

  const cancelSched = useCancelSchedule();
  const pauseSched = usePauseSchedule();
  const resumeSched = useResumeSchedule();
  const runSchedNow = useRunScheduleNow();

  const deleteAuto = useDeleteAutomation();
  const pauseAuto = usePauseAutomation();
  const resumeAuto = useResumeAutomation();
  const runAutoNow = useRunAutomationNow();
  const rotateHook = useRotateAutomationWebhook();

  const [filter, setFilter] = useLocalStorage<Filter>("colony.schedules.filter", "active");
  const [everyone, setEveryone] = useState(false);
  const [confirmRow, setConfirmRow] = useState<UnifiedRow | null>(null);
  const [expandedKey, setExpandedKey] = useState<string | null>(null);
  const [builderOpen, setBuilderOpen] = useState(false);
  const [editingAuto, setEditingAuto] = useState<Automation | null>(null);
  const [rotatedHook, setRotatedHook] = useState<string | null>(null);
  const [copiedHook, setCopiedHook] = useState(false);

  const me = session.data?.actor;
  const admin = me?.role === "owner" || me?.role === "admin";
  const now = new Date();

  const rows = useMemo<UnifiedRow[]>(() => {
    const out: UnifiedRow[] = [];
    for (const s of schedList.data ?? []) {
      const r: UnifiedRow = { kind: "schedule", item: s };
      if (matchesFilter(r, filter) && (everyone || s.created_by === me?.id)) out.push(r);
    }
    for (const a of autoList.data ?? []) {
      const r: UnifiedRow = { kind: "automation", item: a };
      if (matchesFilter(r, filter) && (everyone || a.created_by === me?.id)) out.push(r);
    }
    return out;
  }, [schedList.data, autoList.data, filter, everyone, me?.id]);

  const channelTitle = (id: string) => {
    const ch = channels.data?.find((c) => c.id === id);
    return ch && actors.data ? conversationTitle(ch, actors.data, me?.id ?? "") : "…";
  };
  const repeat = (s: Schedule) => {
    if (!s.cron) return t("modes.once");
    const rule = parseCron(s.cron);
    return rule.mode === "advanced" ? <span className="font-mono">{s.cron}</span> : describeRule(rule, t, locale);
  };
  const triggerLabel = (a: Automation) => {
    if (a.trigger.kind === "cron" && a.trigger.cron) {
      const rule = parseCron(a.trigger.cron);
      return (
        <>
          {rule.mode === "advanced" ? <span className="font-mono">{a.trigger.cron}</span> : describeRule(rule, t, locale)}
          {a.trigger.timezone ? <span className="block text-meta text-fg-subtle">{a.trigger.timezone}</span> : null}
        </>
      );
    }
    if (a.trigger.kind === "at") {
      return (
        <>
          {t("modes.once")}
          {a.trigger.timezone ? <span className="block text-meta text-fg-subtle">{a.trigger.timezone}</span> : null}
        </>
      );
    }
    if (a.trigger.kind === "message" && a.trigger.message) {
      return (
        <>
          {t("automation.triggerMessageSummary", { channel: channelTitle(a.trigger.message.channel_id) })}
          {a.trigger.message.contains ? <span className="block font-mono text-meta text-fg-subtle">“{a.trigger.message.contains}”</span> : null}
        </>
      );
    }
    return t("automation.triggers.webhook");
  };
  const copySchedule = (s: Schedule) =>
    openScheduleBuilder({ body: s.body, channelId: s.channel_id, threadRootId: s.thread_root_id, cron: s.cron || undefined, timezone: s.timezone, catchUp: s.catch_up });
  const editSchedule = (s: Schedule) =>
    openScheduleBuilder({
      id: s.id,
      body: s.body,
      channelId: s.channel_id,
      threadRootId: s.thread_root_id,
      cron: s.cron || undefined,
      at: s.cron ? undefined : s.next_run_at,
      timezone: s.timezone,
      catchUp: s.catch_up,
    });
  const onErr = (e: unknown) => toast(e instanceof Error ? e.message : String(e), { tone: "danger" });
  const when = (iso?: string) =>
    iso ? (
      <time dateTime={iso} title={`${fullTime(iso, locale)} (${relativeTime(iso, now, locale)})`}>
        {new Date(iso).toLocaleString(locale, { month: "short", day: "numeric", weekday: "short", hour: "2-digit", minute: "2-digit" })}
      </time>
    ) : (
      t("never")
    );

  const actionIcon = (a: Automation) => {
    if (a.action.kind === "ask_agent") return <Bot aria-hidden className="mt-0.5 size-4 shrink-0 text-fg-muted" />;
    if (a.action.kind === "run_tool") return <Wrench aria-hidden className="mt-0.5 size-4 shrink-0 text-fg-muted" />;
    return <Sparkles aria-hidden className="mt-0.5 size-4 shrink-0 text-fg-muted" />;
  };

  const loaded = Boolean(schedList.data || autoList.data);

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        icon={<CalendarClock className="size-5" />}
        title={t("title")}
        actions={
          <div className="flex items-center gap-2">
            <Button variant="secondary" size="sm" icon={<Sparkles className="size-4" />} onClick={() => { setEditingAuto(null); setBuilderOpen(true); }}>
              {t("automation.newButton")}
            </Button>
            <Button variant="primary" size="sm" icon={<Plus className="size-4" />} onClick={() => openScheduleBuilder({ body: "" })}>
              {t("new")}
            </Button>
          </div>
        }
      />
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
        <div className="flex flex-wrap items-center gap-2">
          <div role="radiogroup" aria-label={t("filters.label")} className="flex rounded-md border border-border p-0.5">
            {(["active", "paused", "done", "canceled"] as const).map((f) => (
              <button
                key={f}
                type="button"
                role="radio"
                aria-checked={filter === f}
                onClick={() => setFilter(f)}
                className={cn("rounded-sm px-2.5 py-1 text-ui", filter === f ? "bg-accent-soft font-semibold text-fg" : "text-fg-muted")}
              >
                {t(`filters.${f}`)}
              </button>
            ))}
          </div>
          {admin ? (
            <button
              type="button"
              aria-pressed={everyone}
              onClick={() => setEveryone(!everyone)}
              className={cn("rounded-md border px-2.5 py-1 text-ui", everyone ? "border-accent bg-accent-soft font-semibold" : "border-border text-fg-muted")}
            >
              {t("filters.everyone")}
            </button>
          ) : null}
        </div>
        {schedList.isPending && autoList.isPending ? <Skeleton className="h-6 w-2/3" /> : null}
        {loaded && rows.length === 0 ? <EmptyState icon={<CalendarClock className="size-8" />} title={t("empty")} body={t("emptyBody")} /> : null}
        {rows.length ? (
          <div className="overflow-x-auto rounded-lg border border-border">
            <table className="w-full min-w-[56rem] text-left text-ui">
              <thead className="bg-surface-sunken text-meta text-fg-muted">
                <tr>
                  {(["message", "where", "repeat", "next", "last", "runs", "state", "error"] as const).map((c) => (
                    <th key={c} scope="col" className="px-3 py-2 font-semibold">
                      {t(`cols.${c}`)}
                    </th>
                  ))}
                  <th scope="col" className="px-3 py-2">
                    <span className="sr-only">{t("cols.actions")}</span>
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {rows.map((row) => {
                  if (row.kind === "schedule") {
                    const s = row.item;
                    const key = `s:${s.id}`;
                    const expanded = expandedKey === key;
                    const author = actors.data?.get(s.created_by);
                    return (
                      <Fragment key={key}>
                        <tr className="align-top">
                          <td className="max-w-64 px-3 py-2">
                            <div className="flex items-start gap-1.5">
                              <IconButton
                                size="sm"
                                label={t("history")}
                                icon={expanded ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                                onClick={() => setExpandedKey(expanded ? null : key)}
                              />
                              <MessageSquare aria-hidden className="mt-1 size-3.5 shrink-0 text-fg-muted" />
                              <div className="min-w-0">
                                <span className="block truncate font-medium">{s.body.split("\n")[0]}</span>
                                {everyone && author ? <span className="text-meta text-fg-subtle">{t("by", { name: author.display_name || author.handle })}</span> : null}
                              </div>
                            </div>
                          </td>
                          <td className="px-3 py-2">
                            <Link to={`/c/${s.channel_id}${s.thread_root_id ? `?thread=${s.thread_root_id}` : ""}`} className="hover:underline">
                              {channelTitle(s.channel_id)}
                            </Link>
                          </td>
                          <td className="px-3 py-2">
                            {repeat(s)}
                            <span className="block text-meta text-fg-subtle">{s.timezone}</span>
                          </td>
                          <td className="px-3 py-2 whitespace-nowrap">{s.state === "active" ? when(s.next_run_at) : t("never")}</td>
                          <td className="px-3 py-2 whitespace-nowrap">
                            {s.last_run_at && s.last_message_id ? (
                              <Link to={messageLink(s.channel_id, s.thread_root_id, s.last_message_id)} title={t("openLast")} className="hover:underline">
                                {when(s.last_run_at)}
                              </Link>
                            ) : (
                              when(s.last_run_at)
                            )}
                          </td>
                          <td className="px-3 py-2 tabular-nums">{s.run_count}</td>
                          <td className="px-3 py-2">
                            <Badge tone={tone[s.state]}>{t(`state.${s.state}`)}</Badge>
                          </td>
                          <td className="max-w-48 px-3 py-2">
                            {s.last_error ? (
                              <span className="line-clamp-2 text-meta text-danger" title={s.last_error}>
                                {s.last_error}
                              </span>
                            ) : null}
                          </td>
                          <td className="px-2 py-1.5 whitespace-nowrap">
                            {s.state === "active" || s.state === "paused" ? (
                              <IconButton size="sm" label={t("edit")} icon={<Pencil className="size-3.5" />} onClick={() => editSchedule(s)} />
                            ) : null}
                            {s.state === "active" ? (
                              <IconButton
                                size="sm"
                                label={t("pause")}
                                icon={<Pause className="size-3.5" />}
                                onClick={() => pauseSched.mutate(s.id, { onSuccess: () => toast(t("pausedToast")), onError: onErr })}
                              />
                            ) : null}
                            {s.state === "paused" ? (
                              <IconButton
                                size="sm"
                                label={t("resume")}
                                icon={<Play className="size-3.5" />}
                                onClick={() =>
                                  resumeSched.mutate(s.id, {
                                    onSuccess: (res) => toast(t("resumedToast", { when: new Date(res.next_run_at).toLocaleString(locale) })),
                                    onError: onErr,
                                  })
                                }
                              />
                            ) : null}
                            {s.state !== "canceled" ? (
                              <IconButton
                                size="sm"
                                label={t("runNow")}
                                icon={<Zap className="size-3.5" />}
                                onClick={() => runSchedNow.mutate(s.id, { onSuccess: () => toast(t("ranNowToast")), onError: onErr })}
                              />
                            ) : null}
                            <IconButton size="sm" label={t("copy")} icon={<Copy className="size-3.5" />} onClick={() => copySchedule(s)} />
                            {s.state === "active" || s.state === "paused" ? (
                              <IconButton size="sm" label={t("cancelSchedule")} icon={<XCircle className="size-3.5" />} onClick={() => setConfirmRow(row)} />
                            ) : null}
                          </td>
                        </tr>
                        {expanded ? <ScheduleRunsRow schedule={s} /> : null}
                      </Fragment>
                    );
                  }

                  const a = row.item;
                  const key = `a:${a.id}`;
                  const expanded = expandedKey === key;
                  const author = actors.data?.get(a.created_by);
                  const drafter = a.drafted_by ? actors.data?.get(a.drafted_by) : undefined;
                  return (
                    <Fragment key={key}>
                      <tr className="align-top">
                        <td className="max-w-64 px-3 py-2">
                          <div className="flex items-start gap-1.5">
                            <IconButton
                              size="sm"
                              label={t("history")}
                              icon={expanded ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                              onClick={() => setExpandedKey(expanded ? null : key)}
                            />
                            {actionIcon(a)}
                            <div className="min-w-0">
                              <span className="block truncate font-medium">{a.title}</span>
                              {drafter ? (
                                <span className="block text-meta text-fg-subtle">{t("automation.draftedBy", { handle: drafter.handle })}</span>
                              ) : null}
                              {everyone && author ? <span className="block text-meta text-fg-subtle">{t("by", { name: author.display_name || author.handle })}</span> : null}
                            </div>
                          </div>
                        </td>
                        <td className="px-3 py-2">
                          <Link to={`/c/${a.output.channel_id}${a.output.thread_root_id ? `?thread=${a.output.thread_root_id}` : ""}`} className="hover:underline">
                            {channelTitle(a.output.channel_id)}
                          </Link>
                        </td>
                        <td className="px-3 py-2">{triggerLabel(a)}</td>
                        <td className="px-3 py-2 whitespace-nowrap">{a.state === "active" && a.next_run_at ? when(a.next_run_at) : t("never")}</td>
                        <td className="px-3 py-2 whitespace-nowrap">
                          {a.last_run_at && a.last_message_id ? (
                            <Link to={messageLink(a.output.channel_id, a.output.thread_root_id, a.last_message_id)} title={t("openLast")} className="hover:underline">
                              {when(a.last_run_at)}
                            </Link>
                          ) : (
                            when(a.last_run_at)
                          )}
                        </td>
                        <td className="px-3 py-2 tabular-nums">{a.run_count}</td>
                        <td className="px-3 py-2">
                          <Badge tone={tone[a.state]}>{t(`state.${a.state}`)}</Badge>
                        </td>
                        <td className="max-w-48 px-3 py-2">
                          {a.last_error ? (
                            <span className="line-clamp-2 text-meta text-danger" title={a.last_error}>
                              {a.last_error}
                            </span>
                          ) : null}
                        </td>
                        <td className="px-2 py-1.5 whitespace-nowrap">
                          {a.state === "active" || a.state === "paused" ? (
                            <IconButton
                              size="sm"
                              label={t("edit")}
                              icon={<Pencil className="size-3.5" />}
                              onClick={() => {
                                setEditingAuto(a);
                                setBuilderOpen(true);
                              }}
                            />
                          ) : null}
                          {a.state === "active" ? (
                            <IconButton
                              size="sm"
                              label={t("pause")}
                              icon={<Pause className="size-3.5" />}
                              onClick={() => pauseAuto.mutate(a.id, { onSuccess: () => toast(t("pausedToast")), onError: onErr })}
                            />
                          ) : null}
                          {a.state === "paused" ? (
                            <IconButton
                              size="sm"
                              label={t("resume")}
                              icon={<Play className="size-3.5" />}
                              onClick={() =>
                                resumeAuto.mutate(a.id, {
                                  onSuccess: (res) =>
                                    toast(
                                      res.next_run_at
                                        ? t("resumedToast", { when: new Date(res.next_run_at).toLocaleString(locale) })
                                        : t("automation.resumedNoDate"),
                                    ),
                                  onError: onErr,
                                })
                              }
                            />
                          ) : null}
                          {a.state !== "deleted" && a.state !== "draft" ? (
                            <IconButton
                              size="sm"
                              label={t("runNow")}
                              icon={<Zap className="size-3.5" />}
                              onClick={() => runAutoNow.mutate(a.id, { onSuccess: () => toast(t("automation.queuedToast")), onError: onErr })}
                            />
                          ) : null}
                          {a.trigger.kind === "webhook" && a.state !== "deleted" && a.state !== "draft" ? (
                            a.has_webhook ? (
                              <IconButton
                                size="sm"
                                label={t("automation.rotateWebhook")}
                                icon={<Link2 className="size-3.5" />}
                                onClick={() =>
                                  rotateHook.mutate(a.id, {
                                    onSuccess: (res) => {
                                      setCopiedHook(false);
                                      setRotatedHook(res.path);
                                    },
                                    onError: onErr,
                                  })
                                }
                              />
                            ) : (
                              <Button
                                size="sm"
                                variant="secondary"
                                icon={<Link2 className="size-3.5" />}
                                onClick={() =>
                                  rotateHook.mutate(a.id, {
                                    onSuccess: (res) => {
                                      setCopiedHook(false);
                                      setRotatedHook(res.path);
                                    },
                                    onError: onErr,
                                  })
                                }
                              >
                                {t("automation.createWebhook")}
                              </Button>
                            )
                          ) : null}
                          {a.state !== "deleted" ? (
                            <IconButton size="sm" label={t("cancelSchedule")} icon={<XCircle className="size-3.5" />} onClick={() => setConfirmRow(row)} />
                          ) : null}
                        </td>
                      </tr>
                      {expanded ? <AutomationRunsRow automation={a} /> : null}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : null}
      </div>

      {builderOpen ? (
        <AutomationBuilderDialog
          initial={editingAuto}
          onClose={() => {
            setBuilderOpen(false);
            setEditingAuto(null);
          }}
        />
      ) : null}

      <Dialog
        open={confirmRow !== null}
        onOpenChange={(o) => !o && setConfirmRow(null)}
        title={t("cancelTitle")}
        description={
          confirmRow
            ? t("cancelBody", { body: confirmRow.kind === "schedule" ? confirmRow.item.body.split("\n")[0] : confirmRow.item.title })
            : undefined
        }
        closeLabel={t("close")}
        footer={
          <>
            <Button onClick={() => setConfirmRow(null)}>{t("keep")}</Button>
            <Button
              variant="danger"
              loading={cancelSched.isPending || deleteAuto.isPending}
              onClick={() => {
                if (!confirmRow) return;
                if (confirmRow.kind === "schedule") {
                  cancelSched.mutate(confirmRow.item.id, { onSuccess: () => setConfirmRow(null), onError: onErr });
                } else {
                  deleteAuto.mutate(confirmRow.item.id, { onSuccess: () => setConfirmRow(null), onError: onErr });
                }
              }}
            >
              {t("cancelSchedule")}
            </Button>
          </>
        }
      >
        {null}
      </Dialog>

      <Dialog
        open={rotatedHook !== null}
        onOpenChange={(o) => !o && setRotatedHook(null)}
        title={t("automation.webhookReadyTitle")}
        closeLabel={t("close")}
        footer={
          <Button variant="primary" onClick={() => setRotatedHook(null)}>
            {t("close")}
          </Button>
        }
      >
        {rotatedHook ? (
          <div className="flex flex-col gap-3">
            <p className="text-ui text-fg-muted">{t("automation.webhookReadyHint")}</p>
            <div className="flex items-center gap-2">
              <Input readOnly value={`${window.location.origin}${rotatedHook}`} className="font-mono text-meta" />
              <Button
                variant="secondary"
                size="sm"
                icon={copiedHook ? <Check className="size-4" /> : <Copy className="size-4" />}
                onClick={() => {
                  void navigator.clipboard?.writeText(`${window.location.origin}${rotatedHook}`);
                  setCopiedHook(true);
                }}
              >
                {copiedHook ? t("automation.copied") : t("automation.copyUrl")}
              </Button>
            </div>
          </div>
        ) : null}
      </Dialog>
    </div>
  );
}
