// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { api, onResync, onUntypedEvent, unwrap, type Schemas } from "@/shared/api";

export type Schedule = Schemas["Schedule"];
export type ScheduleRun = Schemas["ScheduleRun"];
export type Automation = Schemas["Automation"];
export type AutomationRequest = Schemas["AutomationRequest"];
export type Connector = Schemas["Connector"];

export const scheduleKeys = {
  list: ["schedules"] as const,
  runsRoot: ["schedules", "runs"] as const,
  runs: (id: string, limit: number) => ["schedules", "runs", id, limit] as const,
  preview: (body: Schemas["SchedulePreviewRequest"]) => ["schedules", "preview", body] as const,
};

export const automationKeys = {
  list: ["automations"] as const,
  runsRoot: ["automations", "runs"] as const,
  runs: (id: string, limit: number) => ["automations", "runs", id, limit] as const,
  connectors: ["schedules", "connectors"] as const,
};

export function useSchedules() {
  return useQuery({ queryKey: scheduleKeys.list, queryFn: async () => unwrap(await api.GET("/schedules")).schedules });
}

export function useScheduleRuns(id: string | null, limit = 10) {
  return useQuery({
    queryKey: scheduleKeys.runs(id ?? "", limit),
    enabled: Boolean(id),
    queryFn: async () => unwrap(await api.GET("/schedules/{scheduleId}/runs", { params: { path: { scheduleId: id! }, query: { limit } } })).runs,
  });
}

/** The server's next runs for the builder's current choice; null body = nothing to ask yet. */
export function useSchedulePreview(body: Schemas["SchedulePreviewRequest"] | null) {
  return useQuery({
    queryKey: scheduleKeys.preview(body ?? {}),
    enabled: body !== null,
    queryFn: async () => unwrap(await api.POST("/schedules/preview", { body: body! })),
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: 30_000,
  });
}

export function useCreateSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: Schemas["CreateScheduleRequest"]) => unwrap(await api.POST("/schedules", { body })),
    onSettled: () => void qc.invalidateQueries({ queryKey: scheduleKeys.list, exact: true }),
  });
}

export function useUpdateSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: Schemas["UpdateScheduleRequest"] }) =>
      unwrap(await api.PATCH("/schedules/{scheduleId}", { params: { path: { scheduleId: id } }, body })),
    onSettled: () => void qc.invalidateQueries({ queryKey: scheduleKeys.list, exact: true }),
  });
}

export function usePauseSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => unwrap(await api.POST("/schedules/{scheduleId}/pause", { params: { path: { scheduleId: id } } })),
    onSettled: () => void qc.invalidateQueries({ queryKey: scheduleKeys.list, exact: true }),
  });
}

export function useResumeSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => unwrap(await api.POST("/schedules/{scheduleId}/resume", { params: { path: { scheduleId: id } } })),
    onSettled: () => void qc.invalidateQueries({ queryKey: scheduleKeys.list, exact: true }),
  });
}

export function useRunScheduleNow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => unwrap(await api.POST("/schedules/{scheduleId}/run-now", { params: { path: { scheduleId: id } } })),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: scheduleKeys.list, exact: true });
      void qc.invalidateQueries({ queryKey: scheduleKeys.runsRoot });
    },
  });
}

export function useCancelSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      unwrap(await api.DELETE("/schedules/{scheduleId}", { params: { path: { scheduleId: id } } }));
    },
    onSettled: () => void qc.invalidateQueries({ queryKey: scheduleKeys.list, exact: true }),
  });
}

export function useAutomations() {
  return useQuery({ queryKey: automationKeys.list, queryFn: async () => unwrap(await api.GET("/automations")).automations });
}

export function useAutomationRuns(id: string | null, limit = 10) {
  return useQuery({
    queryKey: automationKeys.runs(id ?? "", limit),
    enabled: Boolean(id),
    queryFn: async () => unwrap(await api.GET("/automations/{automationId}/runs", { params: { path: { automationId: id! }, query: { limit } } })).runs,
  });
}

export function useAvailableConnectors(enabled: boolean) {
  return useQuery({
    queryKey: automationKeys.connectors,
    enabled,
    queryFn: async () => unwrap(await api.GET("/workshop/connectors")).connectors,
  });
}

export function useCreateAutomation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: AutomationRequest) => unwrap(await api.POST("/automations", { body })),
    onSettled: () => void qc.invalidateQueries({ queryKey: automationKeys.list, exact: true }),
  });
}

export function useUpdateAutomation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: AutomationRequest }) =>
      unwrap(await api.PATCH("/automations/{automationId}", { params: { path: { automationId: id } }, body })),
    onSettled: () => void qc.invalidateQueries({ queryKey: automationKeys.list, exact: true }),
  });
}

export function usePauseAutomation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => unwrap(await api.POST("/automations/{automationId}/pause", { params: { path: { automationId: id } } })),
    onSettled: () => void qc.invalidateQueries({ queryKey: automationKeys.list, exact: true }),
  });
}

export function useResumeAutomation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => unwrap(await api.POST("/automations/{automationId}/resume", { params: { path: { automationId: id } } })),
    onSettled: () => void qc.invalidateQueries({ queryKey: automationKeys.list, exact: true }),
  });
}

export function useRunAutomationNow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => unwrap(await api.POST("/automations/{automationId}/run-now", { params: { path: { automationId: id } } })),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: automationKeys.list, exact: true });
      void qc.invalidateQueries({ queryKey: automationKeys.runsRoot });
    },
  });
}

export function useDeleteAutomation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      unwrap(await api.DELETE("/automations/{automationId}", { params: { path: { automationId: id } } }));
    },
    onSettled: () => void qc.invalidateQueries({ queryKey: automationKeys.list, exact: true }),
  });
}

export function useRotateAutomationWebhook() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => unwrap(await api.POST("/automations/{automationId}/webhook", { params: { path: { automationId: id } } })),
    onSettled: () => void qc.invalidateQueries({ queryKey: automationKeys.list, exact: true }),
  });
}

export function registerScheduleEvents(qc: QueryClient): () => void {
  const refetchSchedules = () => {
    void qc.invalidateQueries({ queryKey: scheduleKeys.list, exact: true });
    void qc.invalidateQueries({ queryKey: scheduleKeys.runsRoot });
  };
  const refetchAutomations = () => {
    void qc.invalidateQueries({ queryKey: automationKeys.list, exact: true });
    void qc.invalidateQueries({ queryKey: automationKeys.runsRoot });
  };
  const offs = [
    ...["schedule.created", "schedule.updated", "schedule.paused", "schedule.resumed", "schedule.run_now", "schedule.canceled", "schedule.fired"].map((t) =>
      onUntypedEvent(t, refetchSchedules),
    ),
    ...[
      "automation.created",
      "automation.updated",
      "automation.paused",
      "automation.resumed",
      "automation.deleted",
      "automation.run_now",
      "automation.webhook_created",
    ].map((t) => onUntypedEvent(t, refetchAutomations)),
    onResync(() => {
      refetchSchedules();
      refetchAutomations();
    }),
  ];
  return () => offs.forEach((off) => off());
}
