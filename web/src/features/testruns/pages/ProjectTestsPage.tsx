// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router";
import { ArrowLeft, Compass, FlaskConical } from "lucide-react";
import { useFeature } from "@/features/identity";
import { useProject, useProjects } from "@/features/projects";
import { EmptyState, PageHeader, Skeleton } from "@/shared/ui";
import { TestRunsView } from "../components/TestRunsView";
import { isUuid, resolveProjectId } from "../model";

/** Standalone live test view for a project: /projects/:projectId/tests (name or UUID). */
export default function ProjectTestsPage() {
  const { projectId: param = "" } = useParams<{ projectId: string }>();
  const { t } = useTranslation("testruns");
  const focusOn = useFeature("focus");

  const needsLookup = focusOn && Boolean(param) && !isUuid(param);
  const projects = useProjects(false, needsLookup);
  const resolvedId = isUuid(param) ? param : resolveProjectId(param, projects.data);
  const project = useProject(resolvedId ?? "", focusOn && Boolean(resolvedId));

  if (!focusOn) {
    return <EmptyState icon={<Compass className="size-8" />} title={t("projectTestsTitle")} body={t("disabled")} />;
  }

  if ((needsLookup && projects.isPending) || (resolvedId && project.isPending)) {
    return (
      <div className="p-4">
        <Skeleton className="h-40 w-full" />
      </div>
    );
  }

  const p = project.data;
  if (!p) {
    return (
      <div className="flex flex-col gap-3 p-4">
        <Link to="/projects" className="flex items-center gap-1 text-ui text-fg-muted hover:text-fg">
          <ArrowLeft aria-hidden className="size-4" />
          {t("backToProject")}
        </Link>
        <EmptyState icon={<FlaskConical className="size-8" />} title={t("notFound")} />
      </div>
    );
  }

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        icon={<FlaskConical className="size-5" />}
        title={`${p.name} · ${t("projectTestsTitle")}`}
        actions={
          <Link to={`/projects/${p.id}`} className="flex items-center gap-1 text-ui text-fg-muted hover:text-fg">
            <ArrowLeft aria-hidden className="size-4" />
            {t("backToProject")}
          </Link>
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-5xl p-4">
          <TestRunsView
            projectId={p.id}
            defaultRef={p.repos[0]?.default_branch}
            channelId={p.channel_id ?? undefined}
          />
        </div>
      </div>
    </div>
  );
}
