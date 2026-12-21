// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { Navigate, Route, Routes, useLocation } from "react-router";
import {
  AuditPage,
  RunsPage,
  SettingsPage,
  StatusPage,
  TokensPage,
  UsersPage,
} from "@/features/admin";
import { ActivityPage } from "@/features/activity";
import { AgentsPage } from "@/features/agents";
import { ConversationPage, DeletedChannelsPage, DraftsPage } from "@/features/conversation";
import { DecisionsPage } from "@/features/decisions";
import { DesignPage } from "@/features/design";
import { FocusMetricsPage, FocusPage } from "@/features/focus";
import { MyFilesPage } from "@/features/files";
import { HostsPage } from "@/features/hosts";
import { BreakGlassPage, InvitePage, LoginPage } from "@/features/identity";
import { LeasesPage } from "@/features/leases";
import { NotesPage } from "@/features/notes";
import { ProjectPage, ProjectsPage } from "@/features/projects";
import { RulesPage } from "@/features/rules";
import { SavedPage } from "@/features/saved";
import { SchedulesPage } from "@/features/schedules";
import { SearchPage } from "@/features/search";
import { SessionDetailPage, SessionsPage } from "@/features/sessions";
import { PlanTestsPage, ProjectTestsPage } from "@/features/testruns";
import { WorkItemPage } from "@/features/work";
import { WikiIndexPage, WikiTopicPage } from "@/features/wiki";
import { CalendarPage, TasksPage } from "@/features/planner";
import { WorkshopPage } from "@/features/workshop";
import { PreferencesPage, SectionTabs, Shell, SplitPage } from "@/layout";
import { Home } from "./Home";
import { RequireSession } from "./session";

/** An old address (issue 127 moved the page): keeps the query and the hash, so links in old messages still work. */
function MovedTo({ to }: { to: string }) {
  const { search, hash } = useLocation();
  return <Navigate to={`${to}${search}${hash}`} replace />;
}

// Route → the page a feature exports from its index.ts (lazy loaded).
// /login, /invite (round 51), /break-glass (round 51b) and /design are public; everything else needs a session.
export function AppRoutes() {
  return (
    <Routes>
      <Route path="login" element={<LoginPage />} />
      <Route path="invite" element={<InvitePage />} />
      <Route path="break-glass" element={<BreakGlassPage />} />
      <Route path="design" element={<DesignPage />} />
      <Route
        element={
          <RequireSession>
            <Shell />
          </RequireSession>
        }
      >
        <Route index element={<Home />} />
        <Route path="c/:channelId" element={<ConversationPage />} />
        <Route path="split" element={<SplitPage />} />
        <Route path="threads" element={<Navigate to="/activity?view=threads" replace />} />
        <Route path="drafts" element={<DraftsPage />} />
        <Route path="saved" element={<SavedPage />} />
        <Route path="activity" element={<ActivityPage />} />
        <Route element={<SectionTabs section="agents" />}>
          <Route path="agents" element={<AgentsPage />} />
          <Route path="hosts" element={<HostsPage />} />
          <Route path="hosts/:hostId" element={<HostsPage />} />
        </Route>
        <Route path="sessions" element={<Navigate to="/admin/audit/sessions" replace />} />
        <Route path="sessions/:sessionId" element={<SessionDetailPage />} />
        <Route path="focus" element={<FocusPage />} />
        <Route path="focus/metrics" element={<MovedTo to="/admin/audit/focus" />} />
        <Route path="focus/plans/:planId/tests" element={<PlanTestsPage />} />
        <Route path="focus/plans/:planId/work/:workItemId" element={<WorkItemPage />} />
        <Route path="focus/:planId/tests" element={<PlanTestsPage />} />
        <Route path="focus/:planId/work/:workItemId" element={<WorkItemPage />} />
        <Route path="focus/:planId" element={<FocusPage />} />
        <Route path="tasks" element={<TasksPage />} />
        <Route path="calendar" element={<CalendarPage />} />
        <Route path="notes" element={<NotesPage />} />
        <Route path="files" element={<MyFilesPage />} />
        <Route path="schedules" element={<SchedulesPage />} />
        <Route path="wiki" element={<WikiIndexPage />} />
        <Route path="wiki/:slug" element={<WikiTopicPage />} />
        <Route path="leases" element={<LeasesPage />} />
        <Route path="rules" element={<RulesPage />} />
        <Route path="decisions" element={<MovedTo to="/admin/audit/decisions" />} />
        <Route path="projects" element={<ProjectsPage />} />
        <Route path="projects/:projectId/tests" element={<ProjectTestsPage />} />
        <Route path="projects/:projectId" element={<ProjectPage />} />
        <Route path="search" element={<SearchPage />} />
        <Route path="workshop" element={<WorkshopPage />} />
        <Route element={<SectionTabs section="settings" />}>
          <Route path="settings" element={<PreferencesPage />} />
          <Route path="settings/workspace" element={<SettingsPage />} />
          <Route path="settings/tokens" element={<TokensPage />} />
        </Route>
        <Route path="admin/runs" element={<RunsPage />} />
        <Route path="admin/settings" element={<MovedTo to="/settings/workspace" />} />
        <Route path="admin/users" element={<UsersPage />} />
        <Route path="admin/tokens" element={<MovedTo to="/settings/tokens" />} />
        <Route element={<SectionTabs section="audit" />}>
          <Route path="admin/audit" element={<AuditPage />} />
          <Route path="admin/audit/decisions" element={<DecisionsPage />} />
          <Route path="admin/audit/sessions" element={<SessionsPage />} />
          <Route path="admin/audit/focus" element={<FocusMetricsPage />} />
          <Route path="admin/audit/channels" element={<DeletedChannelsPage />} />
        </Route>
        <Route path="admin/status" element={<StatusPage />} />
        <Route path="*" element={<Home />} />
      </Route>
    </Routes>
  );
}
