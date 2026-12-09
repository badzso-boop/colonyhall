// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import {
  Activity,
  Bot,
  CalendarDays,
  Clock,
  Compass,
  FileClock,
  FolderGit2,
  Gauge,
  Gavel,
  Hammer,
  KeyRound,
  KeySquare,
  Layers,
  ListChecks,
  NotebookPen,
  Palette,
  ScrollText,
  BookOpen,
  Search,
  Server,
  Settings,
  Users,
} from "lucide-react";
import type { Schemas } from "@/shared/api";
import type { WindowKind } from "@/shared/windows";

/** The workspace pages of the sidebar and the command palette (round 32, part 2). */
export type PageEntry = {
  id: string;
  route: string;
  icon: typeof ListChecks;
  window?: WindowKind;
  adminOnly?: boolean;
  ownerOnly?: boolean;
  /** Shown only while this server feature is on (GET /version features). */
  feature?: keyof Schemas["Features"];
  /** Opt-in per user (off by default unless explicitly enabled). */
  defaultHidden?: boolean;
};

/** The server features that are on; a missing one counts as off. */
export type Features = Partial<Schemas["Features"]>;

export const pages: PageEntry[] = [
  { id: "focus", route: "/focus", icon: Compass, feature: "focus", defaultHidden: true },
  { id: "search", route: "/search", icon: Search },
  { id: "agents", route: "/agents", icon: Bot },
  { id: "sessions", route: "/sessions", icon: Layers, feature: "focus" },
  { id: "tasks", route: "/tasks", icon: ListChecks, window: "tasks" },
  {
    id: "calendar",
    route: "/calendar",
    icon: CalendarDays,
    window: "calendar",
  },
  { id: "notes", route: "/notes", icon: NotebookPen, window: "notes" },
  { id: "schedules", route: "/schedules", icon: Clock },
  { id: "wiki", route: "/wiki", icon: BookOpen },
  { id: "decisions", route: "/decisions", icon: Gavel },
  // Focus part 1 (docs/27): behind COLONY_FEATURE_FOCUS.
  { id: "projects", route: "/projects", icon: FolderGit2, feature: "focus" },
  { id: "leases", route: "/leases", icon: KeyRound },
  { id: "rules", route: "/rules", icon: ScrollText, adminOnly: true },
  // Round 38: a person sees the machines they own (the server filters).
  { id: "hosts", route: "/hosts", icon: Server },
  // Round 56: the Workshop (owner and admins).
  { id: "workshop", route: "/workshop", icon: Hammer, adminOnly: true },
  { id: "design", route: "/design", icon: Palette },
];

/** The "Adminisztráció" group (round 35, part 1). */
export const adminPages: PageEntry[] = [
  { id: "adminRuns", route: "/admin/runs", icon: Activity, adminOnly: true },
  {
    id: "adminSettings",
    route: "/admin/settings",
    icon: Settings,
    adminOnly: true,
  },
  {
    id: "adminUsers",
    route: "/admin/users",
    icon: Users,
    adminOnly: true,
    ownerOnly: true,
  },
  {
    id: "adminTokens",
    route: "/admin/tokens",
    icon: KeySquare,
    adminOnly: true,
  },
  { id: "adminAudit", route: "/admin/audit", icon: FileClock, adminOnly: true },
  { id: "adminStatus", route: "/admin/status", icon: Gauge, adminOnly: true },
];

/** Whether an entry's server feature (if any) is on. */
export function featureOn(p: PageEntry, features: Features): boolean {
  return !p.feature || features[p.feature] === true;
}

/** The pages a role may open: the workspace group and the administration group (empty for members). */
export function pagesFor(role: string | undefined, features: Features = {}): { workspace: PageEntry[]; admin: PageEntry[] } {
  const admin = role === "owner" || role === "admin";
  return {
    workspace: pages.filter((p) => (!p.adminOnly || admin) && featureOn(p, features)),
    admin: admin ? adminPages.filter((p) => !p.ownerOnly || role === "owner") : [],
  };
}

/** The entries left after the viewer switched some off on the settings page. */
export function visiblePages(entries: PageEntry[], hidden: string[], focusEnabled = false): PageEntry[] {
  return entries.filter((p) => (p.defaultHidden ? focusEnabled : !hidden.includes(p.id)));
}
