// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { MonitorPlay, RotateCw } from "lucide-react";
import { Button, toast } from "@/shared/ui";
import { usePreviews, useRestartPreview } from "../api";
import { lastPreviewFor, previewFor } from "../model";
import { usePreviewParam } from "../pane";

/** The button text, hidden on phones where the header only fits the icon. */
// The text only where the header (a container) has room: a thread pane or a
// split view column shows the icon, so the conversation's name stays visible.
function Label({ children }: { children: string }) {
  return <span className="hidden @xl:inline">{children}</span>;
}

/**
 * The conversation header's preview button (round 57). With a live
 * preview announced here it opens the split view; with a stopped one it
 * restarts it (the agent's machine runs the same compose file again) and
 * opens it; with none there is no button (issue 127 follow-up: asking the
 * agent for a first preview is in the composer's "+" menu).
 */
export function PreviewHeaderButton({ channelId, threadRootId }: { channelId: string; threadRootId?: string | null }) {
  const { t } = useTranslation("previews");
  const previews = usePreviews();
  const restart = useRestartPreview();
  const [openId, open] = usePreviewParam();
  const list = previews.data ?? [];
  const p = previewFor(list, channelId, threadRootId);
  if (p) {
    return (
      <Button size="sm" variant={openId === p.id ? "primary" : "secondary"} icon={<MonitorPlay className="size-4" />} aria-label={t("open")} onClick={() => open(p.id)}>
        <Label>{t("open")}</Label>
      </Button>
    );
  }
  const last = lastPreviewFor(list, channelId, threadRootId);
  if (last) {
    return (
      <Button
        size="sm"
        icon={<RotateCw className="size-4" />}
        title={t("restartHint", { name: last.name })}
        aria-label={t("restart")}
        loading={restart.isPending}
        onClick={() =>
          restart.mutate(last.id, {
            onSuccess: (np) => open(np.id),
            onError: () => toast(t("restartFailed"), { tone: "danger" }),
          })
        }
      >
        <Label>{t("restart")}</Label>
      </Button>
    );
  }
  return null;
}
