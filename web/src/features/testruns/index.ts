// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { lazy } from "react";

export {
  testRunKeys,
  useRequestTestRun,
  useTestCases,
  useTestRun,
  useTestRuns,
  type TestAttachment,
  type TestCase,
  type TestCaseKey,
  type TestCaseList,
  type TestCaseStatus,
  type TestRun,
  type TestRunFilter,
  type TestRunInput,
  type TestRunLevel,
  type TestRunSource,
  type TestRunStatus,
} from "./api";
export { registerTestRunEvents } from "./events";
export { TestRunsView, type TestRunsViewProps } from "./components/TestRunsView";
export const PlanTestsPage = lazy(() => import("./pages/PlanTestsPage"));
export const ProjectTestsPage = lazy(() => import("./pages/ProjectTestsPage"));
