// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  Check,
  ChevronLeft,
  ChevronRight,
  CircleCheck,
  ExternalLink,
  Undo2,
  X,
} from "lucide-react";
import { useActors } from "@/features/identity";
import { usePlanDocument, type Plan } from "@/features/plans";
import {
  Badge,
  Button,
  EmptyState,
  Markdown,
  Notice,
  Skeleton,
  Textarea,
  toast,
} from "@/shared/ui";
import {
  useDecideAcceptance,
  usePlanAcceptances,
  usePlanTestReports,
  useWorkItems,
  type AcceptancePoint,
} from "../api";
import { actorLabel, testerResults, type TesterResult } from "../model";

/** The repository's name from its URL (https://host/owner/name → owner/name). */
function repoName(url: string): string {
  return url.replace(/^[a-z]+:\/\/[^/]+\//i, "").replace(/\.git$/, "");
}

interface Mark {
  ok?: boolean;
  note: string;
}

/**
 * Focus "Átvétel" tab (docs/27 10.4, 12.3): the plan's E points with the tester's result; the human marks each
 * point OK or failed with a note, then accepts the plan or sends it back. On a phone one point per page.
 */
export function AcceptanceTab({
  plan,
  narrow = false,
}: {
  plan: Plan;
  narrow?: boolean;
}) {
  const { t } = useTranslation("work");
  const actors = useActors().data;
  const doc = usePlanDocument(plan.id);
  const work = useWorkItems(plan.id);
  const reports = usePlanTestReports(plan.id);
  const decisions = usePlanAcceptances(plan.id);
  const decide = useDecideAcceptance();
  const [marks, setMarks] = useState<Record<string, Mark>>({});
  const [note, setNote] = useState("");
  const [page, setPage] = useState(0);

  const points = useMemo(
    () =>
      (doc.data?.blocks ?? []).filter(
        (b) =>
          b.kind === "acceptance" && b.ref && !b.superseded_by && !b.deleted,
      ),
    [doc.data],
  );
  const results = useMemo(
    () => testerResults(reports.data ?? []),
    [reports.data],
  );

  if (doc.isPending || work.isPending)
    return <Skeleton className="h-40 w-full" />;

  const run = work.data?.run;
  // One final pull request per repository the plan changed (17/5); a run from before them has the one URL.
  const finals =
    run && run.final_prs.length > 0
      ? run.final_prs
      : run?.final_pr_url
        ? [{ url: run.final_pr_url, repo_url: "", number: 0 }]
        : [];
  const waiting = plan.state === "acceptance" && !run?.accepted_at;
  const failed = points.filter((p) => marks[p.ref!]?.ok === false).length;
  const canAccept = waiting && failed === 0;
  const canSendBack = waiting && (failed > 0 || note.trim() !== "");

  function mark(ref: string, patch: Partial<Mark>) {
    setMarks((m) => ({ ...m, [ref]: { note: "", ...m[ref], ...patch } }));
  }

  function submit(accept: boolean) {
    const body: AcceptancePoint[] = points
      .filter((p) => marks[p.ref!]?.ok !== undefined)
      .map((p) => {
        const m = marks[p.ref!]!;
        return { ref: p.ref!, ok: m.ok!, note: m.note.trim() || undefined };
      });
    decide.mutate(
      {
        planId: plan.id,
        body: { accept, note: note.trim() || undefined, points: body },
      },
      {
        onSuccess: () => {
          toast(
            t(accept ? "acceptance.acceptedToast" : "acceptance.sentBackToast"),
          );
          setMarks({});
          setNote("");
        },
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  const shown = narrow && waiting ? points.slice(page, page + 1) : points;

  return (
    <div className="flex flex-col gap-3">
      {plan.state === "closed" ? (
        <Notice tone="success" icon={<CircleCheck className="size-4" />}>
          <p className="text-meta">{t("acceptance.closed")}</p>
        </Notice>
      ) : plan.state === "acceptance" && run?.accepted_at ? (
        <Notice tone="info" icon={<CircleCheck className="size-4" />}>
          <p className="text-meta">{t("acceptance.waitingMerge")}</p>
        </Notice>
      ) : waiting ? (
        <p className="text-meta text-fg-muted">{t("acceptance.intro")}</p>
      ) : null}
      {finals.length > 0 ? (
        <ul className="flex flex-col gap-1">
          {finals.map((f) => {
            const label =
              finals.length > 1
                ? t("acceptance.finalPrIn", { repo: repoName(f.repo_url) })
                : t("acceptance.finalPr");
            if (!f.url)
              return (
                <li key={f.repo_url} className="text-meta text-fg-muted">
                  {label} · {t("acceptance.finalPrPending")}
                </li>
              );
            return (
              <li key={f.url} className="text-meta">
                <a
                  className="inline-flex items-center gap-1 text-accent hover:underline"
                  href={f.url}
                  target="_blank"
                  rel="noreferrer"
                >
                  <ExternalLink className="size-3.5" />
                  {label}
                </a>
                {"merged" in f && f.merged ? (
                  <span className="text-fg-muted">
                    {" "}
                    · {t("acceptance.finalPrMerged")}
                  </span>
                ) : null}
              </li>
            );
          })}
        </ul>
      ) : null}

      {waiting && points.length === 0 ? (
        <EmptyState
          title={t("acceptance.noPoints")}
          body={t("acceptance.noPointsBody")}
        />
      ) : null}

      {waiting ? (
        <ul className="flex flex-col gap-2">
          {shown.map((p) => (
            <PointCard
              key={p.ref}
              ref_={p.ref!}
              text={p.text}
              result={results.get(p.ref!.toUpperCase())}
              mark={marks[p.ref!]}
              onMark={(patch) => mark(p.ref!, patch)}
            />
          ))}
        </ul>
      ) : null}

      {narrow && waiting && points.length > 1 ? (
        <div className="flex items-center justify-between">
          <Button
            size="sm"
            variant="ghost"
            icon={<ChevronLeft className="size-4" />}
            disabled={page === 0}
            onClick={() => setPage(page - 1)}
          >
            {t("acceptance.prev")}
          </Button>
          <span className="text-meta text-fg-muted">
            {t("acceptance.page", { n: page + 1, total: points.length })}
          </span>
          <Button
            size="sm"
            variant="ghost"
            icon={<ChevronRight className="size-4" />}
            disabled={page >= points.length - 1}
            onClick={() => setPage(page + 1)}
          >
            {t("acceptance.next")}
          </Button>
        </div>
      ) : null}

      {waiting ? (
        <div className="flex flex-col gap-2 border-t border-border pt-3">
          <label className="text-meta text-fg-muted" htmlFor="acceptance-note">
            {t("acceptance.noteLabel")}
          </label>
          <Textarea
            id="acceptance-note"
            rows={2}
            value={note}
            maxLength={4000}
            onChange={(e) => setNote(e.target.value)}
          />
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="primary"
              icon={<Check className="size-3.5" />}
              disabled={!canAccept}
              loading={decide.isPending}
              onClick={() => submit(true)}
            >
              {t("acceptance.accept")}
            </Button>
            <Button
              size="sm"
              variant="danger"
              icon={<Undo2 className="size-3.5" />}
              disabled={!canSendBack}
              loading={decide.isPending}
              onClick={() => submit(false)}
            >
              {t("acceptance.sendBack", { count: failed })}
            </Button>
          </div>
        </div>
      ) : null}

      {decisions.data && decisions.data.length > 0 ? (
        <section className="flex flex-col gap-1.5">
          <h3 className="text-meta font-semibold text-fg-muted">
            {t("acceptance.history")}
          </h3>
          <ul className="flex flex-col gap-1.5">
            {decisions.data.map((d) => (
              <li
                key={d.id}
                className="rounded-md border border-border p-2 text-meta"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <Badge tone={d.accept ? "success" : "warning"}>
                    {t(
                      d.accept
                        ? "acceptance.decisionAccepted"
                        : "acceptance.decisionSentBack",
                    )}
                  </Badge>
                  <span className="text-fg-muted">
                    {actorLabel(actors, d.decided_by)} ·{" "}
                    {new Date(d.created_at).toLocaleString()}
                  </span>
                </div>
                {d.points
                  .filter((p) => !p.ok)
                  .map((p) => (
                    <p key={p.ref} className="mt-1">
                      <span className="font-mono">{p.ref}</span>:{" "}
                      {p.note ?? "—"}
                    </p>
                  ))}
                {d.note ? <p className="mt-1 text-fg-muted">{d.note}</p> : null}
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  );
}

function PointCard({
  ref_,
  text,
  result,
  mark,
  onMark,
}: {
  ref_: string;
  text: string;
  result?: TesterResult;
  mark?: Mark;
  onMark: (patch: Partial<Mark>) => void;
}) {
  const { t } = useTranslation("work");
  return (
    <li
      className="flex flex-col gap-2 rounded-md border border-border p-2.5"
      data-testid={`acceptance-point-${ref_}`}
    >
      <div className="flex flex-wrap items-start gap-2">
        <Badge mono>{ref_}</Badge>
        {/* The point is Markdown in the plan (### title, - **steps:** …): rendered, not shown raw. */}
        <Markdown
          text={text}
          inChat
          className="min-w-0 flex-1 text-body"
          copyLabel={t("acceptance.copy")}
          copiedLabel={t("acceptance.copied")}
        />
      </div>
      <p className="text-meta text-fg-muted">
        {result ? (
          <Badge tone={result.ok ? "success" : "danger"}>
            {t(result.ok ? "acceptance.testerOk" : "acceptance.testerFailed", {
              env: result.environment || "—",
            })}
          </Badge>
        ) : (
          <Badge tone="neutral">{t("acceptance.testerNone")}</Badge>
        )}
        {result && !result.ok && result.actual ? (
          <span className="ml-2">{result.actual}</span>
        ) : null}
      </p>
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          variant={mark?.ok === true ? "primary" : "secondary"}
          icon={<Check className="size-3.5" />}
          onClick={() => onMark({ ok: true })}
        >
          {t("acceptance.ok")}
        </Button>
        <Button
          size="sm"
          variant={mark?.ok === false ? "danger" : "secondary"}
          icon={<X className="size-3.5" />}
          onClick={() => onMark({ ok: false })}
        >
          {t("acceptance.problem")}
        </Button>
      </div>
      {mark?.ok === false ? (
        <Textarea
          aria-label={t("acceptance.pointNote", { ref: ref_ })}
          rows={2}
          maxLength={2000}
          placeholder={t("acceptance.pointNotePlaceholder")}
          value={mark.note}
          onChange={(e) => onMark({ note: e.target.value })}
        />
      ) : null}
    </li>
  );
}
