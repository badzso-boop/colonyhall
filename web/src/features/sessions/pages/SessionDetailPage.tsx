// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router";
import { ArrowLeft, Layers } from "lucide-react";
import { EmptyState, PageHeader } from "@/shared/ui";
import { usePanes } from "@/shared/panes";
import { SessionDetailView } from "../components/SessionDetailView";

export default function SessionDetailPage() {
  const { sessionId = "" } = useParams();
  const { t } = useTranslation("sessions");
  const [, dispatch] = usePanes();
  const navigate = useNavigate();

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        icon={<Layers className="size-5" />}
        title={t("title")}
        actions={
          <Link to="/admin/audit/sessions" className="inline-flex items-center gap-1 text-ui text-accent-text hover:underline">
            <ArrowLeft aria-hidden className="size-4" />
            {t("backToList")}
          </Link>
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        <div className="mx-auto max-w-4xl">
          {sessionId ? (
            <SessionDetailView
              sessionId={sessionId}
              onOpenThread={(rootId) => {
                dispatch({ type: "openThread", rootId });
                void navigate(`/?thread=${encodeURIComponent(rootId)}`);
              }}
            />
          ) : (
            <EmptyState title={t("notFound")} />
          )}
        </div>
      </div>
    </div>
  );
}
