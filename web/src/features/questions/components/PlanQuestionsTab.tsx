// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { localeOf } from "@/shared/i18n";
import { messageTime } from "@/shared/lib";
import { useNow } from "@/shared/hooks";
import { Badge, Button, EmptyState, Skeleton, Textarea, toast } from "@/shared/ui";
import { useFlagQuestion, usePlanQuestions } from "../api";
import { flaggable, inDigest, type Question } from "../model";

export interface PlanQuestionsTabProps {
  planId: string;
  /** Open with the daily digest's rows only (from the "Needs your attention" card). */
  digestFirst?: boolean;
}

/**
 * The plan's Questions tab (docs/27 12.3): who asked, who answered (the
 * orchestrator from the plan or a human), the cited blocks; and the daily
 * digest's "wrong" button (7.4/8).
 */
export function PlanQuestionsTab({ planId, digestFirst = false }: PlanQuestionsTabProps) {
  const { t } = useTranslation("questions");
  const now = useNow();
  const { data, isLoading, isError } = usePlanQuestions(planId);
  const [digestOnly, setDigestOnly] = useState(digestFirst);

  if (isLoading) return <Skeleton className="h-24 w-full" />;
  if (isError) return <p className="text-meta text-danger">{t("planTab.loadError")}</p>;
  const all = data ?? [];
  const digest = all.filter((q) => inDigest(q, now.getTime()));
  const shown = digestOnly ? digest : all;

  return (
    <div className="flex flex-col gap-2">
      <div className="flex gap-1" role="group">
        <Button size="sm" variant={digestOnly ? "ghost" : "secondary"} aria-pressed={!digestOnly} onClick={() => setDigestOnly(false)}>
          {t("planTab.all")}
        </Button>
        <Button size="sm" variant={digestOnly ? "secondary" : "ghost"} aria-pressed={digestOnly} onClick={() => setDigestOnly(true)}>
          {t("planTab.digestOnly", { count: digest.length })}
        </Button>
      </div>
      {shown.length === 0 ? (
        <EmptyState title={t("planTab.empty")} />
      ) : (
        <ul className="flex flex-col gap-2">
          {shown.map((q) => (
            <li key={q.id}>
              <PlanQuestionRow question={q} now={now} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function PlanQuestionRow({ question: q, now }: { question: Question; now: Date }) {
  const { t, i18n } = useTranslation("questions");
  const locale = localeOf(i18n.language);
  const flag = useFlagQuestion();
  const [marking, setMarking] = useState(false);
  const [note, setNote] = useState("");

  function submit() {
    flag.mutate(
      { id: q.id, note: note.trim() },
      {
        onSuccess: () => {
          setMarking(false);
          toast(t("planTab.wrongToast"));
        },
      },
    );
  }

  return (
    <article className="flex flex-col gap-1 rounded-md border border-border bg-surface px-3 py-2 text-ui" aria-label={q.formatted_number}>
      <div className="flex flex-wrap items-center gap-1.5 text-meta">
        <span className="font-medium">{q.formatted_number}</span>
        <Badge tone={q.state === "escalated" ? "warning" : q.state === "answered" ? "success" : "neutral"}>
          {t(`state.${q.state}`)}
        </Badge>
        {q.state === "answered" ? <Badge tone={q.from_plan ? "info" : "neutral"}>{q.from_plan ? t("planTab.fromPlan") : t("planTab.byHuman")}</Badge> : null}
        {q.routed ? <span className="text-fg-subtle">{t("planTab.routed")}</span> : null}
        <span className="text-fg-subtle">{t("planTab.askedBy", { who: `@${q.asked_by_handle}` })}</span>
      </div>
      <p className="whitespace-pre-wrap text-fg">{q.text}</p>
      {q.escalation_note ? <p className="text-meta text-fg-muted">{t("planTab.escalationNote", { note: q.escalation_note })}</p> : null}
      {q.state === "merged" ? <p className="text-meta text-fg-muted">{t("planTab.mergedInto")}</p> : null}
      {q.answer ? (
        <div className="flex flex-col gap-0.5 border-l-2 border-border pl-2">
          <span className="text-meta text-fg-subtle">
            {t("answeredBy", {
              who: q.answered_by_handle ? `@${q.answered_by_handle}` : "?",
              when: q.answered_at ? messageTime(q.answered_at, now, locale) : "",
            })}
          </span>
          <p className="whitespace-pre-wrap">{q.answer}</p>
          {(q.refs ?? []).map((r, i) => (
            <blockquote key={i} className="text-meta text-fg-muted">
              §{r.number ?? r.block}: “{r.quote}”
            </blockquote>
          ))}
        </div>
      ) : null}
      {q.flagged_at ? (
        <p className="text-meta text-danger">
          {t("planTab.flagged", { who: q.flagged_by_handle ? `@${q.flagged_by_handle}` : "?" })}
          {q.flag_note ? ` · ${t("planTab.flagNote", { note: q.flag_note })}` : ""}
        </p>
      ) : null}
      {flaggable(q) && !marking ? (
        <div>
          <Button size="sm" variant="ghost" onClick={() => setMarking(true)}>
            {t("planTab.wrong")}
          </Button>
        </div>
      ) : null}
      {marking ? (
        <div className="flex flex-col gap-1">
          <Textarea aria-label={t("planTab.wrongNote")} placeholder={t("planTab.wrongNote")} value={note} maxLength={2000} onChange={(e) => setNote(e.target.value)} />
          <div className="flex gap-1">
            <Button size="sm" variant="danger" disabled={flag.isPending} onClick={submit}>
              {t("planTab.wrongConfirm")}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setMarking(false)}>
              {t("planTab.cancel")}
            </Button>
          </div>
        </div>
      ) : null}
    </article>
  );
}
