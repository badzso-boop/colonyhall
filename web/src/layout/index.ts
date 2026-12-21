// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { lazy } from "react";

export { Shell } from "./Shell";
export { SectionTabs } from "./SectionTabs";
export const SplitPage = lazy(() => import("./split/SplitPage"));
export const PreferencesPage = lazy(() => import("./settings/SettingsPage"));
