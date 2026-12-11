// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { FlaskConical, Plus, Trash2 } from "lucide-react";
import {
  Badge,
  Button,
  EmptyState,
  IconButton,
  Input,
  Notice,
  Select,
  Skeleton,
} from "@/shared/ui";
import {
  useAddTestSuite,
  useDeleteTestSuite,
  useTestSuites,
  type TestSuite,
} from "../api";
import { suiteKinds } from "../model";

/** Tesztkészletek: where the tests of each kind live in the repository (docs/27 10). */
export function SuitesTab({
  projectId,
  canEdit,
}: {
  projectId: string;
  canEdit: boolean;
}) {
  const { t } = useTranslation("projects");
  const list = useTestSuites(projectId);
  const add = useAddTestSuite(projectId);
  const remove = useDeleteTestSuite(projectId);
  const [kind, setKind] = useState<TestSuite["kind"]>("unit");
  const [path, setPath] = useState("");
  const [command, setCommand] = useState("");

  if (list.isPending) return <Skeleton className="h-24 w-full" />;
  if (list.isError)
    return (
      <Notice tone="danger">
        {t("failed", { detail: list.error.message })}
      </Notice>
    );
  const error = add.error ?? remove.error;
  return (
    <div className="flex flex-col gap-3">
      {list.data.length === 0 ? (
        <EmptyState
          icon={<FlaskConical className="size-8" />}
          title={t("suites.empty")}
        />
      ) : null}
      {list.data.length > 0 ? (
        <ul className="divide-y divide-border rounded-lg border border-border bg-surface">
          {list.data.map((s) => (
            <li
              key={s.id}
              className="flex items-center gap-2 px-3 py-2 text-ui"
            >
              <Badge tone="neutral">{s.kind}</Badge>
              <span className="font-mono">{s.path}</span>
              {s.command ? (
                <span className="truncate font-mono text-fg-muted">
                  {s.command}
                </span>
              ) : null}
              {canEdit ? (
                <IconButton
                  className="ml-auto"
                  label={t("suites.deleteLabel", { path: s.path })}
                  icon={<Trash2 className="size-4" />}
                  onClick={() => remove.mutate(s.id)}
                />
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {error ? (
        <Notice tone="danger">{t("failed", { detail: error.message })}</Notice>
      ) : null}
      {canEdit ? (
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            add.mutate(
              { kind, path: path.trim(), command: command.trim() },
              {
                onSuccess: () => {
                  setPath("");
                  setCommand("");
                },
              },
            );
          }}
        >
          <Select
            aria-label={t("suites.kind")}
            className="w-24"
            value={kind}
            onChange={(e) => setKind(e.target.value as TestSuite["kind"])}
          >
            {suiteKinds.map((k) => (
              <option key={k}>{k}</option>
            ))}
          </Select>
          <Input
            aria-label={t("suites.path")}
            placeholder={t("suites.path")}
            className="w-48 flex-1 font-mono"
            value={path}
            onChange={(e) => setPath(e.target.value)}
          />
          <Input
            aria-label={t("suites.command")}
            placeholder={t("suites.command")}
            className="w-48 flex-1 font-mono"
            value={command}
            onChange={(e) => setCommand(e.target.value)}
          />
          <Button
            type="submit"
            size="sm"
            icon={<Plus className="size-4" />}
            loading={add.isPending}
            disabled={!path.trim()}
          >
            {t("add")}
          </Button>
        </form>
      ) : null}
    </div>
  );
}
