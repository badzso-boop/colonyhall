// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams, useSearchParams } from "react-router";
import { Archive, ArrowLeft, FolderGit2, Pencil } from "lucide-react";
import { useSession } from "@/features/identity";
import { TestRunsView } from "@/features/testruns";
import { ApiError } from "@/shared/api";
import {
  Badge,
  Button,
  EmptyState,
  Notice,
  PageHeader,
  Skeleton,
  Tab,
  TabList,
  TabPanel,
  Tabs,
} from "@/shared/ui";
import {
  useArchiveProject,
  useProject,
  useUpdateProject,
  type CreateProject,
  type UpdateProject,
} from "../api";
import { EnvironmentsTab } from "../components/EnvironmentsTab";
import { OverviewTab } from "../components/OverviewTab";
import { ProjectForm } from "../components/ProjectForm";
import { RulesTab } from "../components/RulesTab";
import { SuitesTab } from "../components/SuitesTab";

const tabs = ["overview", "rules", "environments", "suites", "tests"] as const;

/** The edit form sends every field; the name cannot change, so it is left out. */
function updateOf(body: CreateProject): UpdateProject {
  return {
    description: body.description,
    types: body.types,
    commands: body.commands,
    test_commands: body.test_commands,
    channel_id: body.channel_id,
    repos: body.repos,
    merge_style: body.merge_style,
  };
}

/** One project: overview, rules, environments and test suites (Focus part 1). */
export default function ProjectPage() {
  const { t } = useTranslation("projects");
  const { projectId = "" } = useParams();
  const project = useProject(projectId);
  const session = useSession();
  const role = session.data?.actor.role;
  const admin = role === "owner" || role === "admin";
  const update = useUpdateProject(projectId);
  const archive = useArchiveProject(projectId);
  const [editing, setEditing] = useState(false);
  // ?tab=rules opens a tab directly (the steward's proposal links point there).
  const [search] = useSearchParams();
  const asked = search.get("tab") ?? "";
  const [tab, setTab] = useState<string>(
    (tabs as readonly string[]).includes(asked) ? asked : "overview",
  );

  const back = (
    <Link
      to="/projects"
      className="flex items-center gap-1 text-ui text-fg-muted hover:text-fg"
    >
      <ArrowLeft aria-hidden className="size-4" />
      {t("back")}
    </Link>
  );
  if (project.isPending) return <Skeleton className="m-4 h-32" />;
  if (project.isError) {
    const missing =
      project.error instanceof ApiError && project.error.status === 404;
    return (
      <div className="flex flex-col gap-3 p-4">
        {back}
        {missing ? (
          <EmptyState
            icon={<FolderGit2 className="size-8" />}
            title={t("notFound")}
          />
        ) : (
          <Notice tone="danger">
            {t("failed", { detail: project.error.message })}
          </Notice>
        )}
      </div>
    );
  }
  const p = project.data;
  const canEdit = admin && !p.archived_at;

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        icon={<FolderGit2 className="size-5" />}
        title={p.name}
        actions={
          canEdit ? (
            <span className="flex gap-2">
              <Button
                size="sm"
                icon={<Pencil className="size-4" />}
                onClick={() => {
                  update.reset();
                  setEditing(true);
                }}
              >
                {t("edit")}
              </Button>
              <Button
                size="sm"
                variant="danger"
                icon={<Archive className="size-4" />}
                loading={archive.isPending}
                onClick={() => {
                  if (
                    window.confirm(
                      t("overview.archiveConfirm", { name: p.name }),
                    )
                  )
                    archive.mutate();
                }}
              >
                {t("overview.archive")}
              </Button>
            </span>
          ) : null
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex max-w-4xl flex-col gap-3 p-4">
          {back}
          <div className="flex flex-wrap gap-2">
            {p.types.map((ty) => (
              <Badge key={ty} tone="neutral">
                {ty}
              </Badge>
            ))}
          </div>
          {p.archived_at ? (
            <Notice tone="warning">{t("overview.archivedNote")}</Notice>
          ) : null}
          {admin ? null : (
            <p className="text-meta text-fg-subtle">{t("adminOnly")}</p>
          )}
          {archive.error ? (
            <Notice tone="danger">
              {t("failed", { detail: archive.error.message })}
            </Notice>
          ) : null}
          <Tabs value={tab} onValueChange={setTab}>
            <TabList label={t("tabs.label")}>
              {tabs.map((k) => (
                <Tab key={k} value={k}>
                  {t(`tabs.${k}`)}
                </Tab>
              ))}
            </TabList>
            <TabPanel value="overview" className="pt-4">
              <OverviewTab project={p} />
            </TabPanel>
            <TabPanel value="rules" className="pt-4">
              <RulesTab
                projectId={p.id}
                projectName={p.name}
                canEdit={canEdit}
              />
            </TabPanel>
            <TabPanel value="environments" className="pt-4">
              <EnvironmentsTab
                projectId={p.id}
                canEdit={canEdit}
                defaultRef={p.repos[0]?.default_branch}
                archived={Boolean(p.archived_at)}
              />
            </TabPanel>
            <TabPanel value="suites" className="pt-4">
              <SuitesTab projectId={p.id} canEdit={canEdit} />
            </TabPanel>
            <TabPanel value="tests" className="pt-4">
              <TestRunsView
                projectId={p.id}
                defaultRef={p.repos[0]?.default_branch}
                channelId={p.channel_id ?? undefined}
                standaloneHref={`/projects/${encodeURIComponent(p.name)}/tests`}
              />
            </TabPanel>
          </Tabs>
        </div>
      </div>
      {editing ? (
        <ProjectForm
          project={p}
          open
          onOpenChange={setEditing}
          busy={update.isPending}
          error={
            update.error
              ? t("failed", { detail: update.error.message })
              : undefined
          }
          onSubmit={(body) =>
            update.mutate(updateOf(body), {
              onSuccess: () => setEditing(false),
            })
          }
        />
      ) : null}
    </div>
  );
}
