// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { NavLink, Outlet } from "react-router";
import { useSession, useVersion } from "@/features/identity";
import { cn } from "@/shared/lib";
import { sectionTabsFor, type Section } from "./sidebar/pages";

/**
 * Pages that belong together under one navigation entry (issue 127): Agents with
 * Machines, the own settings with the workspace settings and the tokens, the
 * audit log with the decisions and the sessions. A row of tabs (links, so
 * each page keeps its address) above the page.
 */
export function SectionTabs({ section }: { section: Section }) {
  const { t } = useTranslation("layout");
  const role = useSession().data?.actor.role;
  const features = useVersion().data?.features ?? {};
  const tabs = sectionTabsFor(section, role, features);
  return (
    <div className="flex h-full min-h-0 flex-col">
      {tabs.length > 1 ? (
        <nav aria-label={t(`sections.${section}`)} className="flex shrink-0 gap-1 overflow-x-auto border-b border-border bg-surface px-3">
          {tabs.map((tab) => (
            <NavLink
              key={tab.route}
              to={tab.route}
              end={tab.end}
              className={({ isActive }) =>
                cn(
                  "-mb-px border-b-2 px-3 py-2 text-ui whitespace-nowrap",
                  isActive ? "border-accent font-semibold text-fg" : "border-transparent text-fg-muted hover:text-fg",
                )
              }
            >
              {t(tab.label)}
            </NavLink>
          ))}
        </nav>
      ) : null}
      <div className="min-h-0 flex-1">
        <Outlet />
      </div>
    </div>
  );
}
