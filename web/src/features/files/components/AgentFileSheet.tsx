// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { RotateCw } from "lucide-react";
import { Button, Sheet } from "@/shared/ui";
import { useFetchedFile } from "../api";
import { FileViewer } from "./FileViewer";

/** Opens a repository file from an agent's workspace inside a Sheet at an optional line range. */
export function AgentFileSheet({
  agentId,
  channelId,
  handle,
  path,
  lines,
  onClose,
}: {
  agentId: string;
  channelId: string;
  handle: string;
  path: string | null;
  lines?: { start?: number | undefined; end?: number | undefined };
  onClose: () => void;
}) {
  const { t } = useTranslation("files");
  const [nonce, setNonce] = useState(0);
  const fetched = useFetchedFile(agentId, channelId, path, nonce);
  const name = path?.split("/").pop() ?? "";
  return (
    <Sheet open={path !== null} onOpenChange={(o) => !o && onClose()} title={name} description={path ?? undefined} closeLabel={t("common:close")}>
      <div className="-m-4 flex h-[calc(100dvh-5rem)] flex-col sm:h-[calc(100dvh-4.5rem)]">
        <div className="flex justify-end border-b border-border px-3 py-1">
          <Button size="sm" variant="ghost" icon={<RotateCw className="size-3.5" />} disabled={fetched.isFetching} onClick={() => setNonce((n) => n + 1)}>
            {t("refresh")}
          </Button>
        </div>
        <div className="min-h-0 flex-1">
          {path ? <FileViewer agentId={agentId} channelId={channelId} handle={handle} path={path} start={lines?.start} end={lines?.end} nonce={nonce} /> : null}
        </div>
      </div>
    </Sheet>
  );
}
