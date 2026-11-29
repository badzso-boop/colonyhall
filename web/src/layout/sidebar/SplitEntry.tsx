// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { NavLink } from "react-router";
import { Columns2 } from "lucide-react";
import { cn } from "@/shared/lib";
import { SPLIT_PATH } from "../split/useSplit";

/** The sidebar's "Osztott nézet" entry: reopens the last split layout. */
export function SplitEntry() {
  const { t } = useTranslation("layout");
  return (
    <NavLink
      to={SPLIT_PATH}
      className={({ isActive }) =>
        cn(
          "relative flex h-8 items-center gap-2 rounded-md px-2 text-ui text-fg-muted hover:bg-surface-sunken hover:text-fg",
          isActive && "bg-accent-soft font-semibold text-fg before:absolute before:inset-y-1.5 before:-left-2 before:w-0.5 before:rounded-full before:bg-accent",
        )
      }
    >
      <Columns2 aria-hidden className="size-4 text-fg-subtle" />
      <span className="flex-1">{t("split.title")}</span>
    </NavLink>
  );
}
