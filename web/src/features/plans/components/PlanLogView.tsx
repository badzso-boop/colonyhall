// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Code2 } from "lucide-react";
import { useActors } from "@/features/identity";
import { localeOf } from "@/shared/i18n";
import { relativeTime } from "@/shared/lib";
import { Badge, Button, Skeleton } from "@/shared/ui";
import {
  useDeleteRequests,
  usePlanBudget,
  usePlanRevision,
  usePlanRevisions,
} from "../api";
import { DeleteRequestCard } from "./DeleteRequestCard";

/** Rendered Log tab: revision history + delete requests + budget overrides history. */
export function PlanLogView({ planId }: { planId: string }) {
  const { t, i18n } = useTranslation("plans");
  const locale = localeOf(i18n.language);
  const revisions = usePlanRevisions(planId);
  const deletes = useDeleteRequests(planId);
  const budget = usePlanBudget(planId);
  const actors = useActors();
  const [inspectRev, setInspectRev] = useState<number | null>(null);
  const rawRev = usePlanRevision(planId, inspectRev);

  if (revisions.isPending || deletes.isPending) {
    return <Skeleton className="h-40 w-full" />;
  }

  const revList = revisions.data ?? [];
  const delList = deletes.data ?? [];

  return (
    <div className="flex flex-col gap-5">
      <section>
        <h3 className="mb-2 text-meta font-semibold tracking-wide text-fg-subtle uppercase">
          {t("log.revisionsTitle")}
        </h3>
        {revList.length === 0 ? (
          <p className="text-ui text-fg-muted">{t("log.emptyRevisions")}</p>
        ) : (
          <ol className="flex flex-col gap-2">
            {revList.map((r) => {
              const author = actors.data?.get(r.submitted_by);
              const open = inspectRev === r.revision;
              return (
                <li
                  key={r.revision}
                  className="rounded-lg border border-border bg-surface p-2.5 text-ui"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono font-semibold">
                        {t("doc.revisionBadge", { rev: r.revision })}
                      </span>
                      <Badge tone={r.valid ? "success" : "danger"}>
                        {r.valid
                          ? t("log.valid")
                          : t("log.invalid", { count: r.problems.length })}
                      </Badge>
                      {r.commit_sha ? (
                        <span className="font-mono text-meta text-fg-subtle">
                          {t("log.commit", { sha: r.commit_sha.slice(0, 8) })}
                        </span>
                      ) : null}
                    </div>
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Code2 className="size-3.5" />}
                      onClick={() => setInspectRev(open ? null : r.revision)}
                    >
                      {open ? t("log.hideRaw") : t("log.viewRaw")}
                    </Button>
                  </div>
                  <p className="mt-1 text-meta text-fg-subtle">
                    @{author?.handle ?? r.submitted_by.slice(0, 8)} ·{" "}
                    {relativeTime(r.created_at, new Date(), locale)}
                  </p>
                  {r.problems.length > 0 ? (
                    <ul className="mt-1.5 list-disc space-y-0.5 pl-4 text-meta text-danger">
                      {r.problems.map((p, i) => (
                        <li key={`${p.code}-${i}`}>{p.text}</li>
                      ))}
                    </ul>
                  ) : null}
                  {open ? (
                    <div className="mt-2 max-h-64 overflow-auto rounded-md bg-surface-sunken p-2 font-mono text-meta whitespace-pre-wrap">
                      {rawRev.isPending
                        ? t("log.loadingRaw")
                        : (rawRev.data?.content ?? "")}
                    </div>
                  ) : null}
                </li>
              );
            })}
          </ol>
        )}
      </section>

      <section>
        <h3 className="mb-2 text-meta font-semibold tracking-wide text-fg-subtle uppercase">
          {t("log.deleteRequestsTitle")}
        </h3>
        {delList.length === 0 ? (
          <p className="text-ui text-fg-muted">{t("log.emptyDeletes")}</p>
        ) : (
          <div className="flex flex-col gap-2">
            {delList.map((req) => (
              <DeleteRequestCard key={req.id} planId={planId} request={req} />
            ))}
          </div>
        )}
      </section>

      <section>
        <h3 className="mb-2 text-meta font-semibold tracking-wide text-fg-subtle uppercase">
          {t("log.budgetOverridesTitle")}
        </h3>
        {(budget.data?.overrides?.length ?? 0) === 0 ? (
          <p className="text-ui text-fg-muted">{t("log.emptyOverrides")}</p>
        ) : (
          <ol className="flex flex-col gap-2">
            {(budget.data?.overrides ?? []).map((ov) => {
              const author = actors.data?.get(ov.created_by);
              return (
                <li
                  key={ov.id}
                  className="rounded-lg border border-border bg-surface p-2.5 text-ui"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge tone="info">
                      {t(`log.overrideKinds.${ov.kind}`)}
                    </Badge>
                    {ov.extra_pct > 0 ? (
                      <Badge tone="neutral">
                        {t("log.overrideExtra", { pct: ov.extra_pct })}
                      </Badge>
                    ) : null}
                    {ov.account_key ? (
                      <span className="font-mono text-meta text-fg-muted">
                        {ov.account_key}
                      </span>
                    ) : null}
                  </div>
                  <p className="mt-1 text-meta text-fg-subtle">
                    @{author?.handle ?? ov.created_by.slice(0, 8)} ·{" "}
                    {relativeTime(ov.created_at, new Date(), locale)}
                  </p>
                  {ov.reason ? (
                    <p className="mt-1 text-ui text-fg">{ov.reason}</p>
                  ) : null}
                </li>
              );
            })}
          </ol>
        )}
      </section>
    </div>
  );
}
