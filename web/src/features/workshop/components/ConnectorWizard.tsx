// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { CheckCircle2, ExternalLink, LogIn, Plug } from "lucide-react";
import { useActors } from "@/features/identity";
import type { Schemas } from "@/shared/api";
import { Badge, Button, Dialog, Input, Notice, Select } from "@/shared/ui";
import {
  useAddGrant,
  useCreateConnector,
  useStartConnectorOAuth,
  useTestConnector,
  useWorkshopCatalog,
  type CatalogEntry,
  type Connector,
  type TestConnectorResponse,
} from "../api";
import { slugFrom, validSlug, validURL } from "../model";
import { initialStdioState, StdioFields, stdioPayload } from "./StdioFields";

type Auth = Schemas["Connector"]["auth"];
type Kind = Schemas["Connector"]["kind"];
type Step = "choose" | "details" | "signin" | "grants" | "done";

/** Five-step wizard for adding a connector: choose, details & test, sign in (OAuth), grants, done. */
export function ConnectorWizard({
  secretsAvailable,
  oauthAvailable,
  onClose,
}: {
  secretsAvailable: boolean;
  oauthAvailable: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation("workshop");
  const catalog = useWorkshopCatalog();
  const actors = useActors();
  const testConn = useTestConnector();
  const create = useCreateConnector();
  const startOAuth = useStartConnectorOAuth();
  const addGrant = useAddGrant();

  const [step, setStep] = useState<Step>("choose");
  const [title, setTitle] = useState("");
  const [slug, setSlug] = useState("");
  const [slugTouched, setSlugTouched] = useState(false);
  const [kind, setKind] = useState<Kind>("mcp");
  const [url, setUrl] = useState("");
  const [auth, setAuth] = useState<Auth>("none");
  const [header, setHeader] = useState("");
  const [secret, setSecret] = useState("");
  const [oauthClientId, setOauthClientId] = useState("");
  const [oauthClientSecret, setOauthClientSecret] = useState("");
  const [oauthScopes, setOauthScopes] = useState("");
  const [stdio, setStdio] = useState(() => initialStdioState(null));
  const [tried, setTried] = useState(false);
  const [testResult, setTestResult] = useState<TestConnectorResponse | null>(null);
  const [saveAnyway, setSaveAnyway] = useState(false);
  const [created, setCreated] = useState<Connector | null>(null);
  const [selectedAgents, setSelectedAgents] = useState<string[]>([]);
  const [grantError, setGrantError] = useState<string | null>(null);
  const [granting, setGranting] = useState(false);

  const shownSlug = slugTouched ? slug : slugFrom(title);
  const slugOK = validSlug(shownSlug);
  const isStdio = kind === "stdio";
  const urlOK = isStdio || validURL(url);
  const stdioOK = !isStdio || (Boolean(stdio.hostId) && Boolean(stdio.command.trim()));
  const titleOK = title.trim().length > 0 && title.length <= 80;
  const needsSecret = !isStdio && auth !== "none" && auth !== "oauth";
  const secretOK = !needsSecret || secret.length > 0;
  const needsTest = kind === "mcp" && auth !== "oauth";
  const canSave = !needsTest || Boolean(testResult?.ok) || saveAnyway;

  const clearTest = () => setTestResult(null);

  const pickCustom = () => {
    setTitle("");
    setSlug("");
    setSlugTouched(false);
    setKind("mcp");
    setUrl("");
    setAuth("none");
    setHeader("");
    setSecret("");
    setOauthClientId("");
    setOauthClientSecret("");
    setOauthScopes("");
    setTestResult(null);
    setSaveAnyway(false);
    setStep("details");
  };

  const pickEntry = (e: CatalogEntry) => {
    setTitle(e.title);
    setSlug(e.id);
    setSlugTouched(true);
    setKind("mcp");
    setUrl(e.url);
    setAuth(e.auth === "oauth" && !oauthAvailable ? "bearer" : e.auth);
    setHeader("");
    setSecret("");
    setOauthClientId("");
    setOauthClientSecret("");
    setOauthScopes(e.default_scopes ?? "");
    setTestResult(null);
    setSaveAnyway(false);
    setStep("details");
  };

  const runTest = () => {
    setTried(true);
    if (kind === "stdio" || !urlOK || !secretOK) return;
    testConn.mutate(
      {
        kind,
        base_url: url.trim(),
        auth,
        ...(auth === "header" ? { header_name: header.trim() } : {}),
        ...(secret ? { secret } : {}),
      },
      { onSuccess: (res) => setTestResult(res) },
    );
  };

  const saveConnector = () => {
    setTried(true);
    if (!slugOK || !urlOK || !stdioOK || !titleOK || !secretOK || !canSave) return;
    const body = isStdio
      ? {
          slug: shownSlug,
          kind,
          title: title.trim(),
          auth: "none" as const,
          ...stdioPayload(stdio),
        }
      : {
          slug: shownSlug,
          kind,
          title: title.trim(),
          base_url: url.trim(),
          auth,
          ...(auth === "header" ? { header_name: header.trim() } : {}),
          ...(auth !== "oauth" && secret ? { secret } : {}),
          ...(auth === "oauth" && oauthClientId.trim()
            ? { oauth_client_id: oauthClientId.trim() }
            : {}),
          ...(auth === "oauth" && oauthClientSecret
            ? { oauth_client_secret: oauthClientSecret }
            : {}),
          ...(auth === "oauth" && oauthScopes.trim()
            ? { oauth_scopes: oauthScopes.trim() }
            : {}),
        };
    create.mutate(body, {
      onSuccess: (conn) => {
        setCreated(conn);
        setStep(!isStdio && auth === "oauth" ? "signin" : "grants");
      },
    });
  };

  const toggleAgent = (id: string) =>
    setSelectedAgents((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );

  const finishGrants = async () => {
    if (!created) return;
    setGrantError(null);
    setGranting(true);
    try {
      for (const agentId of selectedAgents) {
        await addGrant.mutateAsync({
          agent_id: agentId,
          target_kind: "connector",
          target_id: created.id,
        });
      }
      setStep("done");
    } catch (e) {
      setGrantError(e instanceof Error ? e.message : String(e));
    } finally {
      setGranting(false);
    }
  };

  const agents = [...(actors.data?.values() ?? [])].filter(
    (a) => a.kind === "agent" && !a.archived_at,
  );
  const shownTools =
    created && created.tools.length > 0
      ? created.tools
      : (testResult?.tools ?? []);

  const footer = (() => {
    switch (step) {
      case "choose":
        return (
          <Button variant="ghost" onClick={onClose}>
            {t("dialog.cancel")}
          </Button>
        );
      case "details":
        return (
          <>
            <Button variant="ghost" onClick={() => setStep("choose")}>
              {t("wizard.back")}
            </Button>
            <Button
              variant="primary"
              loading={create.isPending}
              disabled={!canSave}
              onClick={saveConnector}
            >
              {auth === "oauth"
                ? t("wizard.saveAndSignIn")
                : t("wizard.saveAndContinue")}
            </Button>
          </>
        );
      case "signin":
        return (
          <>
            <Button variant="ghost" onClick={() => setStep("grants")}>
              {t("wizard.continueToAgents")}
            </Button>
            <Button
              variant="primary"
              icon={<LogIn className="size-4" />}
              loading={startOAuth.isPending}
              disabled={!created || !oauthAvailable}
              onClick={() => {
                if (!created) return;
                startOAuth.mutate(created.id, {
                  onSuccess: (res) => window.location.assign(res.authorize_url),
                });
              }}
            >
              {t("connectors.signIn")}
            </Button>
          </>
        );
      case "grants":
        return (
          <>
            <Button variant="ghost" onClick={() => setStep("done")}>
              {t("wizard.skipGrants")}
            </Button>
            <Button
              variant="primary"
              loading={granting}
              onClick={() => void finishGrants()}
            >
              {t("wizard.grantAndFinish")}
            </Button>
          </>
        );
      case "done":
        return (
          <Button variant="primary" onClick={onClose}>
            {t("wizard.doneButton")}
          </Button>
        );
    }
  })();

  return (
    <Dialog
      open
      size="lg"
      onOpenChange={(o) => !o && onClose()}
      title={t(`wizard.steps.${step}`)}
      closeLabel={t("close")}
      footer={footer}
    >
      {step === "choose" ? (
        <div className="flex flex-col gap-2">
          <p className="text-ui text-fg-muted">{t("wizard.chooseIntro")}</p>
          <button
            type="button"
            onClick={pickCustom}
            className="flex items-start gap-3 rounded-lg border border-border bg-surface p-3 text-left hover:border-border-strong"
          >
            <Plug className="mt-0.5 size-4 shrink-0 text-fg-subtle" />
            <span className="min-w-0 flex-1">
              <span className="block font-semibold">
                {t("wizard.customTitle")}
              </span>
              <span className="block text-meta text-fg-muted">
                {t("wizard.customBody")}
              </span>
            </span>
          </button>
          {(catalog.data ?? []).map((entry) => (
            <div
              key={entry.id}
              className="flex items-start gap-2 rounded-lg border border-border bg-surface p-3 hover:border-border-strong"
            >
              <button
                type="button"
                onClick={() => pickEntry(entry)}
                className="min-w-0 flex-1 text-left"
              >
                <span className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold">{entry.title}</span>
                  <Badge tone="neutral">
                    {entry.auth === "oauth"
                      ? t("dialog.authOAuth")
                      : t("dialog.authBearer")}
                  </Badge>
                </span>
                <span className="mt-0.5 block text-meta text-fg-muted">
                  {t(entry.description_key)}
                </span>
                <code className="mt-0.5 block truncate font-mono text-meta text-fg-subtle">
                  {entry.url}
                </code>
              </button>
              <a
                href={entry.docs_url}
                target="_blank"
                rel="noreferrer"
                className="inline-flex shrink-0 items-center gap-1 text-meta text-fg-muted hover:text-fg"
              >
                {t("wizard.docs")}
                <ExternalLink className="size-3.5" />
              </a>
            </div>
          ))}
        </div>
      ) : null}

      {step === "details" ? (
        <form
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            saveConnector();
          }}
        >
          {create.error ? (
            <Notice tone="danger">{create.error.message}</Notice>
          ) : null}
          {testConn.error ? (
            <Notice tone="danger">{testConn.error.message}</Notice>
          ) : null}
          <label className="flex flex-col gap-1 text-ui">
            <span className="font-medium">{t("dialog.name")}</span>
            <Input
              value={title}
              autoFocus
              maxLength={80}
              onChange={(e) => setTitle(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1 text-ui">
            <span className="font-medium">{t("dialog.slug")}</span>
            <Input
              value={shownSlug}
              maxLength={16}
              className="font-mono"
              onChange={(e) => {
                setSlugTouched(true);
                setSlug(e.target.value);
              }}
            />
            <span
              className={
                tried && !slugOK
                  ? "text-meta text-danger"
                  : "text-meta text-fg-muted"
              }
            >
              {tried && !slugOK
                ? t("dialog.slugBad")
                : t("dialog.slugHint", { slug: shownSlug || "…" })}
            </span>
          </label>
          <label className="flex flex-col gap-1 text-ui">
            <span className="font-medium">{t("dialog.kind")}</span>
            <Select
              value={kind}
              onChange={(e) => {
                setKind(e.target.value as Kind);
                clearTest();
              }}
            >
              <option value="mcp">{t("connectors.kind.mcp")}</option>
              <option value="stdio">{t("connectors.kind.stdio")}</option>
              <option value="http">{t("connectors.kind.http")}</option>
            </Select>
          </label>
          {isStdio ? (
            <StdioFields
              value={stdio}
              onChange={setStdio}
              tried={tried}
              secretsAvailable={secretsAvailable}
            />
          ) : (
            <>
              <label className="flex flex-col gap-1 text-ui">
                <span className="font-medium">{t("dialog.url")}</span>
                <Input
                  value={url}
                  inputMode="url"
                  placeholder="https://mcp.example.com/mcp"
                  className="font-mono"
                  onChange={(e) => {
                    setUrl(e.target.value);
                    clearTest();
                  }}
                />
                <span
                  className={
                    tried && !urlOK
                      ? "text-meta text-danger"
                      : "text-meta text-fg-muted"
                  }
                >
                  {tried && !urlOK ? t("dialog.urlBad") : t("dialog.urlHint")}
                </span>
              </label>
              <label className="flex flex-col gap-1 text-ui">
                <span className="font-medium">{t("dialog.auth")}</span>
                <Select
                  value={auth}
                  onChange={(e) => {
                    setAuth(e.target.value as Auth);
                    clearTest();
                  }}
                >
                  <option value="none">{t("dialog.authNone")}</option>
                  <option value="bearer" disabled={!secretsAvailable}>
                    {t("dialog.authBearer")}
                  </option>
                  <option value="header" disabled={!secretsAvailable}>
                    {t("dialog.authHeader")}
                  </option>
                  <option value="basic" disabled={!secretsAvailable}>
                    {t("dialog.authBasic")}
                  </option>
                  <option value="oauth" disabled={!oauthAvailable}>
                    {t("dialog.authOAuth")}
                  </option>
                </Select>
                {!oauthAvailable ? (
                  <span className="text-meta text-fg-muted">
                    {t("dialog.oauthUnavailable")}
                  </span>
                ) : null}
              </label>
              {auth === "oauth" ? (
                <>
                  <Notice tone="info">{t("wizard.oauthTestNote")}</Notice>
                  <label className="flex flex-col gap-1 text-ui">
                    <span className="font-medium">
                      {t("dialog.oauthClientId")}
                    </span>
                    <Input
                      value={oauthClientId}
                      maxLength={500}
                      placeholder={t("dialog.oauthAutoPlaceholder")}
                      className="font-mono"
                      onChange={(e) => setOauthClientId(e.target.value)}
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-ui">
                    <span className="font-medium">
                      {t("dialog.oauthClientSecret")}
                    </span>
                    <Input
                      type="password"
                      autoComplete="new-password"
                      value={oauthClientSecret}
                      maxLength={8192}
                      placeholder={t("dialog.oauthAutoPlaceholder")}
                      onChange={(e) => setOauthClientSecret(e.target.value)}
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-ui">
                    <span className="font-medium">
                      {t("dialog.oauthScopes")}
                    </span>
                    <Input
                      value={oauthScopes}
                      maxLength={500}
                      placeholder={t("dialog.oauthScopesPlaceholder")}
                      className="font-mono"
                      onChange={(e) => setOauthScopes(e.target.value)}
                    />
                  </label>
                </>
              ) : null}
              {auth === "header" ? (
                <label className="flex flex-col gap-1 text-ui">
                  <span className="font-medium">{t("dialog.header")}</span>
                  <Input
                    value={header}
                    maxLength={64}
                    placeholder="X-Api-Key"
                    className="font-mono"
                    onChange={(e) => {
                      setHeader(e.target.value);
                      clearTest();
                    }}
                  />
                </label>
              ) : null}
              {auth !== "none" && auth !== "oauth" ? (
                <label className="flex flex-col gap-1 text-ui">
                  <span className="font-medium">{t("dialog.secret")}</span>
                  <Input
                    type="password"
                    autoComplete="new-password"
                    value={secret}
                    maxLength={8192}
                    placeholder={auth === "basic" ? t("dialog.secretBasic") : ""}
                    onChange={(e) => {
                      setSecret(e.target.value);
                      clearTest();
                    }}
                  />
                  <span
                    className={
                      tried && !secretOK
                        ? "text-meta text-danger"
                        : "text-meta text-fg-muted"
                    }
                  >
                    {t("dialog.secretHint")}
                  </span>
                </label>
              ) : null}
            </>
          )}
          {needsTest ? (
            <div className="flex flex-col gap-2 rounded-md border border-border p-3">
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  loading={testConn.isPending}
                  onClick={runTest}
                >
                  {t("wizard.testButton")}
                </Button>
                <label className="ml-auto flex items-center gap-2 text-meta text-fg-muted">
                  <input
                    type="checkbox"
                    checked={saveAnyway}
                    onChange={(e) => setSaveAnyway(e.target.checked)}
                  />
                  {t("wizard.saveAnyway")}
                </label>
              </div>
              {testResult ? (
                testResult.ok ? (
                  <Notice tone="info">
                    {t("wizard.testOk", { count: testResult.tools.length })}
                  </Notice>
                ) : (
                  <Notice tone="danger">
                    {testResult.error ?? t("wizard.testFailed")}
                  </Notice>
                )
              ) : null}
            </div>
          ) : null}
          <button type="submit" hidden />
        </form>
      ) : null}

      {step === "signin" ? (
        <div className="flex flex-col gap-3">
          {startOAuth.error ? (
            <Notice tone="danger">{startOAuth.error.message}</Notice>
          ) : null}
          <p className="text-ui">
            {t("wizard.signInBody", { name: created?.title ?? title })}
          </p>
        </div>
      ) : null}

      {step === "grants" ? (
        <div className="flex flex-col gap-3">
          {grantError ? <Notice tone="danger">{grantError}</Notice> : null}
          <p className="text-ui text-fg-muted">{t("wizard.grantsIntro")}</p>
          {agents.length === 0 ? (
            <p className="text-meta text-fg-muted">{t("grants.noAgents")}</p>
          ) : (
            <ul className="flex flex-col divide-y divide-border rounded-md border border-border">
              {agents.map((a) => (
                <li key={a.id} className="px-3 py-2">
                  <label className="flex cursor-pointer items-center gap-2 text-ui">
                    <input
                      type="checkbox"
                      checked={selectedAgents.includes(a.id)}
                      onChange={() => toggleAgent(a.id)}
                    />
                    <span className="font-medium">@{a.handle}</span>
                    {a.display_name ? (
                      <span className="text-meta text-fg-muted">
                        {a.display_name}
                      </span>
                    ) : null}
                  </label>
                </li>
              ))}
            </ul>
          )}
        </div>
      ) : null}

      {step === "done" ? (
        <div className="flex flex-col gap-3">
          <div className="flex items-center gap-2 text-ui font-semibold">
            <CheckCircle2 className="size-5 text-success" />
            <span>
              {t("wizard.doneSummary", { name: created?.title ?? title })}
            </span>
          </div>
          {shownTools.length === 0 ? (
            <p className="text-meta text-fg-muted">{t("connectors.noTools")}</p>
          ) : (
            <ul className="flex flex-col divide-y divide-border rounded-md border border-border">
              {shownTools.map((tool) => (
                <li key={tool.name} className="px-3 py-1.5 text-ui">
                  <code className="font-mono text-meta">
                    {created?.slug ?? shownSlug}__{tool.name}
                  </code>
                  {tool.description ? (
                    <span className="block text-meta text-fg-muted">
                      {tool.description}
                    </span>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </div>
      ) : null}
    </Dialog>
  );
}
