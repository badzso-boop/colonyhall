// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useCallback, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router";
import { useTranslation } from "react-i18next";
import {
  Bell,
  BookOpen,
  Compass,
  Maximize2,
  MessageSquare,
  Minimize2,
  PanelLeftOpen,
  Plus,
} from "lucide-react";
import { ThreadPane } from "@/features/conversation";
import { PlanQuestionsTab } from "@/features/questions";
import { useFeature } from "@/features/identity";
import { TestRunsView } from "@/features/testruns";
import {
  AcceptanceTab,
  ApiPanel,
  CliPanel,
  WorkItemsTab,
} from "@/features/work";
import {
  CreatePlanDialog,
  PlanDocumentView,
  PlanLogView,
  quoteReference,
  usePlanDetail,
  usePlans,
  type Plan,
  type PlanBlock,
} from "@/features/plans";
import { useWidth } from "@/shared/hooks";
import { cn, insertIntoComposer } from "@/shared/lib";
import {
  Badge,
  Button,
  EmptyState,
  IconButton,
  PageHeader,
  Skeleton,
  Tab,
  TabList,
  TabPanel,
  Tabs,
  toast,
} from "@/shared/ui";
import { useFocusAttention } from "../api";
import { PlanActionHeader } from "../components/PlanActionHeader";
import { PlanSidebar } from "../components/PlanSidebar";

type RightTab = "plan" | "work" | "questions" | "acceptance" | "tests" | "log";
type MobileTab = "chat" | "plan" | "attention";
type TestsView = "runs" | "api" | "cli";
const testsViews: TestsView[] = ["runs", "api", "cli"];
const rightTabs: RightTab[] = [
  "plan",
  "work",
  "questions",
  "acceptance",
  "tests",
  "log",
];

