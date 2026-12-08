// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/shared/api";
import { useVersion } from "@/features/identity";

export const sessionKeys = {
  all: ["sessions"] as const,
  list: (params: SessionListParams) => ["sessions", "list", params] as const,
  thread: (threadId: string) => ["sessions", "thread", threadId] as const,
  detail: (sessionId: string) => ["sessions", "detail", sessionId] as const,
};

export type SessionListParams = {
  status?: Schemas["Session"]["status"];
  agent_id?: string;
  q?: string;
  include_closed?: boolean;
  limit?: number;
};

/** Returns true when COLONY_FEATURE_FOCUS is enabled on the server (/api/v1/version features.focus). */
export function useFocusEnabled(): boolean {
  const version = useVersion();
  const data = version.data as { features?: { focus?: boolean } } | undefined;
  return data?.features?.focus === true;
}

export function useSessionsList(params: SessionListParams, enabled = true) {
  return useQuery({
    queryKey: sessionKeys.list(params),
    enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/sessions", {
          params: {
            query: {
              status: params.status || undefined,
              agent_id: params.agent_id || undefined,
              q: params.q || undefined,
              include_closed: params.include_closed || undefined,
              limit: params.limit,
            },
          },
        }),
      ).sessions,
  });
}

export function useThreadSessions(threadId: string, enabled = true) {
  return useQuery({
    queryKey: sessionKeys.thread(threadId),
    enabled: enabled && Boolean(threadId),
    queryFn: async () =>
      unwrap(
        await api.GET("/threads/{threadId}/sessions", {
          params: { path: { threadId } },
        }),
      ).sessions,
  });
}

export function useSessionDetail(sessionId: string, enabled = true) {
  return useQuery({
    queryKey: sessionKeys.detail(sessionId),
    enabled: enabled && Boolean(sessionId),
    queryFn: async () =>
      unwrap(
        await api.GET("/sessions/{sessionId}", {
          params: { path: { sessionId } },
        }),
      ),
  });
}

export function useRenameSession() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ sessionId, name }: { sessionId: string; name: string }) =>
      unwrap(
        await api.PATCH("/sessions/{sessionId}/name", {
          params: { path: { sessionId } },
          body: { name },
        }),
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: sessionKeys.all }),
  });
}

export function usePauseSession() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ sessionId, pause }: { sessionId: string; pause: boolean }) =>
      unwrap(
        await api.POST("/sessions/{sessionId}/pause", {
          params: { path: { sessionId } },
          body: { pause },
        }),
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: sessionKeys.all }),
  });
}

export function useHandoverSession() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ sessionId, toAgentId, note }: { sessionId: string; toAgentId: string; note?: string }) =>
      unwrap(
        await api.POST("/sessions/{sessionId}/handover", {
          params: { path: { sessionId } },
          body: { to_agent_id: toAgentId, note: note || undefined },
        }),
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: sessionKeys.all }),
  });
}

export function useTakeoverSession() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ sessionId }: { sessionId: string }) =>
      unwrap(
        await api.POST("/sessions/{sessionId}/takeover", {
          params: { path: { sessionId } },
        }),
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: sessionKeys.all }),
  });
}

export function usePromoteLogEntry() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ sessionId, entryId, approve }: { sessionId: string; entryId: string; approve: boolean }) =>
      unwrap(
        await api.POST("/sessions/{sessionId}/log/{entryId}/promote", {
          params: { path: { sessionId, entryId } },
          body: { approve },
        }),
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: sessionKeys.all }),
  });
}
