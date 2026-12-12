// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Plus, Trash2 } from "lucide-react";
import { Button, Dialog, Input, Select, Textarea, toast } from "@/shared/ui";
import {
  useReviewWorkItem,
  useTestWorkItem,
  type WorkFinding,
  type WorkItem,
} from "../api";

export interface WorkVerdictDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  item: WorkItem;
  mode: "review" | "test";
  initialPass: boolean;
}

function emptyFinding(): WorkFinding {
  return { severity: "blocking", reason: "", file: "", ref: "" };
}

/** Dialog for recording a manual F2 review or test verdict (pass or fail with findings). */
export function WorkVerdictDialog({
  open,
  onOpenChange,
  item,
  mode,
  initialPass,
}: WorkVerdictDialogProps) {
  const { t } = useTranslation("work");
  const review = useReviewWorkItem();
  const test = useTestWorkItem();
  const mut = mode === "review" ? review : test;

  const [note, setNote] = useState("");
  const [findings, setFindings] = useState<WorkFinding[]>(() =>
    initialPass ? [] : [emptyFinding()],
  );

  const hasBlocking = findings.some(
    (f) => f.severity === "blocking" && f.reason.trim().length > 0,
  );
  const canSubmit = initialPass || hasBlocking;

  function updateFinding(idx: number, patch: Partial<WorkFinding>) {
    setFindings((prev) =>
      prev.map((f, i) => (i === idx ? { ...f, ...patch } : f)),
    );
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!canSubmit) return;
    const cleaned: WorkFinding[] = findings
      .filter((f) => f.reason.trim().length > 0)
      .map((f) => ({
        severity: f.severity,
        reason: f.reason.trim(),
        file: f.file?.trim() || undefined,
        line: f.line && f.line > 0 ? f.line : undefined,
        ref: f.ref?.trim() || undefined,
      }));
    mut.mutate(
      {
        workItemId: item.id,
        body: {
          pass: initialPass,
          note: note.trim() || undefined,
          findings: cleaned.length > 0 ? cleaned : undefined,
        },
      },
      {
        onSuccess: () => {
          toast(t("verdict.savedToast"));
          setNote("");
          onOpenChange(false);
        },
        onError: (err) =>
          toast(err instanceof Error ? err.message : String(err), {
            tone: "danger",
          }),
      },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t(
        mode === "review" ? "verdict.reviewTitle" : "verdict.testTitle",
        { ref: item.ref },
      )}
      description={initialPass ? t("verdict.passHint") : t("verdict.failHint")}
      closeLabel={t("verdict.close")}
      size="lg"
      footer={
        <>
          <Button onClick={() => onOpenChange(false)}>
            {t("verdict.cancel")}
          </Button>
          <Button
            type="submit"
            form="work-verdict-form"
            variant={initialPass ? "primary" : "danger"}
            disabled={!canSubmit}
            loading={mut.isPending}
          >
            {initialPass ? t("verdict.submitPass") : t("verdict.submitFail")}
          </Button>
        </>
      }
    >
      <form
        id="work-verdict-form"
        onSubmit={submit}
        className="flex flex-col gap-3"
      >
        <label className="flex flex-col gap-1 text-meta">
          <span className="font-medium text-fg">{t("verdict.note")}</span>
          <Textarea
            rows={2}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
        </label>

        {!initialPass ? (
          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between">
              <span className="text-meta font-medium text-fg">
                {t("verdict.findings")}
              </span>
              <Button
                type="button"
                size="sm"
                icon={<Plus className="size-3.5" />}
                onClick={() => setFindings((p) => [...p, emptyFinding()])}
              >
                {t("verdict.addFinding")}
              </Button>
            </div>
            {findings.map((f, idx) => (
              <div
                key={idx}
                className="flex flex-col gap-2 rounded-md border border-border bg-surface-sunken p-2.5"
              >
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-[auto_1fr_5rem_auto]">
                  <Select
                    aria-label={t("verdict.severity.blocking")}
                    value={f.severity}
                    onChange={(e) =>
                      updateFinding(idx, {
                        severity: e.target.value as WorkFinding["severity"],
                      })
                    }
                  >
                    <option value="blocking">
                      {t("verdict.severity.blocking")}
                    </option>
                    <option value="suggested">
                      {t("verdict.severity.suggested")}
                    </option>
                  </Select>
                  <Input
                    aria-label={t("verdict.file")}
                    placeholder={t("verdict.file")}
                    value={f.file ?? ""}
                    onChange={(e) =>
                      updateFinding(idx, { file: e.target.value })
                    }
                  />
                  <Input
                    aria-label={t("verdict.line")}
                    type="number"
                    min={0}
                    placeholder={t("verdict.line")}
                    value={f.line ?? ""}
                    onChange={(e) =>
                      updateFinding(idx, {
                        line: e.target.value
                          ? Number(e.target.value)
                          : undefined,
                      })
                    }
                  />
                  {findings.length > 1 ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      icon={<Trash2 className="size-3.5" />}
                      onClick={() =>
                        setFindings((prev) => prev.filter((_, i) => i !== idx))
                      }
                    />
                  ) : null}
                </div>
                <Input
                  aria-label={t("verdict.ref")}
                  placeholder={t("verdict.ref")}
                  value={f.ref ?? ""}
                  onChange={(e) => updateFinding(idx, { ref: e.target.value })}
                />
                <Textarea
                  aria-label={t("verdict.reason")}
                  placeholder={t("verdict.reason")}
                  rows={2}
                  value={f.reason}
                  onChange={(e) =>
                    updateFinding(idx, { reason: e.target.value })
                  }
                  required={f.severity === "blocking"}
                />
              </div>
            ))}
          </div>
        ) : null}
      </form>
    </Dialog>
  );
}
