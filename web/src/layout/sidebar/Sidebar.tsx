// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { NavLink } from "react-router";
import { ExternalLink } from "lucide-react";
import { cn } from "@/shared/lib";
import { openWindow } from "@/shared/windows";
import { ActivityEntry } from "@/features/activity";
import { ConversationList, DraftsEntry, ThreadsEntry, useFocusEnabled, useHiddenPages } from "@/features/conversation";
import { useSession, useVersion } from "@/features/identity";
import { SavedEntry } from "@/features/saved";
import { pagesFor, visiblePages, type PageEntry } from "./pages";
import { SplitEntry } from "./SplitEntry";

function PageGroup({ title, entries }: { title: string; entries: PageEntry[] }) {
  const { t } = useTranslation("layout");
  if (entries.length === 0) return null;
  return (
    <>
      <p className="mt-3 px-1 text-meta font-semibold tracking-wide text-fg-subtle uppercase">{title}</p>
      <ul className="mt-1 flex flex-col gap-px">
        {entries.map((p) => {
            const Icon = p.icon;
            const name = t(`pages.${p.id}`);
            return (
              <li key={p.id} className="group relative">
                <NavLink
                  to={p.route}
                  className={({ isActive }) =>
                    cn(
                      "flex h-8 items-center gap-2 rounded-md px-2 text-ui text-fg-muted hover:bg-surface-sunken hover:text-fg",
                      isActive && "bg-accent-soft font-semibold text-fg before:absolute before:inset-y-1.5 before:-left-2 before:w-0.5 before:rounded-full before:bg-accent",
                    )
                  }
                >
                  <Icon aria-hidden className="size-4 text-fg-subtle" />
                  {name}
                </NavLink>
                {p.window ? (
                  <button
                    type="button"
                    aria-label={t("windows.popOut", { name })}
                    title={t("windows.popOut", { name })}
                    onClick={() => openWindow(p.window!)}
                    className="absolute top-1 right-1 grid size-6 place-items-center rounded-sm text-fg-subtle opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 hover:bg-surface hover:text-fg max-md:hidden"
                  >
                    <ExternalLink aria-hidden className="size-3.5" />
                  </button>
                ) : null}
              </li>
            );
        })}
      </ul>
    </>
  );
}

/**
 * The sidebar, top to bottom: the viewer's own views (activity, threads, split
 * view, drafts, saved), the conversations (sections, channels, DMs, AI
 * conversations, agents among themselves), then the workspace and
 * administration pages the viewer did not switch off on the settings page.
 */
export function Sidebar() {
  const { t } = useTranslation("layout");
  const session = useSession();
  const hidden = useHiddenPages(session.data?.actor.kind === "human");
  const focusEnabled = useFocusEnabled(session.data?.actor.kind === "human");
  const features = useVersion().data?.features;
  const groups = pagesFor(session.data?.actor.role, features);
  return (
    <div className="flex h-full flex-col overflow-y-auto px-2 pt-2 pb-6">
      <ActivityEntry />
      <ThreadsEntry />
      <SplitEntry />
      <DraftsEntry />
      <SavedEntry />
      <ConversationList />
      <PageGroup title={t("workspace")} entries={visiblePages(groups.workspace, hidden, focusEnabled)} />
      <PageGroup title={t("administration")} entries={visiblePages(groups.admin, hidden, focusEnabled)} />
    </div>
  );
}
