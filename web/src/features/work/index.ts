// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { lazy } from "react";

export {
  useAssignWorkItem,
  useCancelWorkItem,
  useCreateWorkItem,
  useDecideBreakdown,
  useGoPlan,
  useIntegrateWorkItem,
  useReviewWorkItem,
  useTestWorkItem,
  useWorkItem,
  useWorkItemEvents,
  useWorkItemRuns,
  useWorkItems,
  workKeys,
  type AgentRun,
  type BreakdownDecisionInput,
  type CreateWorkItemInput,
  type GoPlanInput,
  type PlanRun,
  type WorkCheckItem,
  type WorkFinding,
  type WorkItem,
  type WorkItemEvent,
  type WorkItemList,
  type WorkItemState,
  type WorkVerdictInput,
} from "./api";
export { registerWorkEvents } from "./events";
export { actorLabel, formatDurationMs, formatElapsed, groupByWave, resolveRefBlocks, reviewSummary, testSummary, workStateTone } from "./model";
export { BreakdownApprovalCard } from "./components/BreakdownApprovalCard";
export { WorkItemsTab } from "./components/WorkItemsTab";
export const WorkItemPage = lazy(() => import("./pages/WorkItemPage"));
