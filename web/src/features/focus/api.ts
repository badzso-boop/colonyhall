// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useQuery } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/shared/api";

export type AttentionItem = Schemas["FocusAttentionItem"];

export const focusKeys = {
  all: ["focus"] as const,
  attention: ["focus", "attention"] as const,
};

export function useFocusAttention(enabled = true) {
  return useQuery({
    queryKey: focusKeys.attention,
    enabled,
    queryFn: async () => unwrap(await api.GET("/focus/attention")).items,
  });
}
