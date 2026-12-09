// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { lazy } from "react";

export { focusKeys, useFocusAttention, type AttentionItem } from "./api";
export { registerFocusEvents } from "./events";
export const FocusPage = lazy(() => import("./pages/FocusPage"));
