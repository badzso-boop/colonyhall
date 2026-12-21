// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { Clock, MessageSquare } from "lucide-react";
import { localeOf } from "@/shared/i18n";
import { cn, fullTime, messageTime } from "@/shared/lib";
import { useNow } from "@/shared/hooks";
import { Badge, Button, Input, toast } from "@/shared/ui";
import { useAnswerQuestion } from "../api";
import { countdown, type Question } from "../model";

/**
 * One question (round 34, part 3; simplified in issue 127): the time and where it
 * was asked on one short line, the question, then the choices one under the
 * other, so three or more options read as a list, and a free-text answer.
 * The question number, the avatar and the escalation state are left out: they
 * do not help to answer. An overdue question gets a small red clock only. The
 * question text is the agent's: shown as text, never interpreted.
 */
export function QuestionCard({ question, highlight, onNavigate, onAnswered }: { question: Question; highlight?: boolean; onNavigate?: () => void; onAnswered?: (q: Question) => void }) {
  const { t, i18n } = useTranslation("questions");
  const locale = localeOf(i18n.language);
  const now = useNow(1000);
  const answer = useAnswerQuestion();
  const [text, setText] = useState("");
  const waiting = question.state === "open" || question.state === "escalated";
  const left = waiting ? countdown(question.deadline, now) : null;

  const send = async (value: string) => {
    const v = value.trim();
    if (!v) return;
    try {
      const q = await answer.mutateAsync({ id: question.id, answer: v });
      setText("");
      onAnswered?.(q);
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), { tone: "danger" });
    }
  };

  return (
    <article
      data-question={question.formatted_number}
      aria-label={question.formatted_number}
      className={cn("flex flex-col gap-2.5 rounded-lg border bg-surface-raised p-3", highlight ? "border-accent" : "border-border")}
    >
      <header className="flex min-w-0 items-center gap-2 text-meta text-fg-subtle">
        <time dateTime={question.created_at} title={fullTime(question.created_at, locale)}>
          {messageTime(question.created_at, now, locale)}
        </time>
        <span aria-hidden>·</span>
        <Link
          to={`/c/${question.channel_id}?thread=${question.thread_root_id}`}
          onClick={onNavigate}
          className="inline-flex min-w-0 items-center gap-1 truncate text-accent-text hover:underline"
        >
          <MessageSquare aria-hidden className="size-3.5 shrink-0" />
          <span className="truncate">@{question.asked_by_handle} · #{question.channel_name}</span>
        </Link>
        {left?.overdue ? (
          <span className="ml-auto text-danger" title={`${t("overdue")}${question.deadline ? ` (${fullTime(question.deadline, locale)})` : ""}`}>
            <Clock aria-label={t("overdue")} className="size-3.5" />
          </span>
        ) : null}
        {question.state === "answered" ? <Badge tone="success" className="ml-auto">{t("state.answered")}</Badge> : null}
        {question.state === "expired" ? <Badge className="ml-auto">{t("state.expired")}</Badge> : null}
        {question.state === "withdrawn" ? <Badge className="ml-auto">{t("state.withdrawn")}</Badge> : null}
        {question.state === "merged" ? <Badge className="ml-auto">{t("state.merged")}</Badge> : null}
      </header>
      <p className="text-body font-medium whitespace-pre-wrap">{question.text}</p>
      {waiting ? (
        <>
          {question.options.length ? (
            <ul className="flex flex-col gap-1.5" role="group" aria-label={t("options")}>
              {question.options.map((o) => (
                <li key={o}>
                  <button
                    type="button"
                    disabled={answer.isPending}
                    onClick={() => void send(o)}
                    className={cn(
                      "flex w-full items-start gap-2 rounded-md border px-3 py-2 text-left text-ui hover:border-border-strong hover:bg-surface-sunken disabled:opacity-50",
                      o === question.default_option ? "border-accent/60" : "border-border",
                    )}
                  >
                    <span className="flex-1 whitespace-pre-wrap">{o}</span>
                    {o === question.default_option ? <Badge>{t("defaultBadge")}</Badge> : null}
                  </button>
                </li>
              ))}
            </ul>
          ) : null}
          <form
            className="flex gap-1.5"
            onSubmit={(e) => {
              e.preventDefault();
              void send(text);
            }}
          >
            <Input value={text} onChange={(e) => setText(e.target.value)} placeholder={t("freeText")} aria-label={t("freeTextLabel", { q: question.formatted_number })} />
            <Button type="submit" size="sm" loading={answer.isPending} disabled={!text.trim()}>
              {t("send")}
            </Button>
          </form>
        </>
      ) : question.answer ? (
        <p className="rounded-md bg-surface-sunken px-2.5 py-1.5 text-ui">
          <span className="text-fg-muted">
            {t("answeredBy", { who: question.answered_by_handle ? `@${question.answered_by_handle}` : "?", when: question.answered_at ? messageTime(question.answered_at, now, locale) : "" })}
          </span>{" "}
          <span className="whitespace-pre-wrap">{question.answer}</span>
        </p>
      ) : null}
    </article>
  );
}
