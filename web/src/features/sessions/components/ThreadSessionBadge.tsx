// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Layers } from "lucide-react";
import { Sheet } from "@/shared/ui";
import { useFocusEnabled, useThreadSessions } from "../api";
import { SessionDetailView } from "./SessionDetailView";
import { STATUS_TONES } from "../model";

const DOT: Record<string, string> = {
  neutral: "bg-fg-subtle",
  info: "bg-info",
  warning: "bg-warning",
  danger: "bg-danger",
  success: "bg-success",
};

/**
 * Thread-header button for the active session (19.11): an icon with a status
 * dot (and a warning dot when the state was not refreshed). The name and the
 * state are in its tooltip and in the detail sheet it opens. Issue 127
 * follow-up: the name and two text badges no longer crowd the header.
 */
export function ThreadSessionBadge({ threadRootId }: { threadRootId: string }) {
  const { t } = useTranslation("sessions");
  const focusEnabled = useFocusEnabled();
  const sessions = useThreadSessions(threadRootId, focusEnabled);
  const [open, setOpen] = useState(false);

  const primary = sessions.data?.[0];
  if (!focusEnabled || !primary) return null;
  const status = t(`statuses.${primary.status}`);
  const label = [primary.name, status, primary.stale ? t("badges.stale") : null].filter(Boolean).join(" · ");

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        title={label}
        aria-label={label}
        className="relative grid size-8 place-items-center rounded-md text-fg-muted hover:bg-surface-sunken hover:text-fg"
      >
        <Layers aria-hidden className="size-4" />
        <span aria-hidden className={`absolute right-1 bottom-1 size-2 rounded-full ring-2 ring-surface ${DOT[STATUS_TONES[primary.status]] ?? DOT.neutral}`} />
        {primary.stale ? <span aria-hidden className="absolute top-1 right-1 size-2 rounded-full bg-warning ring-2 ring-surface" /> : null}
      </button>
      <Sheet open={open} onOpenChange={setOpen} title={primary.name} closeLabel={t("common:close")}>
        <SessionDetailView sessionId={primary.id} />
      </Sheet>
    </>
  );
}
