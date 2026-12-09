// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/shared/api";

export type TestRun = Schemas["TestRun"];
export type TestRunStatus = Schemas["TestRunStatus"];
export type TestRunLevel = TestRun["level"];
export type TestRunSource = TestRun["source"];
export type TestRunInput = Schemas["TestRunInput"];
export type TestCase = Schemas["TestCase"];
export type TestCaseStatus = Schemas["TestCaseStatus"];
export type TestCaseKey = Schemas["TestCaseKey"];
export type TestCaseList = Schemas["TestCaseList"];
export type TestAttachment = Schemas["TestAttachment"];

export interface TestRunFilter {
  projectId?: string;
  planId?: string;
  workItemId?: string;
  hostId?: string;
  commit?: string;
  status?: TestRunStatus;
  limit?: number;
}

export const testRunKeys = {
  all: ["testruns"] as const,
  list: (filter: TestRunFilter) => ["testruns", "list", filter] as const,
  one: (runId: string) => ["testruns", "one", runId] as const,
  cases: (runId: string) => ["testruns", "cases", runId] as const,
};

export function useTestRuns(filter: TestRunFilter, enabled = true) {
  return useQuery({
    queryKey: testRunKeys.list(filter),
    enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/test-runs", {
          params: {
            query: {
              project_id: filter.projectId || undefined,
              plan_id: filter.planId || undefined,
              work_item_id: filter.workItemId || undefined,
              host_id: filter.hostId || undefined,
              commit: filter.commit || undefined,
              status: filter.status || undefined,
              limit: filter.limit ?? 50,
            },
          },
        }),
      ).test_runs,
  });
}

export function useTestRun(runId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: testRunKeys.one(runId ?? ""),
    enabled: Boolean(runId) && enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/test-runs/{testRunId}", {
          params: { path: { testRunId: runId! } },
        }),
      ),
  });
}

export function useTestCases(runId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: testRunKeys.cases(runId ?? ""),
    enabled: Boolean(runId) && enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/test-runs/{testRunId}/cases", {
          params: { path: { testRunId: runId! } },
        }),
      ),
  });
}

export function useRequestTestRun() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: TestRunInput) => unwrap(await api.POST("/test-runs/request", { body })),
    onSettled: () => void qc.invalidateQueries({ queryKey: testRunKeys.all }),
  });
}
