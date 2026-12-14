// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { planKeys } from "@/features/plans";
import { api, unwrap, type Schemas } from "@/shared/api";

export type WorkItem = Schemas["FocusWorkItem"];
export type WorkItemState = Schemas["FocusWorkItemState"];
export type WorkItemList = Schemas["FocusWorkItemList"];
export type WorkItemEvent = Schemas["FocusWorkItemEvent"];
export type PlanRun = Schemas["FocusPlanRun"];
export type WorkFinding = Schemas["FocusWorkFinding"];
export type WorkCheckItem = Schemas["FocusWorkCheckItem"];
export type GoPlanInput = Schemas["FocusGoRequest"];
export type BreakdownDecisionInput = Schemas["FocusBreakdownDecision"];
export type CreateWorkItemInput = Schemas["FocusCreateWorkItem"];
export type WorkVerdictInput = Schemas["FocusWorkVerdict"];
export type AgentRun = Schemas["Run"];
export type BudgetOverview = Schemas["FocusBudgetOverview"];
export type AccountBudget = Schemas["FocusAccountBudget"];
export type BudgetOverride = Schemas["FocusBudgetOverride"];
export type CreateBudgetOverrideInput = Schemas["FocusCreateBudgetOverride"];
export type BudgetSettingsUpdateInput = Schemas["FocusBudgetSettingsUpdate"];
export type TestReport = Schemas["FocusTestReport"];
export type Acceptance = Schemas["FocusAcceptance"];
export type AcceptancePoint = Schemas["FocusAcceptancePoint"];
export type AcceptanceInput = Schemas["FocusAcceptanceInput"];

export const workKeys = {
  all: ["work"] as const,
  list: (planId: string) => ["work", "list", planId] as const,
  item: (id: string) => ["work", "item", id] as const,
  events: (id: string) => ["work", "events", id] as const,
  runs: (threadRootId: string) => ["work", "runs", threadRootId] as const,
  budget: (planId?: string) => ["work", "budget", planId ?? ""] as const,
  testReports: (planId: string) => ["work", "test-reports", planId] as const,
  acceptances: (planId: string) => ["work", "acceptances", planId] as const,
  apiCollection: (planId: string) => ["work", "api", planId] as const,
  apiRequest: (planId: string, path: string) =>
    ["work", "api", planId, "request", path] as const,
  cliScenario: (planId: string, path: string) =>
    ["work", "api", planId, "scenario", path] as const,
};

export function useWorkItems(planId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: workKeys.list(planId ?? ""),
    enabled: Boolean(planId) && enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/work", {
          params: { query: { plan_id: planId! } },
        }),
      ),
  });
}

export function useWorkItem(workItemId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: workKeys.item(workItemId ?? ""),
    enabled: Boolean(workItemId) && enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/work/{workItemId}", {
          params: { path: { workItemId: workItemId! } },
        }),
      ),
  });
}

export function useWorkItemEvents(
  workItemId: string | undefined,
  enabled = true,
) {
  return useQuery({
    queryKey: workKeys.events(workItemId ?? ""),
    enabled: Boolean(workItemId) && enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/work/{workItemId}/events", {
          params: { path: { workItemId: workItemId! } },
        }),
      ).events,
  });
}

export function useWorkItemRuns(
  threadRootId: string | undefined,
  enabled = true,
) {
  return useQuery({
    queryKey: workKeys.runs(threadRootId ?? ""),
    enabled: Boolean(threadRootId) && enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/runs", {
          params: { query: { thread_root_id: threadRootId!, limit: 50 } },
        }),
      ).runs,
  });
}

function invalidateWorkAndPlans(qc: ReturnType<typeof useQueryClient>) {
  void qc.invalidateQueries({ queryKey: workKeys.all });
  void qc.invalidateQueries({ queryKey: planKeys.all });
  void qc.invalidateQueries({ queryKey: ["focus", "attention"] });
}

export function useGoPlan() {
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
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useDecideBreakdown() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      planId,
      body,
    }: {
      planId: string;
      body: BreakdownDecisionInput;
    }) =>
      unwrap(
        await api.POST("/plans/{planId}/breakdown/decision", {
          params: { path: { planId } },
          body,
        }),
      ),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useCreateWorkItem() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreateWorkItemInput) =>
      unwrap(await api.POST("/work", { body })),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useAssignWorkItem() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      workItemId,
      workerId,
    }: {
      workItemId: string;
      workerId: string;
    }) =>
      unwrap(
        await api.POST("/work/{workItemId}/assign", {
          params: { path: { workItemId } },
          body: { worker_id: workerId },
        }),
      ),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useReviewWorkItem() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      workItemId,
      body,
    }: {
      workItemId: string;
      body: WorkVerdictInput;
    }) =>
      unwrap(
        await api.POST("/work/{workItemId}/review", {
          params: { path: { workItemId } },
          body,
        }),
      ),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useTestWorkItem() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      workItemId,
      body,
    }: {
      workItemId: string;
      body: WorkVerdictInput;
    }) =>
      unwrap(
        await api.POST("/work/{workItemId}/test", {
          params: { path: { workItemId } },
          body,
        }),
      ),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useIntegrateWorkItem() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      workItemId,
      prUrl,
    }: {
      workItemId: string;
      prUrl?: string;
    }) =>
      unwrap(
        await api.POST("/work/{workItemId}/integrated", {
          params: { path: { workItemId } },
          body: prUrl ? { pr_url: prUrl } : {},
        }),
      ),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useCancelWorkItem() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      workItemId,
      reason,
    }: {
      workItemId: string;
      reason?: string;
    }) =>
      unwrap(
        await api.POST("/work/{workItemId}/cancel", {
          params: { path: { workItemId } },
          body: reason ? { reason } : {},
        }),
      ),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useFocusBudget(planId?: string, enabled = true) {
  return useQuery({
    queryKey: workKeys.budget(planId),
    enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/focus/budget", {
          params: { query: planId ? { plan_id: planId } : {} },
        }),
      ),
  });
}

