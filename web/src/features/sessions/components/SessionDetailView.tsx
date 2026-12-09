// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { ArrowRightLeft, Check, Copy, Edit3, MessageSquare, Pause, Play, UserCheck, X } from "lucide-react";
import { useActors, useSession } from "@/features/identity";
import { useNow } from "@/shared/hooks";
import { localeOf } from "@/shared/i18n";
import { fullTime, relativeTime } from "@/shared/lib";
import { Badge, Button, Dialog, EmptyState, IconButton, Input, Notice, Select, Skeleton, Tab, TabList, TabPanel, Tabs, Textarea, toast } from "@/shared/ui";
import { useHandoverSession, usePauseSession, usePromoteLogEntry, useRenameSession, useSessionDetail, useTakeoverSession } from "../api";
import { filterLogEntries, priorGoals, SESSION_LOG_KINDS, type SessionStateVersion } from "../model";
import { SessionStatusBadge } from "./SessionStatusBadge";

export function SessionDetailView({
  sessionId,
  onOpenThread,
}: {
  sessionId: string;
  onOpenThread?: (threadRootId: string) => void;
}) {
  const { t, i18n } = useTranslation("sessions");
  const locale = localeOf(i18n.language);
  const now = useNow();
  const viewer = useSession();
  const isHuman = viewer.data?.actor?.kind === "human";
  const actors = useActors();
  const detail = useSessionDetail(sessionId);

  const rename = useRenameSession();
  const pause = usePauseSession();
  const handover = useHandoverSession();
  const takeover = useTakeoverSession();
  const promote = usePromoteLogEntry();

  const [editingName, setEditingName] = useState(false);
  const [nameDraft, setNameDraft] = useState("");
  const [selectedVersion, setSelectedVersion] = useState<number | null>(null);
  const [logKind, setLogKind] = useState<string>("all");
  const [handoverOpen, setHandoverOpen] = useState(false);
  const [handoverTarget, setHandoverTarget] = useState("");
  const [handoverNote, setHandoverNote] = useState("");
  const [takeoverMd, setTakeoverMd] = useState<string | null>(null);
  const [copiedMd, setCopiedMd] = useState(false);

  const agents = useMemo(
    () => [...(actors.data?.values() ?? [])].filter((a) => a.kind === "agent").sort((a, b) => a.handle.localeCompare(b.handle)),
    [actors.data],
  );

  if (detail.isError) return <EmptyState title={t("notFound")} />;
  if (!detail.data) return <Skeleton className="h-32 w-full" />;

  const { session, latest_state, versions, log, name_history } = detail.data;
  const displayedState: SessionStateVersion | undefined =
    selectedVersion !== null ? versions.find((v) => v.version === selectedVersion) ?? latest_state : latest_state;
  const oldGoals = displayedState ? priorGoals(versions, displayedState.goal) : [];
  const filteredLog = filterLogEntries(log, logKind);
  const agent = actors.data?.get(session.owner_agent_id);
  const isPaused = session.status === "paused";
  const canOperate = isHuman;

  function submitRename() {
    const trimmed = nameDraft.trim();
    if (!trimmed) return;
    rename.mutate(
      { sessionId: session.id, name: trimmed },
      {
        onSuccess: () => setEditingName(false),
        onError: (e) => toast(e instanceof Error ? e.message : String(e), { tone: "danger" }),
      },
    );
  }

  function submitHandover() {
    if (!handoverTarget) return;
    handover.mutate(
      { sessionId: session.id, toAgentId: handoverTarget, note: handoverNote.trim() || undefined },
      {
        onSuccess: () => {
          setHandoverOpen(false);
          setHandoverTarget("");
          setHandoverNote("");
        },
        onError: (e) => toast(e instanceof Error ? e.message : String(e), { tone: "danger" }),
      },
    );
  }

  function handleTakeover() {
    takeover.mutate(
      { sessionId: session.id },
      {
        onSuccess: (res) => {
          setCopiedMd(false);
          setTakeoverMd(res.markdown);
        },
        onError: (e) => toast(e instanceof Error ? e.message : String(e), { tone: "danger" }),
      },
    );
  }

  async function copyTakeover() {
    if (!takeoverMd) return;
    await navigator.clipboard?.writeText(takeoverMd);
    setCopiedMd(true);
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-border pb-3">
        <div className="min-w-0 flex-1">
          {editingName ? (
            <div className="flex flex-wrap items-center gap-2">
              <Input
                aria-label={t("actions.rename")}
                value={nameDraft}
                onChange={(e) => setNameDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") submitRename();
                  if (e.key === "Escape") setEditingName(false);
                }}
                className="max-w-xs font-mono text-ui"
              />
              <Button size="sm" variant="primary" loading={rename.isPending} onClick={submitRename}>
                {t("actions.renameSave")}
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setEditingName(false)}>
                {t("actions.renameCancel")}
              </Button>
            </div>
          ) : (
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="truncate font-mono text-title font-semibold text-fg">{session.name}</h2>
              {canOperate ? (
                <IconButton
                  size="sm"
                  label={t("actions.rename")}
                  icon={<Edit3 className="size-3.5" />}
                  onClick={() => {
                    setNameDraft(session.name);
                    setEditingName(true);
                  }}
                />
              ) : null}
              <Badge mono tone="neutral">{t("detail.version", { version: session.current_version })}</Badge>
            </div>
          )}
          <div className="mt-1.5 flex flex-wrap items-center gap-2 text-meta text-fg-muted">
            <SessionStatusBadge session={session} />
            {agent ? <span>@{agent.handle}</span> : null}
            <time dateTime={session.updated_at} title={fullTime(session.updated_at, locale)}>
              {relativeTime(session.updated_at, now, locale)}
            </time>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {onOpenThread ? (
            <Button size="sm" icon={<MessageSquare className="size-3.5" />} onClick={() => onOpenThread(session.thread_root_id)}>
              {t("openThread")}
            </Button>
          ) : null}
          {canOperate ? (
            <>
              <Button
                size="sm"
                loading={pause.isPending}
                icon={isPaused ? <Play className="size-3.5" /> : <Pause className="size-3.5" />}
                onClick={() =>
                  pause.mutate(
                    { sessionId: session.id, pause: !isPaused },
                    { onError: (e) => toast(e instanceof Error ? e.message : String(e), { tone: "danger" }) },
                  )
                }
              >
                {isPaused ? t("actions.resume") : t("actions.pause")}
              </Button>
              <Button
                size="sm"
                icon={<ArrowRightLeft className="size-3.5" />}
                onClick={() => {
                  const other = agents.find((a) => a.id !== session.owner_agent_id)?.id ?? "";
                  setHandoverTarget(other);
                  setHandoverOpen(true);
                }}
              >
                {t("actions.handover")}
              </Button>
              <Button size="sm" loading={takeover.isPending} icon={<UserCheck className="size-3.5" />} onClick={handleTakeover}>
                {t("actions.takeover")}
              </Button>
            </>
          ) : null}
        </div>
      </div>

      <Tabs defaultValue="state">
        <TabList label={t("detail.tabs.label")}>
          <Tab value="state">{t("detail.tabs.state")}</Tab>
          <Tab value="log">{t("detail.tabs.log", { count: log.length })}</Tab>
          <Tab value="history">{t("detail.tabs.history")}</Tab>
        </TabList>

        <TabPanel value="state" className="pt-3">
          {versions.length > 1 ? (
            <div className="mb-3 flex items-center gap-2 text-ui">
              <label htmlFor="session-version-select" className="text-fg-muted">
                {t("detail.viewingVersion")}:
              </label>
              <Select
                id="session-version-select"
                className="w-auto"
                value={displayedState?.version ?? session.current_version}
                onChange={(e) => setSelectedVersion(Number(e.target.value))}
              >
                {[...versions]
                  .sort((a, b) => b.version - a.version)
                  .map((v) => (
                    <option key={v.id} value={v.version}>
                      v{v.version}
                      {v.version === latest_state?.version ? ` (${t("detail.latest")})` : ""}
                    </option>
                  ))}
              </Select>
            </div>
          ) : null}

          {!displayedState ? (
            <EmptyState title={t("detail.noState")} />
          ) : (
            <div className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-4 text-ui">
              <section>
                <h3 className="text-meta font-semibold tracking-wide text-fg-subtle uppercase">{t("detail.goal")}</h3>
                {oldGoals.map((g) => (
                  <p key={g.version} className="mt-0.5 text-fg-subtle line-through" title={t("detail.previousGoal", { version: g.version })}>
                    {g.goal}
                  </p>
                ))}
                <p className="mt-0.5 font-medium text-fg">{displayedState.goal}</p>
              </section>

              {displayedState.blocker ? (
                <Notice tone="danger">
                  <p className="font-semibold">{t("detail.blocker")}: {displayedState.blocker.text}</p>
                  {displayedState.blocker.waiting_for ? (
                    <p className="text-meta text-fg-muted">{t("detail.waitingFor", { who: displayedState.blocker.waiting_for })}</p>
                  ) : null}
                  {displayedState.blocker.ref ? <p className="font-mono text-meta">{displayedState.blocker.ref}</p> : null}
                </Notice>
              ) : null}

              {displayedState.progress.length > 0 ? (
                <section>
                  <h3 className="text-meta font-semibold tracking-wide text-fg-subtle uppercase">{t("detail.progress")}</h3>
                  <ol className="mt-1 list-decimal space-y-1 pl-5 text-fg">
                    {displayedState.progress.map((item, i) => (
                      <li key={i}>{item}</li>
                    ))}
                  </ol>
                </section>
              ) : null}

              {displayedState.next.length > 0 ? (
                <section>
                  <h3 className="text-meta font-semibold tracking-wide text-fg-subtle uppercase">{t("detail.next")}</h3>
                  <ol className="mt-1 list-decimal space-y-1 pl-5 text-fg">
                    {displayedState.next.map((item, i) => (
                      <li key={i}>{item}</li>
                    ))}
                  </ol>
                </section>
              ) : null}

              {displayedState.links.length > 0 ? (
                <section>
                  <h3 className="text-meta font-semibold tracking-wide text-fg-subtle uppercase">{t("detail.links")}</h3>
                  <div className="mt-1 flex flex-wrap gap-1.5">
                    {displayedState.links.map((lk, i) => (
                      <Badge key={i} mono tone="neutral">
                        {lk.kind}: {lk.ref}
                      </Badge>
                    ))}
                  </div>
                </section>
              ) : null}

              {displayedState.notes ? (
                <section>
                  <h3 className="text-meta font-semibold tracking-wide text-fg-subtle uppercase">{t("detail.notes")}</h3>
                  <p className="mt-1 whitespace-pre-wrap text-fg-muted">{displayedState.notes}</p>
                </section>
              ) : null}

              <footer className="border-t border-border pt-2 text-meta text-fg-subtle">
                {t("detail.updatedBy", { who: displayedState.updated_by_handle || "—" })} · {fullTime(displayedState.created_at, locale)}
              </footer>
            </div>
          )}
        </TabPanel>

        <TabPanel value="log" className="pt-3">
          <div className="mb-3 flex items-center gap-2">
            <Select aria-label={t("log.filterKind")} className="max-w-52" value={logKind} onChange={(e) => setLogKind(e.target.value)}>
              <option value="all">{t("log.allKinds")}</option>
              {SESSION_LOG_KINDS.map((k) => (
                <option key={k} value={k}>
                  {t(`log.kinds.${k}`)}
                </option>
              ))}
            </Select>
          </div>
          {filteredLog.length === 0 ? (
            <EmptyState title={t("log.empty")} />
          ) : (
            <ul className="flex flex-col gap-2">
              {filteredLog.map((entry) => (
                <li key={entry.id} className="rounded-lg border border-border bg-surface p-3 text-ui">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge mono tone="neutral">#{entry.seq}</Badge>
                      <Badge tone={entry.kind === "rule_exception" ? "warning" : entry.kind === "goal_changed" ? "info" : "neutral"}>
                        {t(`log.kinds.${entry.kind}`)}
                      </Badge>
                      {entry.promote && entry.promotion_state === "pending" ? <Badge tone="accent">{t("log.promoteCandidate")}</Badge> : null}
                      {entry.promotion_state === "promoted" ? <Badge tone="success">{t("log.promoted")}</Badge> : null}
                      {entry.promotion_state === "dismissed" ? <Badge tone="neutral">{t("log.dismissed")}</Badge> : null}
                    </div>
                    <span className="text-meta text-fg-subtle">
                      {entry.by_label} · {relativeTime(entry.created_at, now, locale)}
                    </span>
                  </div>
                  <p className="mt-1.5 font-medium text-fg">{entry.decision}</p>
                  {entry.rationale ? (
                    <p className="mt-1 text-meta text-fg-muted">
                      <span className="font-semibold">{t("log.rationale")}:</span> {entry.rationale}
                    </p>
                  ) : null}
                  {entry.alternatives ? (
                    <p className="mt-0.5 text-meta text-fg-subtle">
                      <span className="font-semibold">{t("log.alternatives")}:</span> {entry.alternatives}
                    </p>
                  ) : null}
                  {entry.refs.length > 0 ? (
                    <div className="mt-1.5 flex flex-wrap gap-1">
                      {entry.refs.map((r, i) => (
                        <Badge key={i} mono tone="neutral">{r}</Badge>
                      ))}
                    </div>
                  ) : null}
                  {canOperate && entry.promote && entry.promotion_state === "pending" ? (
                    <div className="mt-2 flex items-center gap-2">
                      <Button
                        size="sm"
                        variant="primary"
                        loading={promote.isPending}
                        icon={<Check className="size-3.5" />}
                        onClick={() => promote.mutate({ sessionId: session.id, entryId: entry.id, approve: true })}
                      >
                        {t("log.approve")}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        loading={promote.isPending}
                        icon={<X className="size-3.5" />}
                        onClick={() => promote.mutate({ sessionId: session.id, entryId: entry.id, approve: false })}
                      >
                        {t("log.dismiss")}
                      </Button>
                    </div>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </TabPanel>

        <TabPanel value="history" className="pt-3">
          <div className="flex flex-col gap-4 text-ui">
            <section>
              <h3 className="mb-2 text-meta font-semibold tracking-wide text-fg-subtle uppercase">{t("history.namesTitle")}</h3>
              {name_history.length === 0 ? (
                <p className="text-fg-muted">{t("history.noNames")}</p>
              ) : (
                <ul className="flex flex-col gap-1.5">
                  {name_history.map((nh) => (
                    <li key={nh.id} className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface px-3 py-2">
                      <span className="font-mono text-meta text-fg-subtle line-through">{nh.old_name}</span>
                      <span aria-hidden>→</span>
                      <span className="font-mono text-meta font-medium text-fg">{nh.new_name}</span>
                      <span className="ml-auto text-meta text-fg-subtle">{fullTime(nh.created_at, locale)}</span>
                    </li>
                  ))}
                </ul>
              )}
            </section>
            <section>
              <h3 className="mb-2 text-meta font-semibold tracking-wide text-fg-subtle uppercase">{t("history.versionsTitle")}</h3>
              <ul className="flex flex-col gap-1.5">
                {[...versions]
                  .sort((a, b) => b.version - a.version)
                  .map((v) => (
                    <li key={v.id} className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface px-3 py-2">
                      <Badge mono tone="neutral">v{v.version}</Badge>
                      <Badge tone="neutral">{t(`statuses.${v.status}`)}</Badge>
                      <span className="min-w-0 flex-1 truncate">{v.goal}</span>
                      <span className="text-meta text-fg-subtle">{fullTime(v.created_at, locale)}</span>
                    </li>
                  ))}
              </ul>
            </section>
          </div>
        </TabPanel>
      </Tabs>

      <Dialog
        open={handoverOpen}
        onOpenChange={setHandoverOpen}
        title={t("actions.handoverTitle")}
        closeLabel={t("common:close")}
        footer={
          <>
            <Button variant="ghost" onClick={() => setHandoverOpen(false)}>{t("actions.renameCancel")}</Button>
            <Button variant="primary" loading={handover.isPending} disabled={!handoverTarget} onClick={submitHandover}>
              {t("actions.handoverSubmit")}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1 text-ui">
            <span className="font-medium">{t("actions.handoverTarget")}</span>
            <Select value={handoverTarget} onChange={(e) => setHandoverTarget(e.target.value)}>
              {agents
                .filter((a) => a.id !== session.owner_agent_id)
                .map((a) => (
                  <option key={a.id} value={a.id}>@{a.handle}</option>
                ))}
            </Select>
          </label>
          <label className="flex flex-col gap-1 text-ui">
            <span className="font-medium">{t("actions.handoverNote")}</span>
            <Textarea value={handoverNote} onChange={(e) => setHandoverNote(e.target.value)} />
          </label>
        </div>
      </Dialog>

      <Dialog
        open={takeoverMd !== null}
        onOpenChange={(o) => {
          if (!o) setTakeoverMd(null);
        }}
        title={t("actions.takeoverTitle")}
        description={t("actions.takeoverDescription")}
        size="lg"
        closeLabel={t("common:close")}
        footer={
          <Button variant="primary" icon={copiedMd ? <Check className="size-4" /> : <Copy className="size-4" />} onClick={copyTakeover}>
            {copiedMd ? t("actions.copied") : t("actions.copy")}
          </Button>
        }
      >
        <pre className="max-h-96 overflow-auto rounded-md border border-border bg-surface p-3 font-mono text-meta whitespace-pre-wrap text-fg">
          {takeoverMd}
        </pre>
      </Dialog>
    </div>
  );
}
