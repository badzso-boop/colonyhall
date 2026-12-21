// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/shared/api";

export type Plan = Schemas["FocusPlan"];
export type PlanState = Plan["state"];
export type PlanDetail = Schemas["FocusPlanDetail"];
export type PlanRevision = Schemas["FocusPlanRevision"];
export type PlanProblem = Schemas["FocusPlanProblem"];
export type PlanBlock = Schemas["FocusPlanBlock"];
export type PlanChange = Schemas["FocusPlanChange"];
export type PlanDocument = Schemas["FocusPlanDocument"];
export type PlanDeleteRequest = Schemas["FocusPlanDeleteRequest"];
export type CreatePlanInput = Schemas["FocusCreatePlanRequest"];
export type GoPlanInput = Schemas["FocusGoRequest"];

export const planKeys = {
  all: ["plans"] as const,
  list: (state?: PlanState) => ["plans", "list", state ?? "all"] as const,
  detail: (id: string) => ["plans", "detail", id] as const,
  document: (id: string, since?: number | null) =>
    ["plans", "document", id, since ?? 0] as const,
  revisions: (id: string) => ["plans", "revisions", id] as const,
  revision: (id: string, rev: number) =>
    ["plans", "revision", id, rev] as const,
  deleteRequests: (id: string) => ["plans", "delete-requests", id] as const,
};

export function usePlans(state?: PlanState, enabled = true) {
  return useQuery({
    queryKey: planKeys.list(state),
    enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/plans", {
          params: { query: state ? { state } : undefined },
        }),
      ).plans,
  });
}

export function usePlanDetail(planId: string | undefined) {
  return useQuery({
    queryKey: planKeys.detail(planId ?? ""),
    enabled: Boolean(planId),
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}", {
          params: { path: { planId: planId! } },
        }),
      ),
  });
}

export function usePlanDocument(
  planId: string | undefined,
  since?: number | null,
  enabled = true,
) {
  return useQuery({
    queryKey: planKeys.document(planId ?? "", since),
    enabled: Boolean(planId) && enabled,
    retry: false,
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/document", {
          params: {
            path: { planId: planId! },
            query: since && since > 0 ? { since } : undefined,
          },
        }),
      ),
  });
}

export function usePlanRevisions(planId: string | undefined) {
  return useQuery({
    queryKey: planKeys.revisions(planId ?? ""),
    enabled: Boolean(planId),
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/revisions", {
          params: { path: { planId: planId! } },
        }),
      ).revisions,
  });
}

export function usePlanRevision(
  planId: string | undefined,
  rev: number | null,
) {
  return useQuery({
    queryKey: planKeys.revision(planId ?? "", rev ?? 0),
    enabled: Boolean(planId) && rev !== null && rev > 0,
    staleTime: Infinity,
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/revisions/{revision}", {
          params: { path: { planId: planId!, revision: rev! } },
        }),
      ),
  });
}

export function useDeleteRequests(planId: string | undefined) {
  return useQuery({
    queryKey: planKeys.deleteRequests(planId ?? ""),
    enabled: Boolean(planId),
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/delete-requests", {
          params: { path: { planId: planId! } },
        }),
      ).delete_requests,
  });
}

export function useCreatePlan() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreatePlanInput) =>
      unwrap(await api.POST("/plans", { body })),
    onSettled: () => void qc.invalidateQueries({ queryKey: planKeys.all }),
  });
}

export type PlanTransitionAction =
  "ready" | "pause" | "resume" | "cancel" | "draft";

export function usePlanTransition() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      planId,
      action,
    }: {
      planId: string;
      action: PlanTransitionAction;
    }) => {
      const path = { params: { path: { planId } } };
      switch (action) {
        case "ready":
          return unwrap(await api.POST("/plans/{planId}/ready", path));
        case "pause":
          return unwrap(await api.POST("/plans/{planId}/pause", path));
        case "resume":
          return unwrap(await api.POST("/plans/{planId}/resume", path));
        case "cancel":
          return unwrap(await api.POST("/plans/{planId}/cancel", path));
        case "draft":
          return unwrap(await api.POST("/plans/{planId}/draft", path));
      }
    },
    onSettled: () => void qc.invalidateQueries({ queryKey: planKeys.all }),
  });
}

export function useStartPlanWork() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      planId,
      body,
    }: {
      planId: string;
      body: GoPlanInput;
    }) =>
      unwrap(
        await api.POST("/plans/{planId}/go", {
          params: { path: { planId } },
          body,
        }),
      ),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: planKeys.all });
      void qc.invalidateQueries({ queryKey: ["work"] });
      void qc.invalidateQueries({ queryKey: ["focus", "attention"] });
    },
  });
}

export function useDecideDeleteRequest() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      planId,
      deleteRequestId,
      decision,
    }: {
      planId: string;
      deleteRequestId: string;
      decision: "approve" | "reject";
    }) =>
      unwrap(
        await api.POST(
          "/plans/{planId}/delete-requests/{deleteRequestId}/decision",
          {
            params: { path: { planId, deleteRequestId } },
            body: { decision },
          },
        ),
      ),
    onSettled: (_data, _err, vars) => {
      void qc.invalidateQueries({
        queryKey: planKeys.deleteRequests(vars.planId),
      });
      void qc.invalidateQueries({ queryKey: planKeys.detail(vars.planId) });
      void qc.invalidateQueries({ queryKey: planKeys.all });
    },
  });
}

/**
 * The team and settings a plan was started with (GET /plans/{id}/run); null
 * before "Mehet". The "Mehet" dialog offers the previous plan's team.
 */
export function usePlanRun(planId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: ["plans", "run", planId ?? ""],
    enabled: Boolean(planId) && enabled,
    retry: false,
    queryFn: async () => {
      const res = await api.GET("/plans/{planId}/run", {
        params: { path: { planId: planId! } },
      });
      if (res.response.status === 404) return null;
      return unwrap(res);
    },
  });
}

export function usePlanBudget(planId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: ["work", "budget", planId ?? ""],
    enabled: Boolean(planId) && enabled,
    retry: false,
    queryFn: async () =>
      unwrap(
        await api.GET("/focus/budget", {
          params: { query: { plan_id: planId } },
        }),
      ),
  });
}
