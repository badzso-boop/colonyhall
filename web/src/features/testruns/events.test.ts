// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { QueryClient } from "@tanstack/react-query";
import { dispatch } from "@/shared/api";
import { useToasts } from "@/shared/ui";
import { testRunKeys, type TestCaseList, type TestRun } from "./api";
import { registerTestRunEvents } from "./events";
import { useWatchRuns } from "./watch";

afterEach(() => {
  useWatchRuns.setState({ watched: {} });
  useToasts.setState({ items: [] });
});

test("registerTestRunEvents updates runs/cases live and notifies once for watched runs", () => {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const initialRun: TestRun = {
    id: "r1",
    project_id: "p1",
    source: "human",
    requested_by: "u1",
    level: "unit",
    command: "go test ./...",
    format: "go-json",
    status: "running",
    ref: "main",
    commit: "abc1234",
    url: "",
    total: 2,
    passed: 0,
    failed: 0,
    skipped: 0,
    flaky: 0,
    duration_ms: 0,
    created_at: "2026-12-09T10:00:00Z",
  };
  qc.setQueryData<TestRun[]>(testRunKeys.list({ projectId: "p1", limit: 50 }), [initialRun]);
  qc.setQueryData<TestRun>(testRunKeys.one("r1"), initialRun);
  qc.setQueryData<TestCaseList>(testRunKeys.cases("r1"), { cases: [], flaky: [] });

  useWatchRuns.getState().watch({ runId: "r1", label: "Unit · main" });

  const off = registerTestRunEvents(qc);
  try {
    dispatch({
      type: "event",
      event_type: "testrun.cases",
      data: {
        run_id: "r1",
        cases: [{ seq: 1, file: "a_test.go", name: "TestOne", status: "passed", duration_ms: 20 }],
      },
    });

    const updatedRun = qc.getQueryData<TestRun>(testRunKeys.one("r1"));
    expect(updatedRun?.passed).toBe(1);
    const updatedCases = qc.getQueryData<TestCaseList>(testRunKeys.cases("r1"));
    expect(updatedCases?.cases).toHaveLength(1);

    dispatch({
      type: "event",
      event_type: "testrun.finished",
      data: {
        run_id: "r1",
        source: "human",
        level: "unit",
        status: "passed",
        total: 1,
        passed: 1,
        failed: 0,
        skipped: 0,
        flaky: 0,
      },
    });

    expect(qc.getQueryData<TestRun>(testRunKeys.one("r1"))?.status).toBe("passed");
    expect(useWatchRuns.getState().watched["r1"]).toBeUndefined();
    expect(useToasts.getState().items.some((t) => t.text.includes("Unit · main"))).toBe(true);
  } finally {
    off();
  }
});
