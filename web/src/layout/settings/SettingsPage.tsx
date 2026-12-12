// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useId } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { ChevronRight, Settings } from "lucide-react";
import { Button, PageHeader, Select, Switch, toast } from "@/shared/ui";
import { useDefaultView, useFocusEnabled, useHiddenPages, useSetDefaultView, useSetFocusEnabled, useSetPageVisible, type DefaultView } from "@/features/conversation";
import { useSession, useVersion } from "@/features/identity";
import { pagesFor, type PageEntry } from "../sidebar/pages";

type SetVisible = (id: string | null, visible: boolean) => void;

function PageSwitch({ page, hidden, focusEnabled, set }: { page: PageEntry; hidden: string[]; focusEnabled: boolean; set: SetVisible }) {
  const { t } = useTranslation("layout");
  const id = useId();
  const Icon = page.icon;
  const checked = page.defaultHidden ? focusEnabled : !hidden.includes(page.id);
  return (
    <li className="flex h-10 items-center gap-3 px-3">
      <Icon aria-hidden className="size-4 text-fg-subtle" />
      <label htmlFor={id} className="flex-1 text-ui">
        {t(`pages.${page.id}`)}
      </label>
      <Switch id={id} checked={checked} onCheckedChange={(on) => set(page.id, on)} />
    </li>
  );
}

function SwitchGroup({ title, entries, hidden, focusEnabled, set }: { title: string; entries: PageEntry[]; hidden: string[]; focusEnabled: boolean; set: SetVisible }) {
  if (entries.length === 0) return null;
  return (
    <div className="flex flex-col gap-1">
      <h3 className="px-1 text-meta font-semibold tracking-wide text-fg-subtle uppercase">{title}</h3>
      <ul className="divide-y divide-border rounded-md border border-border bg-surface">
        {entries.map((p) => (
          <PageSwitch key={p.id} page={p} hidden={hidden} focusEnabled={focusEnabled} set={set} />
        ))}
      </ul>
    </div>
  );
}

/** Beállítások (/settings): the viewer's own preferences; the sidebar pages to show (saved per person on the server). */
export default function SettingsPage() {
  const { t } = useTranslation("layout");
  const session = useSession();
  const role = session.data?.actor.role;
  const features = useVersion().data?.features;
  const groups = pagesFor(role, features);
  const human = session.data?.actor.kind === "human";
  const hidden = useHiddenPages(human);
  const focusEnabled = useFocusEnabled(human);
  const defaultView = useDefaultView(human);
  const change = useSetPageVisible();
  const changeFocus = useSetFocusEnabled();
  const changeDefaultView = useSetDefaultView();
  const set: SetVisible = (id, visible) => {
    if (id === "focus") {
      changeFocus.mutate(visible, { onError: () => toast(t("settings.sidebar.failed"), { tone: "danger" }) });
      return;
    }
    change.mutate({ id, visible }, { onError: () => toast(t("settings.sidebar.failed"), { tone: "danger" }) });
  };
  const admin = role === "owner" || role === "admin";
  return (
    <div className="flex h-full min-h-0 flex-col">
      <PageHeader icon={<Settings className="size-5" />} title={t("settings.title")} />
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        <div className="mx-auto flex max-w-2xl flex-col gap-6">
          <section aria-labelledby="settings-sidebar" className="flex flex-col gap-3">
            <div className="flex flex-wrap items-center gap-2">
              <h2 id="settings-sidebar" className="mr-auto text-title font-semibold">
                {t("settings.sidebar.title")}
              </h2>
              <Button size="sm" variant="secondary" disabled={!human || hidden.length === 0} onClick={() => set(null, true)}>
                {t("settings.sidebar.showAll")}
              </Button>
            </div>
            <p className="text-ui text-fg-muted">{t("settings.sidebar.body")}</p>
            <SwitchGroup title={t("workspace")} entries={groups.workspace} hidden={hidden} focusEnabled={focusEnabled} set={set} />
            <SwitchGroup title={t("administration")} entries={groups.admin} hidden={hidden} focusEnabled={focusEnabled} set={set} />
          </section>
          {features?.focus ? (
            <section aria-labelledby="settings-default-view" className="flex flex-col gap-2">
              <h2 id="settings-default-view" className="text-title font-semibold">
                {t("settings.defaultView.title")}
              </h2>
              <p className="text-ui text-fg-muted">{t("settings.defaultView.body")}</p>
              <label className="flex items-center justify-between gap-3 rounded-md border border-border bg-surface px-3 py-2.5 text-ui">
                <span>{t("settings.defaultView.label")}</span>
                <Select
                  aria-label={t("settings.defaultView.label")}
                  value={defaultView}
                  disabled={!human || !focusEnabled}
                  onChange={(e) =>
                    changeDefaultView.mutate(e.target.value as DefaultView, {
                      onError: () => toast(t("settings.sidebar.failed"), { tone: "danger" }),
                    })
                  }
                >
                  <option value="channels">{t("settings.defaultView.channels")}</option>
                  <option value="focus">{t("settings.defaultView.focus")}</option>
                </Select>
              </label>
              {!focusEnabled ? <p className="text-meta text-fg-subtle">{t("settings.defaultView.enableFocusFirst")}</p> : null}
            </section>
          ) : null}
          {admin ? (
            <section aria-labelledby="settings-workspace" className="flex flex-col gap-2">
              <h2 id="settings-workspace" className="text-title font-semibold">
                {t("settings.workspace.title")}
              </h2>
              <Link
                to="/admin/settings"
                className="flex items-center gap-3 rounded-md border border-border bg-surface px-3 py-2.5 text-ui hover:border-border-strong"
              >
                <span className="flex-1">
                  <span className="block font-medium">{t("pages.adminSettings")}</span>
                  <span className="block text-meta text-fg-muted">{t("settings.workspace.body")}</span>
                </span>
                <ChevronRight aria-hidden className="size-4 text-fg-subtle" />
              </Link>
            </section>
          ) : null}
        </div>
      </div>
    </div>
  );
}
