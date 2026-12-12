// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  AlertTriangle,
  BookOpen,
  GitCompare,
  MessageSquareQuote,
} from "lucide-react";
import { cn } from "@/shared/lib";
import {
  Badge,
  Button,
  EmptyState,
  Markdown,
  Notice,
  Select,
  Skeleton,
} from "@/shared/ui";
import {
  useDeleteRequests,
  usePlanDocument,
  usePlanRevisions,
  type PlanBlock,
  type PlanDetail,
} from "../api";
import {
  changeKindByBlock,
  chaptersOf,
  filterChangedBlocks,
  invalidTailRevision,
} from "../model";
import { DeleteRequestCard } from "./DeleteRequestCard";

export interface PlanDocumentViewProps {
  detail: PlanDetail;
  onQuote: (block: PlanBlock) => void;
  chapterJump?: boolean;
}

/** Rendered Plan tab: §N.M blocks, Quote button, What-changed filter, invalid banner, pending delete cards. */
export function PlanDocumentView({
  detail,
  onQuote,
  chapterJump = false,
}: PlanDocumentViewProps) {
  const { t } = useTranslation("plans");
  const plan = detail.plan;
  const validRev = detail.valid_revision?.revision ?? 0;
  const revisions = usePlanRevisions(plan.id);
  const deleteReqs = useDeleteRequests(plan.id);

  const [compareSince, setCompareSince] = useState<number>(0);
  const [changedOnly, setChangedOnly] = useState(false);

  const validRevisions = useMemo(
    () =>
      (revisions.data ?? []).filter((r) => r.valid && r.revision < validRev),
    [revisions.data, validRev],
  );
  const defaultBaseline = validRevisions[0]?.revision ?? 0;
  const effectiveSince = compareSince > 0 ? compareSince : defaultBaseline;

  const doc = usePlanDocument(
    plan.id,
    effectiveSince > 0 ? effectiveSince : undefined,
    validRev > 0,
  );
  const invalidTail = invalidTailRevision(detail);
  const pendingDeletes = useMemo(
    () => (deleteReqs.data ?? []).filter((d) => d.state === "pending"),
    [deleteReqs.data],
  );

  const changesMap = useMemo(
    () => changeKindByBlock(doc.data?.changes),
    [doc.data?.changes],
  );
  const allBlocks = useMemo(() => doc.data?.blocks ?? [], [doc.data?.blocks]);
  const chapters = useMemo(() => chaptersOf(allBlocks), [allBlocks]);
  const visibleBlocks = useMemo(() => {
    if (!changedOnly) return allBlocks;
    return filterChangedBlocks(allBlocks, new Set(changesMap.keys()));
  }, [allBlocks, changedOnly, changesMap]);

  function jumpToChapter(chapterNum: number) {
    const ch = chapters.find((c) => c.chapter === chapterNum);
    if (!ch) return;
    document
      .getElementById(`plan-block-${ch.id}`)
      ?.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  return (
    <div className="flex flex-col gap-3">
      {invalidTail ? (
        <Notice tone="danger" icon={<AlertTriangle className="size-4" />}>
          <p className="font-medium">
            {detail.valid_revision
              ? t("doc.invalidBanner.title", {
                  rev: invalidTail.revision,
                  valid: detail.valid_revision.revision,
                })
              : t("doc.invalidBanner.noValid", { rev: invalidTail.revision })}
          </p>
          {invalidTail.problems.length > 0 ? (
            <ul className="mt-1 list-disc space-y-0.5 pl-4 text-meta">
              {invalidTail.problems.map((p, idx) => (
                <li key={`${p.code}-${idx}`}>
                  {p.block ? (
                    <span className="font-mono">
                      {t("doc.invalidBanner.block", { block: p.block })}{" "}
                    </span>
                  ) : null}
                  {p.line ? (
                    <span>
                      ({t("doc.invalidBanner.line", { line: p.line })}){" "}
                    </span>
                  ) : null}
                  {p.text}
                </li>
              ))}
            </ul>
          ) : null}
        </Notice>
      ) : null}

      {pendingDeletes.map((req) => (
        <DeleteRequestCard key={req.id} planId={plan.id} request={req} />
      ))}

      {validRev === 0 ? (
        <EmptyState
          icon={<BookOpen className="size-8" />}
          title={t("doc.emptyTitle")}
          body={t("doc.emptyBody", {
            path: plan.file_path,
            branch: plan.plan_branch,
          })}
        />
      ) : doc.isPending ? (
        <Skeleton className="h-48 w-full" />
      ) : doc.data ? (
        <>
          <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface-sunken px-3 py-2 text-meta">
            <Badge tone="info">
              {t("doc.revisionBadge", { rev: doc.data.revision.revision })}
            </Badge>
            {validRevisions.length > 0 ? (
              <div className="flex flex-wrap items-center gap-1.5">
                <Button
                  size="sm"
                  variant={changedOnly ? "primary" : "ghost"}
                  icon={<GitCompare className="size-3.5" />}
                  onClick={() => setChangedOnly((v) => !v)}
                >
                  {changedOnly
                    ? t("doc.showingChanged", { count: changesMap.size })
                    : t("doc.whatChanged")}
                </Button>
                <label className="sr-only" htmlFor="plan-compare-select">
                  {t("doc.whatChangedSince")}
                </label>
                <Select
                  id="plan-compare-select"
                  className="h-7 w-auto text-meta"
                  value={String(effectiveSince)}
                  onChange={(e) => setCompareSince(Number(e.target.value))}
                >
                  {validRevisions.map((r, i) => (
                    <option key={r.revision} value={r.revision}>
                      {i === 0
                        ? t("doc.baselinePrev", { rev: r.revision })
                        : t("doc.revisionBadge", { rev: r.revision })}
                    </option>
                  ))}
                </Select>
              </div>
            ) : null}
            {chapterJump && chapters.length > 0 ? (
              <Select
                aria-label={t("doc.chapters")}
                className="ml-auto h-7 w-auto text-meta"
                defaultValue=""
                onChange={(e) => {
                  const n = Number(e.target.value);
                  if (n > 0) jumpToChapter(n);
                }}
              >
                <option value="">{t("doc.chapters")}</option>
                {chapters.map((c) => (
                  <option key={c.id} value={c.chapter}>
                    §{c.number} · {c.text.slice(0, 40)}
                  </option>
                ))}
              </Select>
            ) : null}
          </div>

          {doc.data.header ? (
            <div className="rounded-lg border border-border bg-surface p-3 text-ui">
              <Markdown
                text={doc.data.header}
                copyLabel={t("doc.copy")}
                copiedLabel={t("doc.copied")}
              />
            </div>
          ) : null}

          {changedOnly && changesMap.size === 0 ? (
            <p className="rounded-lg border border-border px-3 py-4 text-center text-ui text-fg-muted">
              {t("doc.noChanges")}
            </p>
          ) : (
            <div className="flex flex-col gap-2">
              {visibleBlocks.map((block) => {
                const ch = changesMap.get(block.id);
                const isChapter = block.kind === "chapter";
                return (
                  <article
                    key={block.id}
                    id={`plan-block-${block.id}`}
                    data-block-number={block.number}
                    className={cn(
                      "group relative rounded-lg border px-3 py-2 transition-colors",
                      isChapter
                        ? "mt-2 border-border-strong bg-surface-sunken"
                        : "border-border bg-surface",
                      ch ? "border-l-4 border-l-info bg-info-soft" : null,
                      block.deleted || block.superseded_by
                        ? "opacity-65"
                        : null,
                    )}
                  >
                    <div className="mb-1 flex flex-wrap items-center justify-between gap-1.5">
                      <div className="flex flex-wrap items-center gap-1.5 text-meta">
                        <span className="font-mono font-semibold text-fg-muted">
                          §{block.number}
                        </span>
                        {block.ref ? (
                          <Badge tone="info">{block.ref}</Badge>
                        ) : null}
                        {ch ? (
                          <Badge tone="info">{t(`doc.changes.${ch}`)}</Badge>
                        ) : null}
                        {block.superseded_by ? (
                          <Badge tone="warning">
                            {t("doc.superseded", { id: block.superseded_by })}
                          </Badge>
                        ) : null}
                        {block.deleted ? (
                          <Badge tone="danger">
                            {t("doc.deleted", { id: block.deleted })}
                          </Badge>
                        ) : null}
                      </div>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon={<MessageSquareQuote className="size-3.5" />}
                        onClick={() => onQuote(block)}
                        className="h-6 px-2 text-meta md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100"
                      >
                        {t("doc.quote")}
                      </Button>
                    </div>
                    <div
                      className={cn(
                        "text-ui",
                        block.deleted ? "line-through" : null,
                      )}
                    >
                      <Markdown
                        text={block.text}
                        copyLabel={t("doc.copy")}
                        copiedLabel={t("doc.copied")}
                      />
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </>
      ) : null}
    </div>
  );
}
