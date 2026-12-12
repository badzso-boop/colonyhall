// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { conversationTitle, useChannels } from "@/features/conversation";
import { useActors, useSession } from "@/features/identity";
import { useProjects } from "@/features/projects";
import { Button, Dialog, Input, Select, toast } from "@/shared/ui";
import { useCreatePlan, type Plan } from "../api";

/** Dialog for creating a new Focus plan (P-N). */
export function CreatePlanDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated: (plan: Plan) => void;
}) {
  const { t } = useTranslation("plans");
  const channels = useChannels();
  const projects = useProjects(false);
  const actors = useActors();
  const meId = useSession().data?.actor.id ?? "";
  const create = useCreatePlan();

  const [title, setTitle] = useState("");
  const [channelId, setChannelId] = useState("");
  const [projectId, setProjectId] = useState("");
  const [architectId, setArchitectId] = useState("");

  const activeChannels = useMemo(
    () =>
      (channels.data ?? []).filter((c) => !c.archived_at && c.kind !== "dm"),
    [channels.data],
  );
  const effectiveChannelId = channelId || activeChannels[0]?.id || "";

  const agentOptions = useMemo(() => {
    const all = [...(actors.data?.values() ?? [])].filter(
      (a) => a.kind === "agent" && a.state !== "archived",
    );
    return all.sort((a, b) => {
      const aArch = a.agent_role === "architect" ? 0 : 1;
      const bArch = b.agent_role === "architect" ? 0 : 1;
      return aArch - bArch || a.handle.localeCompare(b.handle);
    });
  }, [actors.data]);

  function submit(e: FormEvent) {
    e.preventDefault();
    const cleanTitle = title.trim();
    if (!cleanTitle || !effectiveChannelId) return;
    create.mutate(
      {
        title: cleanTitle,
        channel_id: effectiveChannelId,
        ...(projectId ? { project_id: projectId } : {}),
        ...(architectId ? { architect_id: architectId } : {}),
      },
      {
        onSuccess: (res) => {
          toast(t("create.created", { ref: res.plan.ref }));
          setTitle("");
          onOpenChange(false);
          onCreated(res.plan);
        },
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("create.title")}
      closeLabel={t("create.close")}
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>
            {t("create.cancel")}
          </Button>
          <Button
            type="submit"
            form="create-plan-form"
            variant="primary"
            disabled={!title.trim() || !effectiveChannelId}
            loading={create.isPending}
          >
            {t("create.submit")}
          </Button>
        </>
      }
    >
      <form
        id="create-plan-form"
        onSubmit={submit}
        className="flex flex-col gap-3"
      >
        <label className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("create.name")}</span>
          <Input
            required
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder={t("create.namePlaceholder")}
          />
        </label>
        <label className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("create.channel")}</span>
          <Select
            value={effectiveChannelId}
            onChange={(e) => setChannelId(e.target.value)}
          >
            {activeChannels.length === 0 ? (
              <option value="">{t("create.channelPlaceholder")}</option>
            ) : null}
            {activeChannels.map((c) => (
              <option key={c.id} value={c.id}>
                {conversationTitle(c, actors.data ?? new Map(), meId)}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("create.project")}</span>
          <Select
            value={projectId}
            onChange={(e) => setProjectId(e.target.value)}
          >
            <option value="">{t("create.projectNone")}</option>
            {(projects.data ?? []).map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex flex-col gap-1 text-ui">
          <span className="font-medium">{t("create.architect")}</span>
          <Select
            value={architectId}
            onChange={(e) => setArchitectId(e.target.value)}
          >
            <option value="">{t("create.architectNone")}</option>
            {agentOptions.map((a) => (
              <option key={a.id} value={a.id}>
                @{a.handle}
                {a.agent_role && a.agent_role !== "general"
                  ? ` (${a.agent_role})`
                  : ""}
              </option>
            ))}
          </Select>
        </label>
      </form>
    </Dialog>
  );
}
