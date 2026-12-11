// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { AlertTriangle, ArrowRightLeft } from "lucide-react";
import { Badge } from "@/shared/ui";
import { isSessionUntitled, STATUS_TONES, type Session } from "../model";

export function SessionStatusBadge({
  session,
  showUntitled = true,
}: {
  session: Pick<Session, "status" | "stale" | "name" | "handover_pending">;
  showUntitled?: boolean;
}) {
  const { t } = useTranslation("sessions");
  return (
    <span className="inline-flex flex-wrap items-center gap-1">
      <Badge tone={STATUS_TONES[session.status]}>{t(`statuses.${session.status}`)}</Badge>
      {session.stale ? (
        <Badge tone="warning">
          <AlertTriangle aria-hidden className="size-3" />
          {t("badges.stale")}
        </Badge>
      ) : null}
      {showUntitled && isSessionUntitled(session) ? <Badge tone="warning">{t("badges.untitled")}</Badge> : null}
      {session.handover_pending ? (
        <Badge tone="info">
          <ArrowRightLeft aria-hidden className="size-3" />
          {t("badges.handoverPending")}
        </Badge>
      ) : null}
    </span>
  );
}
