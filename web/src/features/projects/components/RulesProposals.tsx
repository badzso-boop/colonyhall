// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { Check, FileInput, MessageSquare, X } from "lucide-react";
import { useActors } from "@/features/identity";
import { ApiError } from "@/shared/api";
import { localeOf } from "@/shared/i18n";
import { fullTime, relativeTime } from "@/shared/lib";
import { Badge, Button, DiffView, Input, Notice, Select } from "@/shared/ui";
import {
  useAskSteward,
  useDecideProposal,
  useRulesProposals,
  type RulesProposal,
} from "../api";
import { proposalChange } from "../model";

/**
 * The rules steward's open proposals (Focus part 15, docs/27 6.2): each changes
 * one section, shown as a diff against the section it was written for; an
 * admin accepts it (a new version) or rejects it with a note. Above them, the
 * way to the steward: import the repository's rule files, or talk.
 */
export function RulesProposals({
  projectId,
  projectName,
  canEdit,
}: {
  projectId: string;
  projectName: string;
  canEdit: boolean;
}) {
  const { t } = useTranslation("projects");
  const proposals = useRulesProposals(projectId);
  const list = proposals.data ?? [];
  return (
    <div className="flex flex-col gap-2">
      {canEdit ? <StewardBar projectName={projectName} /> : null}
      {proposals.isError ? (
        <Notice tone="danger">
          {t("failed", { detail: proposals.error.message })}
        </Notice>
      ) : null}
      {list.length > 0 ? (
        <section
          aria-label={t("rules.proposals.title")}
          className="flex flex-col gap-2"
        >
          <h3 className="text-title font-semibold">
            {t("rules.proposals.title")}{" "}
            <Badge tone="warning">{list.length}</Badge>
          </h3>
          {list.map((p) => (
            <ProposalCard
              key={p.id}
              projectId={projectId}
              proposal={p}
              canEdit={canEdit}
            />
          ))}
        </section>
      ) : null}
    </div>
  );
}

function StewardBar({ projectName }: { projectName: string }) {
  const { t } = useTranslation("projects");
  const navigate = useNavigate();
  const actors = useActors();
  const ask = useAskSteward();
  const stewards = [...(actors.data?.values() ?? [])].filter(
    (a) => a.kind === "agent" && a.agent_role === "steward" && !a.archived_at,
  );
  const [chosen, setChosen] = useState("");
  const steward = chosen || stewards[0]?.id || "";
  if (actors.isPending) return null;
  if (stewards.length === 0)
    return (
      <p className="text-meta text-fg-subtle">{t("rules.steward.none")}</p>
    );
  const go = (text?: string) =>
    ask.mutate(
      { stewardId: steward, ...(text ? { text } : {}) },
      { onSuccess: (dm) => void navigate(`/c/${dm}`) },
    );
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface p-2">
      <span className="text-ui font-semibold">{t("rules.steward.label")}</span>
      {stewards.length > 1 ? (
        <Select
          aria-label={t("rules.steward.label")}
          value={steward}
          onChange={(e) => setChosen(e.target.value)}
        >
          {stewards.map((a) => (
            <option key={a.id} value={a.id}>
              @{a.handle}
            </option>
          ))}
        </Select>
      ) : (
        <span className="font-mono text-meta text-fg-muted">
          @{stewards[0]?.handle}
        </span>
      )}
      <span className="ml-auto flex flex-wrap gap-2">
        <Button
          size="sm"
          icon={<FileInput className="size-4" />}
          loading={ask.isPending}
          onClick={() =>
            go(t("rules.steward.importMessage", { name: projectName }))
          }
        >
          {t("rules.steward.import")}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          icon={<MessageSquare className="size-4" />}
          disabled={ask.isPending}
          onClick={() => go()}
        >
          {t("rules.steward.talk")}
        </Button>
      </span>
      {ask.error ? (
        <div className="w-full">
          <Notice tone="danger">
            {t("failed", { detail: ask.error.message })}
          </Notice>
        </div>
      ) : null}
    </div>
  );
}

