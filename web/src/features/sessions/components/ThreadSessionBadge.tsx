// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Layers } from "lucide-react";
import { Sheet } from "@/shared/ui";
import { useFocusEnabled, useThreadSessions } from "../api";
import { SessionDetailView } from "./SessionDetailView";
import { SessionStatusBadge } from "./SessionStatusBadge";

/** Thread-header badge showing the active session name and opening its detail sheet on click (§19.11). */
export function ThreadSessionBadge({ threadRootId }: { threadRootId: string }) {
  const { t } = useTranslation("sessions");
  const focusEnabled = useFocusEnabled();
  const sessions = useThreadSessions(threadRootId, focusEnabled);
  const [open, setOpen] = useState(false);

  const primary = sessions.data?.[0];
  if (!focusEnabled || !primary) return null;

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        title={t("openDetail")}
        className="inline-flex max-w-64 items-center gap-1.5 rounded-md border border-border bg-surface px-2 py-1 text-meta hover:border-border-strong"
      >
        <Layers aria-hidden className="size-3.5 shrink-0 text-fg-subtle" />
        <span className="truncate font-mono text-fg">{primary.name}</span>
        <SessionStatusBadge session={primary} showUntitled={false} />
      </button>
      <Sheet open={open} onOpenChange={setOpen} title={primary.name} closeLabel={t("common:close")}>
        <SessionDetailView sessionId={primary.id} />
      </Sheet>
    </>
  );
}
