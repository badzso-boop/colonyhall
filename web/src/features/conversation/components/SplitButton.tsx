// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { Columns2 } from "lucide-react";
import { useWidth } from "@/shared/hooks";
import { splitToParam, usePanes } from "@/shared/panes";
import { IconButton } from "@/shared/ui";

/** Opens the conversation (with its open thread) in the split view, an empty column beside it. */
export function SplitButton({ channelId }: { channelId: string }) {
  const { t } = useTranslation("conversation");
  const navigate = useNavigate();
  const [panes] = usePanes();
  if (useWidth() === "narrow") return null;
  const cols = splitToParam({ cols: [{ channel: channelId, threads: panes.thread ? [panes.thread] : [] }, { channel: null, threads: [] }] });
  return (
    <IconButton
      label={t("split.open")}
      icon={<Columns2 className="size-4" />}
      onClick={() => void navigate(`/split?${new URLSearchParams({ cols }).toString()}`)}
    />
  );
}
