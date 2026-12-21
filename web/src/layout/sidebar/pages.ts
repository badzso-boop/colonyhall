// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import {
  Activity,
  BarChart3,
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
  ScrollText,
  BookOpen,
  Server,
  Settings,
  Trash2,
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

/**
 * The Workspace group (issue 127: fewer entries). Search is in the header,
 * Machines is a tab of Agents, Decisions and Sessions are tabs of the Audit,
 * the design system is not in the navigation (its /design page stays for
 * development).
 */
export const pages: PageEntry[] = [
  { id: "focus", route: "/focus", icon: Compass, feature: "focus", defaultHidden: true },
  // Round 56: the Workshop (owner and admins); issue 127: near the top, it is a large feature.
  { id: "workshop", route: "/workshop", icon: Hammer, adminOnly: true },
  { id: "agents", route: "/agents", icon: Bot },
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
  // Focus part 1 (docs/27): behind COLONY_FEATURE_FOCUS.
  { id: "projects", route: "/projects", icon: FolderGit2, feature: "focus" },
  { id: "leases", route: "/leases", icon: KeyRound },
  { id: "rules", route: "/rules", icon: ScrollText, adminOnly: true },
];

/** The "Adminisztráció" group (round 35, part 1; issue 127: settings and tokens moved to Settings). */
export const adminPages: PageEntry[] = [
  { id: "adminRuns", route: "/admin/runs", icon: Activity, adminOnly: true },
  {
    id: "adminUsers",
    route: "/admin/users",
    icon: Users,
    adminOnly: true,
    ownerOnly: true,
  },
  { id: "adminAudit", route: "/admin/audit", icon: FileClock, adminOnly: true },
  { id: "adminStatus", route: "/admin/status", icon: Gauge, adminOnly: true },
];

/** The pages merged under one entry, shown as tabs (issue 127). */
export type Section = "agents" | "settings" | "audit";

export type SectionTab = {
  route: string;
  icon: typeof ListChecks;
  /** The i18n key in the layout namespace. */
  label: string;
  /** Matches only this exact address (the section's own first page). */
  end?: boolean;
  adminOnly?: boolean;
  feature?: keyof Schemas["Features"];
};

export const sectionTabs: Record<Section, SectionTab[]> = {
  agents: [
    { route: "/agents", icon: Bot, label: "pages.agents", end: true },
    { route: "/hosts", icon: Server, label: "pages.hosts" },
  ],
  settings: [
    { route: "/settings", icon: Settings, label: "settings.tabs.mine", end: true },
    { route: "/settings/workspace", icon: Settings, label: "settings.tabs.workspace", adminOnly: true },
    { route: "/settings/tokens", icon: KeySquare, label: "pages.adminTokens", adminOnly: true },
  ],
  audit: [
    { route: "/admin/audit", icon: FileClock, label: "pages.adminAudit", end: true },
    { route: "/admin/audit/decisions", icon: Gavel, label: "pages.decisions" },
    { route: "/admin/audit/sessions", icon: Layers, label: "pages.sessions", feature: "focus" },
    { route: "/admin/audit/focus", icon: BarChart3, label: "pages.focusMetrics", feature: "focus" },
    { route: "/admin/audit/channels", icon: Trash2, label: "pages.deletedChannels", adminOnly: true },
  ],
};

/** The tabs of a section the viewer may open. */
export function sectionTabsFor(section: Section, role: string | undefined, features: Features = {}): SectionTab[] {
  const admin = role === "owner" || role === "admin";
  return sectionTabs[section].filter((tab) => (!tab.adminOnly || admin) && (!tab.feature || features[tab.feature] === true));
}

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
