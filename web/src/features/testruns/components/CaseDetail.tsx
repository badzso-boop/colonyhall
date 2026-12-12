// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Copy, Download, FileArchive, FileCode2, Film, Image as ImageIcon } from "lucide-react";
import { Button, Lightbox, toast } from "@/shared/ui";
import type { TestCase } from "../api";
import { attachmentUrl, classifyAttachment, formatDuration, parseLocation, type CaseDiff } from "../model";

export interface CaseDetailProps {
  testCase: TestCase;
  diff?: CaseDiff;
  canOpenFile?: boolean;
  onOpenLocation?: (file: string, line?: number) => void;
}

export function CaseDetail({ testCase, diff, canOpenFile, onOpenLocation }: CaseDetailProps) {
  const { t } = useTranslation("testruns");
  const [lightboxIdx, setLightboxIdx] = useState<number | null>(null);

  const loc = useMemo(() => parseLocation(testCase.location), [testCase.location]);
  const images = useMemo(
    () =>
      testCase.attachments
        .filter((a) => classifyAttachment(a) === "image")
        .map((a) => ({ src: attachmentUrl(testCase.run_id, a.file_id), name: a.name })),
    [testCase.attachments, testCase.run_id],
  );
  const nonImages = useMemo(
    () => testCase.attachments.filter((a) => classifyAttachment(a) !== "image"),
    [testCase.attachments],
  );

  function copy(text: string, done: string) {
    void navigator.clipboard?.writeText(text).then(() => toast(done));
  }

  return (
    <div className="flex flex-col gap-3">
      {loc ? (
        <div className="flex flex-wrap items-center gap-2 text-meta">
          <span className="text-fg-subtle">{t("caseDetail.location")}:</span>
          {canOpenFile && onOpenLocation ? (
            <button
              type="button"
              onClick={() => onOpenLocation(loc.file, loc.line)}
              className="inline-flex items-center gap-1 rounded-full border border-border bg-surface px-2 py-0.5 font-mono text-accent-text hover:border-border-strong"
            >
              <FileCode2 className="size-3" aria-hidden />
              {testCase.location}
            </button>
          ) : (
            <button
              type="button"
              onClick={() => copy(testCase.location, t("caseDetail.locationCopied"))}
              title={t("caseDetail.copyLocation")}
              className="inline-flex items-center gap-1 rounded-full border border-border bg-surface px-2 py-0.5 font-mono text-fg hover:border-border-strong"
            >
              <FileCode2 className="size-3" aria-hidden />
              {testCase.location}
            </button>
          )}
          {diff?.prevDurationMs ? (
            <span className="text-fg-subtle">
              {t("caseDetail.previousDuration", { prev: formatDuration(diff.prevDurationMs) })}
            </span>
          ) : null}
        </div>
      ) : null}

      {testCase.message ? (
        <div className="flex flex-col gap-1">
          <div className="flex items-center justify-between gap-2">
            <span className="text-meta font-medium text-fg-muted">{t("caseDetail.output")}</span>
            <Button
              size="sm"
              variant="ghost"
              icon={<Copy className="size-3.5" />}
              onClick={() => copy(testCase.message, t("caseDetail.outputCopied"))}
            >
              {t("caseDetail.copyOutput")}
            </Button>
          </div>
          <pre className="max-h-64 overflow-auto rounded-md border border-border bg-terminal-bg p-3 font-mono text-meta leading-relaxed whitespace-pre-wrap text-terminal-fg">
            {testCase.message}
          </pre>
        </div>
      ) : null}

      {testCase.attachments.length > 0 ? (
        <div className="flex flex-col gap-2">
          <span className="text-meta font-medium text-fg-muted">{t("caseDetail.attachments")}</span>

          {images.length > 0 ? (
            <div className="flex flex-wrap gap-2">
              {images.map((img, i) => (
                <button
                  key={`${img.src}-${i}`}
                  type="button"
                  onClick={() => setLightboxIdx(i)}
                  className="group relative overflow-hidden rounded-md border border-border bg-surface-sunken text-left hover:border-border-strong"
                >
                  <img src={img.src} alt={img.name} className="h-28 w-44 object-cover" loading="lazy" />
                  <span className="flex items-center gap-1 px-2 py-1 text-meta text-fg-muted">
                    <ImageIcon className="size-3 shrink-0" aria-hidden />
                    <span className="truncate">{img.name}</span>
                  </span>
                </button>
              ))}
            </div>
          ) : null}

          {nonImages.map((att) => {
            const kind = classifyAttachment(att);
            const url = attachmentUrl(testCase.run_id, att.file_id);
            if (kind === "video") {
              return (
                <div key={att.file_id} className="flex flex-col gap-1 rounded-md border border-border bg-surface-sunken p-2">
                  <div className="flex items-center justify-between gap-2 text-meta">
                    <span className="flex items-center gap-1 font-medium text-fg">
                      <Film className="size-3.5" aria-hidden />
                      {att.name}
                    </span>
                    <a href={url} download={att.name} className="inline-flex items-center gap-1 text-accent-text hover:underline">
                      <Download className="size-3.5" aria-hidden />
                      {t("caseDetail.download")}
                    </a>
                  </div>
                  <video controls preload="metadata" src={url} className="max-h-64 w-full rounded bg-terminal-bg" />
                </div>
              );
            }
            return (
              <div key={att.file_id} className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-surface-sunken px-3 py-2 text-meta">
                <span className="flex items-center gap-1.5 font-medium text-fg">
                  <FileArchive className="size-4 text-fg-muted" aria-hidden />
                  <span>{att.name}</span>
                  {kind === "trace" ? <span className="text-fg-subtle">· {t("caseDetail.traceHint")}</span> : null}
                </span>
                <a href={url} download={att.name} className="inline-flex items-center gap-1 font-medium text-accent-text hover:underline">
                  <Download className="size-3.5" aria-hidden />
                  {kind === "trace" ? t("caseDetail.traceDownload") : t("caseDetail.download")}
                </a>
              </div>
            );
          })}
        </div>
      ) : null}

      {lightboxIdx !== null ? (
        <Lightbox
          images={images}
          start={lightboxIdx}
          onClose={() => setLightboxIdx(null)}
          labels={{
            close: t("common:close"),
            prev: t("common:back"),
            next: t("common:next"),
            download: t("caseDetail.download"),
          }}
        />
      ) : null}
    </div>
  );
}
