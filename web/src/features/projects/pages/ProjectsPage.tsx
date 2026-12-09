// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate } from "react-router";
import { FolderGit2, Plus } from "lucide-react";
import { useFeature, useSession } from "@/features/identity";
import {
  Badge,
  Button,
  EmptyState,
  Notice,
  PageHeader,
  Skeleton,
  Switch,
} from "@/shared/ui";
import { useCreateProject, useProjects } from "../api";
import { ProjectForm } from "../components/ProjectForm";

/** Projektek: the projects of the workspace (Focus part 1); admins create them here. */
export default function ProjectsPage() {
  const { t } = useTranslation("projects");
  const focus = useFeature("focus");
  const session = useSession();
  const role = session.data?.actor.role;
  const admin = role === "owner" || role === "admin";
  const [archived, setArchived] = useState(false);
  const [creating, setCreating] = useState(false);
  const list = useProjects(archived);
  const create = useCreateProject();
  const navigate = useNavigate();

  if (!focus) {
    return (
      <div className="flex h-full flex-col">
        <PageHeader
          icon={<FolderGit2 className="size-5" />}
          title={t("title")}
        />
        <div className="mx-auto w-full max-w-3xl p-4">
          <Notice>{t("off")}</Notice>
        </div>
      </div>
    );
  }

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        icon={<FolderGit2 className="size-5" />}
        title={t("title")}
        actions={
          admin ? (
            <Button
              variant="primary"
              size="sm"
              icon={<Plus className="size-4" />}
              onClick={() => {
                create.reset();
                setCreating(true);
              }}
            >
              {t("new")}
            </Button>
          ) : null
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex max-w-3xl flex-col gap-3 p-4">
          <label className="flex items-center gap-2 self-end text-ui text-fg-muted">
            <Switch checked={archived} onCheckedChange={setArchived} />
            {t("showArchived")}
          </label>
          {list.isPending ? <Skeleton className="h-24 w-full" /> : null}
          {list.isError ? (
            <Notice tone="danger">
              {t("failed", { detail: list.error.message })}
            </Notice>
          ) : null}
          {list.data?.length === 0 ? (
            <EmptyState
              icon={<FolderGit2 className="size-8" />}
              title={t("empty")}
              body={t("emptyBody")}
            />
          ) : null}
          {list.data?.map((p) => (
            <Link
              key={p.id}
              to={`/projects/${p.id}`}
              className="rounded-lg border border-border bg-surface p-3 hover:bg-surface-sunken"
            >
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-mono font-semibold">{p.name}</span>
                {p.types.map((ty) => (
                  <Badge key={ty} tone="neutral">
                    {ty}
                  </Badge>
                ))}
                {p.archived_at ? (
                  <Badge tone="warning">{t("archived")}</Badge>
                ) : null}
              </div>
              {p.description ? (
                <p className="mt-1 line-clamp-2 text-ui text-fg-muted">
                  {p.description}
                </p>
              ) : null}
            </Link>
          ))}
        </div>
      </div>
      {creating ? (
        <ProjectForm
          open
          onOpenChange={setCreating}
          busy={create.isPending}
          error={
            create.error
              ? t("failed", { detail: create.error.message })
              : undefined
          }
          onSubmit={(body) =>
            create.mutate(body, {
              onSuccess: (p) => {
                setCreating(false);
                void navigate(`/projects/${p.id}`);
              },
            })
          }
        />
      ) : null}
    </div>
  );
}
