// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { lazy } from "react";

export {
  focusKeys,
  useFocusAttention,
  useFocusMetrics,
  type AttentionItem,
  type MetricsOverview,
} from "./api";
export { registerFocusEvents } from "./events";
export const FocusPage = lazy(() => import("./pages/FocusPage"));
export const FocusMetricsPage = lazy(() => import("./pages/FocusMetricsPage"));