function ProposalCard({
  projectId,
  proposal: p,
  canEdit,
}: {
  projectId: string;
  proposal: RulesProposal;
  canEdit: boolean;
}) {
  const { t, i18n } = useTranslation("projects");
  const locale = localeOf(i18n.language);
  const actors = useActors();
  const decide = useDecideProposal(projectId);
  const [rejecting, setRejecting] = useState(false);
  const [note, setNote] = useState("");
  const author = actors.data?.get(p.author_id);
  const change = proposalChange(p);
  const stale = decide.error instanceof ApiError && decide.error.status === 409;
  const title = p.remove ? p.base_title : p.title;

  return (
    <article
      aria-label={t("rules.proposals.card", { title })}
      className="flex flex-col gap-2 rounded-lg border border-warning bg-surface p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{title}</span>
        <span className="font-mono text-meta text-fg-subtle">{p.key}</span>
        <Badge tone={change === "remove" ? "danger" : "info"}>
          {t(`rules.proposals.change.${change}`)}
        </Badge>
        {p.kind === "import" ? (
          <Badge tone="neutral">{t("rules.proposals.import")}</Badge>
        ) : null}
        <time
          className="ml-auto text-meta text-fg-muted"
          dateTime={p.created_at}
          title={fullTime(p.created_at, locale)}
        >
          {t("rules.by", {
            handle: author?.handle ?? "…",
            when: relativeTime(p.created_at, new Date(), locale),
          })}
        </time>
      </div>
      {p.summary ? <p className="text-ui">{p.summary}</p> : null}
      {p.sources.length > 0 ? (
        <p className="text-meta text-fg-muted">
          {t("rules.proposals.sources")}:{" "}
          <span className="font-mono">{p.sources.join(", ")}</span>
        </p>
      ) : null}
      {!p.remove && p.base_title && p.base_title !== p.title ? (
        <p className="text-meta text-fg-muted">
          {t("rules.proposals.renamed", { from: p.base_title, to: p.title })}
        </p>
      ) : null}
      <DiffView
        className="max-h-96"
        label={t("rules.proposals.diff", { title })}
        a={p.base_body}
        b={p.body}
        skipLabel={(count) => t("rules.skipped", { count })}
      />
      <p className="text-meta text-fg-subtle">
        {t("rules.proposals.base", { n: p.base_version })}
      </p>
      {stale ? (
        <Notice tone="warning">{t("rules.proposals.stale")}</Notice>
      ) : decide.error ? (
        <Notice tone="danger">
          {t("failed", { detail: decide.error.message })}
        </Notice>
      ) : null}
      {canEdit && rejecting ? (
        <div className="flex flex-wrap items-center gap-2">
          <Input
            aria-label={t("rules.proposals.rejectNote")}
            placeholder={t("rules.proposals.rejectNote")}
            className="min-w-48 flex-1"
            maxLength={300}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
          <Button size="sm" onClick={() => setRejecting(false)}>
            {t("cancel")}
          </Button>
          <Button
            size="sm"
            variant="danger"
            loading={decide.isPending}
            onClick={() =>
              decide.mutate({
                proposalId: p.id,
                accept: false,
                note: note.trim(),
              })
            }
          >
            {t("rules.proposals.reject")}
          </Button>
        </div>
      ) : canEdit ? (
        <div className="flex justify-end gap-2">
          <Button
            size="sm"
            variant="ghost"
            icon={<X className="size-4" />}
            disabled={decide.isPending}
            onClick={() => setRejecting(true)}
          >
            {t("rules.proposals.reject")}
          </Button>
          <Button
            size="sm"
            variant="primary"
            icon={<Check className="size-4" />}
            loading={decide.isPending}
            onClick={() => decide.mutate({ proposalId: p.id, accept: true })}
          >
            {t("rules.proposals.accept")}
          </Button>
        </div>
      ) : null}
    </article>
  );
}