export function useUpdateBudgetSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: BudgetSettingsUpdateInput) =>
      unwrap(await api.PATCH("/focus/budget/settings", { body })),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useCreateBudgetOverride() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreateBudgetOverrideInput) =>
      unwrap(await api.POST("/focus/budget/overrides", { body })),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export function useSetAgentBudgetAccount() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      agentId,
      accountKey,
    }: {
      agentId: string;
      accountKey: string;
    }) =>
      unwrap(
        await api.PUT("/focus/budget/agents/{agentId}", {
          params: { path: { agentId } },
          body: { account_key: accountKey },
        }),
      ),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

/** A plan's test reports, oldest first: its items' and the plan branch's (docs/27 10.1). */
export function usePlanTestReports(planId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: workKeys.testReports(planId ?? ""),
    enabled: Boolean(planId) && enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/test-reports", {
          params: { path: { planId: planId! } },
        }),
      ).items,
  });
}

/** A plan's acceptance decisions, oldest first (docs/27 10.4). */
export function usePlanAcceptances(planId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: workKeys.acceptances(planId ?? ""),
    enabled: Boolean(planId) && enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/acceptances", {
          params: { path: { planId: planId! } },
        }),
      ).items,
  });
}

/** Accept a plan, or send it back with the failed E points (docs/27 10.4). */
export function useDecideAcceptance() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({
      planId,
      body,
    }: {
      planId: string;
      body: AcceptanceInput;
    }) =>
      unwrap(
        await api.POST("/plans/{planId}/acceptances", {
          params: { path: { planId } },
          body,
        }),
      ),
    onSettled: () => invalidateWorkAndPlans(qc),
  });
}

export type ApiCollection = Schemas["FocusApiCollection"];
export type ApiEnvironment = Schemas["FocusApiEnvironment"];
export type ApiPair = Schemas["FocusApiPair"];
export type ApiRequest = Schemas["FocusApiRequest"];
export type ApiRequestEdit = Schemas["FocusApiRequestEdit"];
export type ApiRequestNew = Schemas["FocusApiRequestNew"];
export type CliScenario = Schemas["FocusCliScenario"];
export type PreviewSendRequest = Schemas["PreviewSendRequest"];
export type PreviewSendResponse = Schemas["PreviewSendResponse"];

/** The plan's Bruno collection and CLI scenarios (docs/27 10.2), read by the server from the plan's branch. */
export function usePlanApiCollection(
  planId: string | undefined,
  enabled = true,
) {
  return useQuery({
    queryKey: workKeys.apiCollection(planId ?? ""),
    enabled: Boolean(planId) && enabled,
    retry: false,
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/api/collection", {
          params: { path: { planId: planId! } },
        }),
      ),
  });
}

export function usePlanApiRequest(planId: string, path: string | undefined) {
  return useQuery({
    queryKey: workKeys.apiRequest(planId, path ?? ""),
    enabled: Boolean(path),
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/api/request", {
          params: { path: { planId }, query: { path: path! } },
        }),
      ),
  });
}

export function usePlanCliScenario(planId: string, path: string | undefined) {
  return useQuery({
    queryKey: workKeys.cliScenario(planId, path ?? ""),
    enabled: Boolean(path),
    queryFn: async () =>
      unwrap(
        await api.GET("/plans/{planId}/api/scenario", {
          params: { path: { planId }, query: { path: path! } },
        }),
      ),
  });
}

/** Commit a request's edit (17/8): the server's own branch and a pull request to the plan branch. */
export function useSaveApiRequest(planId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: ApiRequestEdit) =>
      unwrap(
        await api.PUT("/plans/{planId}/api/request", {
          params: { path: { planId } },
          body,
        }),
      ),
    onSettled: () =>
      void qc.invalidateQueries({ queryKey: workKeys.apiCollection(planId) }),
  });
}

/** Add a request to the collection: committed the same way as an edit. */
export function useCreateApiRequest(planId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: ApiRequestNew) =>
      unwrap(
        await api.POST("/plans/{planId}/api/request", {
          params: { path: { planId } },
          body,
        }),
      ),
    onSettled: () =>
      void qc.invalidateQueries({ queryKey: workKeys.apiCollection(planId) }),
  });
}

/** Remove a request from the collection: committed the same way as an edit. */
export function useDeleteApiRequest(planId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ path, sha }: { path: string; sha: string }) =>
      unwrap(
        await api.DELETE("/plans/{planId}/api/request", {
          params: { path: { planId }, query: { path, sha } },
        }),
      ),
    onSettled: () =>
      void qc.invalidateQueries({ queryKey: workKeys.apiCollection(planId) }),
  });
}

/** Send one request to a running preview through the server (the answer is shown as text). */
export function useSendToPreview() {
  return useMutation({
    mutationFn: async ({
      previewId,
      body,
    }: {
      previewId: string;
      body: PreviewSendRequest;
    }) =>
      unwrap(
        await api.POST("/previews/{previewId}/send", {
          params: { path: { previewId } },
          body,
        }),
      ),
  });
}
