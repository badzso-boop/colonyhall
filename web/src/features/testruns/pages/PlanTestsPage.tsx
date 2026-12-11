// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router";
import { ArrowLeft, Compass, FlaskConical } from "lucide-react";
import { useFeature } from "@/features/identity";
import { usePlanDetail, usePlans } from "@/features/plans";
import { EmptyState, PageHeader, Skeleton } from "@/shared/ui";
import { TestRunsView } from "../components/TestRunsView";
import { isUuid, resolvePlanId } from "../model";

/** Standalone live test view for a Focus plan: /focus/plans/:planId/tests (P-NN or UUID). */
export default function PlanTestsPage() {
  const { planId: param = "" } = useParams<{ planId: string }>();
  const { t } = useTranslation("testruns");
  const focusOn = useFeature("focus");

  const needsLookup = focusOn && Boolean(param) && !isUuid(param);
  const plans = usePlans(undefined, needsLookup);
  const resolvedId = isUuid(param) ? param : resolvePlanId(param, plans.data);
  const detail = usePlanDetail(focusOn ? resolvedId : undefined);

  if (!focusOn) {
    return <EmptyState icon={<Compass className="size-8" />} title={t("planTestsTitle")} body={t("disabled")} />;
  }

  if ((needsLookup && plans.isPending) || (resolvedId && detail.isPending)) {
    return (
      <div className="p-4">
        <Skeleton className="h-40 w-full" />
      </div>
    );
  }

  const plan = detail.data?.plan;
  if (!plan) {
    return (
      <div className="flex flex-col gap-3 p-4">
        <Link to="/focus" className="flex items-center gap-1 text-ui text-fg-muted hover:text-fg">
          <ArrowLeft aria-hidden className="size-4" />
          {t("backToPlan")}
        </Link>
        <EmptyState icon={<FlaskConical className="size-8" />} title={t("notFound")} />
      </div>
    );
  }

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        icon={<FlaskConical className="size-5" />}
        title={`${plan.ref} · ${plan.title}`}
        actions={
          <Link to={`/focus/${plan.id}`} className="flex items-center gap-1 text-ui text-fg-muted hover:text-fg">
            <ArrowLeft aria-hidden className="size-4" />
            {t("backToPlan")}
          </Link>
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto max-w-5xl p-4">
          <TestRunsView
            planId={plan.id}
            projectId={plan.project_id ?? undefined}
            defaultRef={plan.plan_branch}
            channelId={plan.channel_id}
          />
        </div>
      </div>
    </div>
  );
}
