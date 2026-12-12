// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, ChevronDown, ChevronUp, Gauge } from "lucide-react";
import { Badge, Button, Input, Notice, toast } from "@/shared/ui";
import {
  useCreateBudgetOverride,
  useFocusBudget,
  type AccountBudget,
} from "../api";

const WEEKDAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const;

function accountTone(
  status: AccountBudget["status"],
): "success" | "warning" | "danger" | "neutral" {
  switch (status) {
    case "reserve_paused":
      return "danger";
    case "daily_exhausted":
    case "five_hour_wait":
      return "warning";
    case "weekend":
      return "neutral";
    default:
      return "success";
  }
}

/** Compact subscription quota pacing overview & human override controls on Munkák tab (§7.7). */
export function BudgetPacingPanel({ planId }: { planId: string }) {
  const { t } = useTranslation("work");
  const budgetQuery = useFocusBudget(planId);
  const overrideMut = useCreateBudgetOverride();
  const [expanded, setExpanded] = useState(false);
  const [showSplit, setShowSplit] = useState(false);
  const [reason, setReason] = useState("");
  const [shares, setShares] = useState<Record<string, string>>({
    mon: "20",
    tue: "20",
    wed: "20",
    thu: "20",
    fri: "20",
    sat: "0",
    sun: "0",
  });

  const data = budgetQuery.data;
  if (!data?.accounts?.length) {
    return null;
  }

  function applyOverride(body: Parameters<typeof overrideMut.mutate>[0]) {
    overrideMut.mutate(
      { ...body, plan_id: planId, reason: reason.trim() || body.reason },
      {
        onSuccess: () => {
          toast(t("pacing.overrideSavedToast"));
          setReason("");
          setShowSplit(false);
        },
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  function submitWeeklySplit() {
    const parsed: Record<string, number> = {};
    for (const day of WEEKDAYS) {
      const n = Number(shares[day] ?? "0");
      if (Number.isFinite(n) && n >= 0) {
        parsed[day] = n;
      }
    }
    applyOverride({ kind: "weekly_split", day_shares: parsed });
  }

  return (
    <section
      aria-label={t("pacing.title")}
      className="flex flex-col gap-2 rounded-md border border-border bg-surface p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-meta">
          <Gauge className="size-4 text-fg-muted" aria-hidden />
          <span className="font-semibold text-fg">{t("pacing.title")}</span>
          {data.accounts.map((acc) => (
            <Badge key={acc.account_key} tone={accountTone(acc.status)}>
              {acc.label || acc.account_key}: {acc.daily_used_pct.toFixed(0)}/
              {acc.daily_allowance_pct.toFixed(0)}%
              {acc.daily_overrun_pct > 0
                ? ` (+${acc.daily_overrun_pct.toFixed(0)}%)`
                : ""}
            </Badge>
          ))}
        </div>
        <Button
          size="sm"
          variant="ghost"
          icon={
            expanded ? (
              <ChevronUp className="size-3.5" />
            ) : (
              <ChevronDown className="size-3.5" />
            )
          }
          onClick={() => setExpanded((v) => !v)}
        >
          {expanded ? t("pacing.hide") : t("pacing.manage")}
        </Button>
      </div>

      {(data.alerts?.length ?? 0) > 0 ? (
        <Notice tone="warning" icon={<AlertTriangle className="size-4" />}>
          <ul className="flex flex-col gap-0.5 text-meta">
            {data.alerts.map((al, i) => (
              <li key={`${al.kind}-${al.account_key}-${i}`}>{al.message}</li>
            ))}
          </ul>
        </Notice>
      ) : null}

      {expanded ? (
        <div className="flex flex-col gap-3 border-t border-border pt-2">
          <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
            {data.accounts.map((acc) => {
              const pct =
                acc.daily_allowance_pct > 0
                  ? Math.min(
                      100,
                      Math.round(
                        (acc.daily_used_pct / acc.daily_allowance_pct) * 100,
                      ),
                    )
                  : 100;
              return (
                <div
                  key={acc.account_key}
                  className="flex flex-col gap-1.5 rounded-md border border-border bg-surface-sunken p-2.5 text-meta"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-medium text-fg">
                      {acc.label || acc.account_key}
                    </span>
                    <Badge tone={accountTone(acc.status)}>
                      {t(`pacing.status.${acc.status}`)}
                    </Badge>
                  </div>
                  <div className="h-1.5 w-full overflow-hidden rounded-full bg-surface">
                    <div
                      className="h-full bg-accent transition-all"
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                  <div className="flex flex-wrap items-center justify-between gap-2 font-mono text-fg-muted">
                    <span>
                      {t("pacing.todayLine", {
                        used: acc.daily_used_pct.toFixed(1),
                        allow: acc.daily_allowance_pct.toFixed(1),
                        rem: acc.daily_remaining_pct.toFixed(1),
                      })}
                    </span>
                    <span>
                      5h: {acc.five_hour_pct.toFixed(0)}% · 7d:{" "}
                      {acc.seven_day_pct.toFixed(0)}%
                    </span>
                  </div>
                  {acc.daily_overrun_pct > 0 ? (
                    <span className="text-warning">
                      {t("pacing.overrunLine", {
                        overrun: acc.daily_overrun_pct.toFixed(1),
                      })}
                    </span>
                  ) : null}
                </div>
              );
            })}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Input
              aria-label={t("pacing.reasonPlaceholder")}
              className="max-w-xs"
              placeholder={t("pacing.reasonPlaceholder")}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
            <Button
              size="sm"
              variant="secondary"
              disabled={overrideMut.isPending}
              onClick={() =>
                applyOverride({ kind: "today_extra", extra_pct: 10 })
              }
            >
              {t("pacing.add10")}
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={overrideMut.isPending}
              onClick={() => applyOverride({ kind: "unlimited_today" })}
            >
              {t("pacing.unlimitedToday")}
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={overrideMut.isPending}
              onClick={() =>
                applyOverride({ kind: "allow_weekend", allow_weekend: true })
              }
            >
              {t("pacing.allowWeekend")}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              disabled={overrideMut.isPending}
              onClick={() =>
                applyOverride({
                  kind: "suspend",
                  until: new Date(Date.now() + 24 * 3600 * 1000).toISOString(),
                })
              }
            >
              {t("pacing.suspendPlan")}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              onClick={() => setShowSplit((v) => !v)}
            >
              {t("pacing.weeklySplit")}
            </Button>
          </div>

          {showSplit ? (
            <div className="flex flex-wrap items-end gap-2 rounded-md border border-border bg-surface-sunken p-2.5 text-meta">
              {WEEKDAYS.map((d) => (
                <label key={d} className="flex flex-col gap-1">
                  <span className="font-medium uppercase text-fg-muted">
                    {d}
                  </span>
                  <Input
                    type="number"
                    min={0}
                    max={100}
                    className="w-16"
                    value={shares[d]}
                    onChange={(e) =>
                      setShares((prev) => ({ ...prev, [d]: e.target.value }))
                    }
                  />
                </label>
              ))}
              <Button
                size="sm"
                variant="primary"
                loading={overrideMut.isPending}
                onClick={submitWeeklySplit}
              >
                {t("pacing.saveSplit")}
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