/** Colonyhall Focus view (F1): 3 columns on desktop, 3 bottom tabs + fullscreen reader on phone. */
export default function FocusPage() {
  const { planId: routePlanId } = useParams<{ planId?: string }>();
  const navigate = useNavigate();
  const { t } = useTranslation("focus");
  const { t: tp } = useTranslation("plans");
  const focusOn = useFeature("focus");
  const width = useWidth();
  const narrow = width === "narrow";

  const plans = usePlans(undefined, focusOn);
  const attention = useFocusAttention(focusOn);

  const selectedPlanId =
    routePlanId ?? attention.data?.[0]?.plan_id ?? plans.data?.[0]?.id;
  const detail = usePlanDetail(focusOn ? selectedPlanId : undefined);

  const [sidebarOpen, setSidebarOpen] = useState(() => width === "wide");
  const [rightTab, setRightTab] = useState<RightTab>("plan");
  const [testsView, setTestsView] = useState<TestsView>("runs");
  // Opened from the daily digest card: the Questions tab shows the digest's rows first (docs/27 7.4/8).
  const [digestFirst, setDigestFirst] = useState(false);
  const [mobileTab, setMobileTab] = useState<MobileTab>("plan");
  const [fullscreen, setFullscreen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [splitPct, setSplitPct] = useState(46);
  const splitRef = useRef<HTMLDivElement>(null);

  const selectPlan = useCallback(
    (id: string, tab?: RightTab) => {
      if (tab) setRightTab(tab);
      setDigestFirst(tab === "questions");
      if (narrow) setMobileTab("plan");
      navigate(`/focus/${id}`);
    },
    [narrow, navigate],
  );

  function handleCreated(plan: Plan) {
    navigate(`/focus/${plan.id}`);
    if (narrow) setMobileTab("plan");
  }

  function handleQuote(block: PlanBlock) {
    const plan = detail.data?.plan;
    if (!plan) return;
    const text = quoteReference(plan.ref, block);
    if (narrow) setMobileTab("chat");
    setFullscreen(false);
    // Queue onto microtask/next tick if switching from hidden mobile Chat tab so Composer is mounted.
    requestAnimationFrame(() => insertIntoComposer(text, "thread"));
    toast(t("quoteInserted"));
  }

  function startResize(e: React.PointerEvent<HTMLDivElement>) {
    e.preventDefault();
    const host = splitRef.current;
    if (!host) return;
    const move = (ev: PointerEvent) => {
      const rect = host.getBoundingClientRect();
      if (rect.width <= 0) return;
      const pct = ((ev.clientX - rect.left) / rect.width) * 100;
      setSplitPct(Math.max(28, Math.min(72, pct)));
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }

  if (!focusOn) {
    return (
      <EmptyState
        icon={<Compass className="size-8" />}
        title={t("title")}
        body={t("disabled")}
      />
    );
  }

  const planList = plans.data ?? [];
  const attentionList = attention.data ?? [];
  const activeDetail = detail.data;
  const effectiveState =
    activeDetail?.plan.state === "paused"
      ? activeDetail.plan.paused_from
      : activeDetail?.plan.state;
  const showWorkTab =
    effectiveState === "breakdown" ||
    effectiveState === "in_progress" ||
    effectiveState === "integration_test" ||
    effectiveState === "acceptance" ||
    effectiveState === "closed";
  const showQuestionsTab =
    effectiveState === "in_progress" || effectiveState === "integration_test";
  const showAcceptanceTab =
    effectiveState === "acceptance" || effectiveState === "closed";
  const effectiveRightTab: RightTab =
    (rightTab === "work" && !showWorkTab) ||
    (rightTab === "questions" && !showQuestionsTab) ||
    (rightTab === "acceptance" && !showAcceptanceTab)
      ? "plan"
      : rightTab;

  const docPane = activeDetail ? (
    <div className="flex h-full min-h-0 flex-col bg-surface">
      <PlanActionHeader
        detail={activeDetail}
        onStarted={() => setRightTab("work")}
      />
      <Tabs
        value={effectiveRightTab}
        onValueChange={(v) => {
          setDigestFirst(false);
          setRightTab(rightTabs.find((x) => x === v) ?? "plan");
        }}
        className="flex min-h-0 flex-1 flex-col"
      >
        <div className="flex items-center justify-between border-b border-border px-3">
          <TabList label={t("tabs.label")}>
            <Tab value="plan">{t("tabs.plan")}</Tab>
            {showWorkTab ? <Tab value="work">{t("tabs.work")}</Tab> : null}
            {showQuestionsTab ? (
              <Tab value="questions">{t("tabs.questions")}</Tab>
            ) : null}
            {showAcceptanceTab ? (
              <Tab value="acceptance">{t("tabs.acceptance")}</Tab>
            ) : null}
            <Tab value="tests">{t("tabs.tests")}</Tab>
            <Tab value="log">{t("tabs.log")}</Tab>
          </TabList>
          {narrow && effectiveRightTab === "plan" ? (
            <IconButton
              label={
                fullscreen ? t("mobile.exitFullscreen") : t("mobile.fullscreen")
              }
              icon={
                fullscreen ? (
                  <Minimize2 className="size-4" />
                ) : (
                  <Maximize2 className="size-4" />
                )
              }
              onClick={() => setFullscreen((v) => !v)}
            />
          ) : null}
        </div>
        <TabPanel value="plan" className="min-h-0 flex-1 overflow-y-auto p-3">
          <PlanDocumentView
            detail={activeDetail}
            onQuote={handleQuote}
            chapterJump={narrow}
          />
        </TabPanel>
        {showWorkTab ? (
          <TabPanel value="work" className="min-h-0 flex-1 overflow-y-auto p-3">
            <WorkItemsTab plan={activeDetail.plan} />
          </TabPanel>
        ) : null}
        {showQuestionsTab ? (
          <TabPanel
            value="questions"
            className="min-h-0 flex-1 overflow-y-auto p-3"
          >
            <PlanQuestionsTab
              key={digestFirst ? "digest" : "all"}
              planId={activeDetail.plan.id}
              digestFirst={digestFirst}
            />
          </TabPanel>
        ) : null}
        {showAcceptanceTab ? (
          <TabPanel
            value="acceptance"
            className="min-h-0 flex-1 overflow-y-auto p-3"
          >
            <AcceptanceTab plan={activeDetail.plan} narrow={narrow} />
          </TabPanel>
        ) : null}
        <TabPanel value="tests" className="min-h-0 flex-1 overflow-y-auto p-3">
          <div
            role="group"
            aria-label={t("tabs.tests")}
            className="mb-3 flex gap-1"
          >
            {testsViews.map((v) => (
              <Button
                key={v}
                size="sm"
                variant={testsView === v ? "secondary" : "ghost"}
                aria-pressed={testsView === v}
                onClick={() => setTestsView(v)}
              >
                {t(`testsView.${v}`)}
              </Button>
            ))}
          </div>
          {testsView === "api" ? (
            <ApiPanel
              planId={activeDetail.plan.id}
              channelId={activeDetail.plan.channel_id}
            />
          ) : testsView === "cli" ? (
            <CliPanel planId={activeDetail.plan.id} />
          ) : (
            <TestRunsView
              planId={activeDetail.plan.id}
              projectId={activeDetail.plan.project_id ?? undefined}
              defaultRef={activeDetail.plan.plan_branch}
              channelId={activeDetail.plan.channel_id}
              standaloneHref={`/focus/plans/${activeDetail.plan.ref}/tests`}
            />
          )}
        </TabPanel>
        <TabPanel value="log" className="min-h-0 flex-1 overflow-y-auto p-3">
          <PlanLogView planId={activeDetail.plan.id} />
        </TabPanel>
      </Tabs>
    </div>
  ) : detail.isPending && selectedPlanId ? (
    <div className="p-4">
      <Skeleton className="h-48 w-full" />
    </div>
  ) : (
    <EmptyState
      icon={<Compass className="size-8" />}
      title={routePlanId ? t("empty.notFound") : t("empty.title")}
      body={t("empty.body")}
      action={
        <Button
          variant="primary"
          icon={<Plus className="size-4" />}
          onClick={() => setCreateOpen(true)}
        >
          {tp("create.button")}
        </Button>
      }
    />
  );

  if (narrow) {
    return (
      <div className="flex h-full flex-col">
        {!(fullscreen && mobileTab === "plan") ? (
          <PageHeader
            icon={<Compass className="size-5" />}
            title={
              activeDetail
                ? `${activeDetail.plan.ref} · ${activeDetail.plan.title}`
                : t("title")
            }
            actions={
              <Button
                size="sm"
                variant="primary"
                icon={<Plus className="size-3.5" />}
                onClick={() => setCreateOpen(true)}
              >
                {tp("create.button")}
              </Button>
            }
          />
        ) : null}

        <div className="min-h-0 flex-1 overflow-hidden">
          {mobileTab === "chat" ? (
            activeDetail ? (
              <div className="h-full">
                <ThreadPane
                  rootId={activeDetail.plan.thread_root_id}
                  hideClose
                />
              </div>
            ) : (
              docPane
            )
          ) : mobileTab === "plan" ? (
            docPane
          ) : (
            <PlanSidebar
              plans={planList}
              attention={attentionList}
              selectedPlanId={selectedPlanId}
              onSelectPlan={selectPlan}
              onCreatePlan={() => setCreateOpen(true)}
            />
          )}
        </div>

        {!(fullscreen && mobileTab === "plan") ? (
          <nav
            aria-label={t("mobile.navLabel")}
            className="grid shrink-0 grid-cols-3 border-t border-border bg-surface"
          >
            <button
              type="button"
              onClick={() => setMobileTab("chat")}
              className={cn(
                "flex flex-col items-center gap-0.5 py-2 text-meta",
                mobileTab === "chat"
                  ? "font-semibold text-accent"
                  : "text-fg-muted",
              )}
            >
              <MessageSquare className="size-4" aria-hidden />
              <span>{t("tabs.chat")}</span>
            </button>
            <button
              type="button"
              onClick={() => setMobileTab("plan")}
              className={cn(
                "flex flex-col items-center gap-0.5 py-2 text-meta",
                mobileTab === "plan"
                  ? "font-semibold text-accent"
                  : "text-fg-muted",
              )}
            >
              <BookOpen className="size-4" aria-hidden />
              <span>{t("tabs.plan")}</span>
            </button>
            <button
              type="button"
              onClick={() => setMobileTab("attention")}
              className={cn(
                "flex flex-col items-center gap-0.5 py-2 text-meta",
                mobileTab === "attention"
                  ? "font-semibold text-accent"
                  : "text-fg-muted",
              )}
            >
              <div className="relative flex items-center gap-1">
                <Bell className="size-4" aria-hidden />
                {attentionList.length > 0 ? (
                  <Badge tone="warning">{attentionList.length}</Badge>
                ) : null}
              </div>
              <span>{t("tabs.attention")}</span>
            </button>
          </nav>
        ) : null}

        <CreatePlanDialog
          open={createOpen}
          onOpenChange={setCreateOpen}
          onCreated={handleCreated}
        />
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0">
      {sidebarOpen ? (
        <aside
          aria-label={t("sidebar.plans")}
          className="w-72 shrink-0 border-r border-border"
        >
          <PlanSidebar
            plans={planList}
            attention={attentionList}
            selectedPlanId={selectedPlanId}
            onSelectPlan={selectPlan}
            onCreatePlan={() => setCreateOpen(true)}
            onCollapse={() => setSidebarOpen(false)}
          />
        </aside>
      ) : (
        <div className="flex shrink-0 flex-col items-center gap-2 border-r border-border bg-surface p-2">
          <IconButton
            label={t("sidebar.expand")}
            icon={<PanelLeftOpen className="size-4" />}
            onClick={() => setSidebarOpen(true)}
          />
          {attentionList.length > 0 ? (
            <Badge tone="warning">{attentionList.length}</Badge>
          ) : null}
        </div>
      )}

      <div ref={splitRef} className="flex min-w-0 flex-1">
        {activeDetail ? (
          <>
            <section
              aria-label={t("paneTitles.conversation")}
              style={{ width: `${splitPct}%` }}
              className="flex min-w-0 shrink-0 flex-col overflow-hidden bg-surface"
            >
              <ThreadPane rootId={activeDetail.plan.thread_root_id} hideClose />
            </section>
            <div
              role="separator"
              aria-orientation="vertical"
              aria-label={t("resize")}
              aria-valuenow={Math.round(splitPct)}
              aria-valuemin={28}
              aria-valuemax={72}
              tabIndex={0}
              onPointerDown={startResize}
              onKeyDown={(e) => {
                if (e.key === "ArrowLeft")
                  setSplitPct((p) => Math.max(28, p - 4));
                if (e.key === "ArrowRight")
                  setSplitPct((p) => Math.min(72, p + 4));
              }}
              className="w-1 shrink-0 cursor-col-resize bg-border transition-colors hover:bg-accent focus-visible:bg-accent"
            />
            <section
              aria-label={t("paneTitles.document")}
              className="flex min-w-0 flex-1 flex-col overflow-hidden"
            >
              {docPane}
            </section>
          </>
        ) : (
          <div className="min-w-0 flex-1 overflow-y-auto">{docPane}</div>
        )}
      </div>

      <CreatePlanDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={handleCreated}
      />
    </div>
  );
}
