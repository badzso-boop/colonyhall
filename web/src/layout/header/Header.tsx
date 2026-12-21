// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useLocation, useNavigate } from "react-router";
import { ArrowLeft, CircleHelp, Menu as MenuIcon, Search, ShieldAlert } from "lucide-react";
import { cn } from "@/shared/lib";
import { BrandMark, HoldButton, IconButton, Kbd } from "@/shared/ui";
import { EmergencyReleaseDialog, useEmergency, useEmergencyStop } from "@/features/admin";
import { useSession } from "@/features/identity";
import { QuestionsSheet, openQuestions, useOpenQuestions } from "@/features/questions";
import { openOverlay } from "../overlays";
import { UsageMenu } from "./UsageMenu";
import { UserMenu } from "./UserMenu";

/** The 48 px header on every page (round 31, part 4). */
export function Header({ onToggleSidebar }: { onToggleSidebar: () => void }) {
  const { t } = useTranslation("layout");
  const session = useSession();
  const me = session.data?.actor;
  const admin = me?.role === "owner" || me?.role === "admin";
  const questions = useOpenQuestions();
  const emergency = useEmergency(admin);
  const stop = useEmergencyStop();
  const stopped = emergency.data?.active === true;
  const [release, setRelease] = useState(false);
  // Back to where the viewer came from inside the app (e.g. the conversation
  // before a notification was opened); the first page of a visit has no back.
  // issue 127: phone only; on a computer the sidebar and links navigate.
  const navigate = useNavigate();
  const canGoBack = useLocation().key !== "default";

  return (
    <>
      <header
        className={cn(
          "flex h-12 shrink-0 items-center gap-2 border-b px-3",
          stopped ? "border-accent bg-accent text-accent-fg" : "border-border bg-surface",
        )}
      >
        {canGoBack ? (
          <IconButton label={t("panes.back")} icon={<ArrowLeft className="size-5" />} onClick={() => void navigate(-1)} className={cn("md:hidden", stopped && "text-accent-fg")} />
        ) : null}
        <IconButton label={t("toggleSidebar")} icon={<MenuIcon className="size-5" />} onClick={onToggleSidebar} className={stopped ? "text-accent-fg" : ""} />
        <Link to="/" className="flex items-center gap-2 text-title font-semibold whitespace-nowrap">
          <BrandMark className="size-6" />
          <span className="hidden sm:inline">{t("common:appName")}</span>
        </Link>
        {stopped ? (
          <p className="mx-auto flex items-center gap-2 font-semibold">
            <ShieldAlert aria-hidden className="size-4" />
            {t("stopped")}
            {admin ? (
              <button type="button" onClick={() => setRelease(true)} className="rounded-md border border-accent-fg px-2 py-0.5 text-ui hover:bg-accent-hover">
                {t("release")}
              </button>
            ) : null}
          </p>
        ) : (
          <button
            type="button"
            onClick={() => openOverlay("palette")}
            className="mx-auto hidden h-8 min-w-0 flex-[0_1_26rem] items-center gap-2 rounded-md border border-border bg-surface-sunken px-2.5 text-ui text-fg-subtle hover:border-border-strong md:flex"
          >
            <Search aria-hidden className="size-4 shrink-0" />
            <span className="flex-1 truncate text-left">{t("search")}</span>
            <Kbd>Ctrl</Kbd>
            <Kbd>K</Kbd>
          </button>
        )}
        <div className="ml-auto flex items-center gap-1">
          <IconButton
            label={t("questions")}
            icon={<CircleHelp className="size-5" />}
            badge={questions.data?.length ?? 0}
            onClick={() => openQuestions()}
          />
          {admin ? <UsageMenu /> : null}
          {admin && !stopped ? (
            <HoldButton
              label={t("stop")}
              hint={t("stopHint")}
              icon={<ShieldAlert aria-hidden className="size-4" />}
              onConfirm={() => stop.mutate()}
              compact={false}
              className="hidden sm:inline-flex"
            />
          ) : null}
          <UserMenu />
        </div>
      </header>
      <QuestionsSheet />
      <EmergencyReleaseDialog open={release} onOpenChange={setRelease} />
      {me?.halted && !stopped ? (
        <div role="status" className="bg-warning-soft px-4 py-1 text-center text-meta text-warning">
          {t("halted")}
        </div>
      ) : null}
    </>
  );
}
