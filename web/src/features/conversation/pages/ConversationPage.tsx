// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate, useParams } from "react-router";
import { toast } from "@/shared/ui";
import { useChannels } from "../api";
import { ConversationView } from "../components/ConversationView";
import { SplitButton } from "../components/SplitButton";
import type { Channel } from "../model";

export default function ConversationPage() {
  const { channelId = "" } = useParams();
  const channels = useChannels();
  useLeftChannelToast(channelId, channels.data?.find((c) => c.id === channelId));
  return <ConversationView channelId={channelId} headerExtra={<SplitButton channelId={channelId} />} />;
}

/**
 * The viewer was removed from the open channel (it disappears from their
 * list, or an admin stops being a member): a toast, and out to the start page.
 */
function useLeftChannelToast(channelId: string, channel: Channel | undefined) {
  const { t } = useTranslation("conversation");
  const navigate = useNavigate();
  const wasMember = useRef<{ id: string; member: boolean } | null>(null);
  useEffect(() => {
    const prev = wasMember.current?.id === channelId ? wasMember.current : null;
    wasMember.current = channel ? { id: channelId, member: channel.is_member } : prev;
    if (!prev?.member || channel?.is_member) return;
    if (channel?.kind === "dm") return;
    wasMember.current = null;
    toast(t("channel.removedYou"));
    navigate("/");
  }, [channelId, channel, navigate, t]);
}
