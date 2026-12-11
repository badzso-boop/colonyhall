// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ChevronDown, ChevronRight } from "lucide-react";
import { cn } from "@/shared/lib";
import { parseStructuredReply } from "../model";

/** Compact §19.10 reply card with collapsible Changes section when Focus is enabled. */
export function StructuredReplyCard({ body }: { body: string }) {
  const { t } = useTranslation("sessions");
  const parsed = parseStructuredReply(body);
  const [openChanges, setOpenChanges] = useState(false);

  if (!parsed) return null;

  return (
    <div className="my-1 rounded-md border border-border bg-surface p-2.5 text-ui">
      <p className="font-medium text-fg">
        <span className="mr-1.5 text-meta font-semibold tracking-wide text-fg-subtle uppercase">{t("replyCard.result")}:</span>
        {parsed.result}
      </p>
      {parsed.changes.length > 0 ? (
        <div className="mt-1.5">
          <button
            type="button"
            aria-expanded={openChanges}
            onClick={() => setOpenChanges((v) => !v)}
            className="inline-flex items-center gap-1 text-meta font-medium text-accent-text hover:underline"
          >
            {openChanges ? <ChevronDown aria-hidden className="size-3.5" /> : <ChevronRight aria-hidden className="size-3.5" />}
            {t("replyCard.changes", { count: parsed.changes.length })}
          </button>
          {openChanges ? (
            <ol className={cn("mt-1 list-decimal space-y-0.5 pl-5 text-ui text-fg-muted")}>
              {parsed.changes.map((c, idx) => (
                <li key={idx}>{c}</li>
              ))}
            </ol>
          ) : null}
        </div>
      ) : null}
      {parsed.open ? (
        <p className="mt-1.5 text-meta text-fg-muted">
          <span className="mr-1 font-semibold text-warning">{t("replyCard.open")}:</span>
          {parsed.open}
        </p>
      ) : null}
      {parsed.next ? (
        <p className="mt-1 text-meta text-fg-muted">
          <span className="mr-1 font-semibold text-fg-subtle">{t("replyCard.next")}:</span>
          {parsed.next}
        </p>
      ) : null}
    </div>
  );
}
