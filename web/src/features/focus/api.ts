// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/shared/api";

export type AttentionItem = Schemas["FocusAttentionItem"];
export type MetricsOverview = Schemas["FocusMetricsOverview"];
export type PlanMetric = Schemas["FocusPlanMetric"];
export type ABBaseline = Schemas["FocusABBaseline"];
export type CreateABBaselineInput = Schemas["FocusCreateABBaseline"];

export const focusKeys = {
  all: ["focus"] as const,
  attention: ["focus", "attention"] as const,
  metricsRoot: ["focus", "metrics"] as const,
  metrics: (planId?: string) => ["focus", "metrics", planId ?? "all"] as const,
};

export function useFocusAttention(enabled = true) {
  return useQuery({
    queryKey: focusKeys.attention,
    enabled,
    queryFn: async () => unwrap(await api.GET("/focus/attention")).items,
  });
}

export function useFocusMetrics(planId?: string, enabled = true) {
  return useQuery({
    queryKey: focusKeys.metrics(planId),
    enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/focus/metrics", {
          params: { query: planId ? { plan_id: planId } : {} },
        }),
      ),
  });
}

export function useCreateABBaseline() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreateABBaselineInput) =>
      unwrap(await api.POST("/focus/ab-baselines", { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: focusKeys.metricsRoot });
    },
  });
}

export function useDecideDeployApproval() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      deployId,
      approve,
    }: {
      deployId: string;
      approve: boolean;
    }) =>
      approve
        ? unwrap(
            await api.POST("/deploys/{deployId}/approve", {
              params: { path: { deployId } },
              body: {},
            }),
          )
        : unwrap(
            await api.POST("/deploys/{deployId}/reject", {
              params: { path: { deployId } },
              body: {},
            }),
          ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: focusKeys.attention });
      void qc.invalidateQueries({ queryKey: ["projects", "deploys"] });
    },
  });
}
