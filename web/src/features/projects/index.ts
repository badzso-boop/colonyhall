// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { lazy } from "react";

export { useLocations, useProject, useProjects, type Project } from "./api";
export { registerProjectEvents } from "./events";
export const ProjectsPage = lazy(() => import("./pages/ProjectsPage"));
export const ProjectPage = lazy(() => import("./pages/ProjectPage"));
