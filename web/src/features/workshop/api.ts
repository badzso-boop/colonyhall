// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError, getCsrfToken, unwrap, type Problem, type Schemas } from "@/shared/api";

export type Connector = Schemas["Connector"];
export type ConnectorVersion = Schemas["ConnectorVersion"];
export type InspectArchiveResponse = Schemas["InspectArchiveResponse"];
export type CatalogEntry = Schemas["CatalogEntry"];
export type TestConnectorResponse = Schemas["TestConnectorResponse"];
export type ToolGrant = Schemas["ToolGrant"];
export type ToolCall = Schemas["ToolCallEntry"];
export type ToolRisk = Schemas["ToolRisk"];

export const workshopKeys = {
  catalog: ["workshop", "catalog"] as const,
  connectors: ["workshop", "connectors"] as const,
  connectorVersions: (id: string) => ["workshop", "connector-versions", id] as const,
  grants: ["workshop", "grants"] as const,
  calls: (targetId: string) => ["workshop", "calls", targetId] as const,
};

export function useWorkshopCatalog(enabled = true) {
  return useQuery({
    queryKey: workshopKeys.catalog,
    enabled,
    queryFn: async () => unwrap(await api.GET("/workshop/catalog")).entries,
  });
}

export function useTestConnector() {
  return useMutation({
    mutationFn: async (body: Schemas["TestConnectorRequest"]) =>
      unwrap(await api.POST("/workshop/connectors/test", { body })),
  });
}

/** The workspace's connectors (owner and admins; round 56a). */
export function useConnectors(enabled = true) {
  return useQuery({
    queryKey: workshopKeys.connectors,
    enabled,
    queryFn: async () => unwrap(await api.GET("/workshop/connectors")),
  });
}

function useInvalidate() {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: ["workshop"] });
}

export function useCreateConnector() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (body: Schemas["CreateConnectorRequest"]) =>
      unwrap(await api.POST("/workshop/connectors", { body })),
    onSuccess: done,
  });
}

export function useUpdateConnector(id: string) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (body: Schemas["UpdateConnectorRequest"]) =>
      unwrap(
        await api.PATCH("/workshop/connectors/{connectorId}", {
          params: { path: { connectorId: id } },
          body,
        }),
      ),
    onSuccess: done,
  });
}

export function useDeleteConnector() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.DELETE("/workshop/connectors/{connectorId}", {
          params: { path: { connectorId: id } },
        }),
      ),
    onSuccess: done,
  });
}

export function useRefreshConnector() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.POST("/workshop/connectors/{connectorId}/refresh", {
          params: { path: { connectorId: id } },
        }),
      ),
    onSuccess: done,
  });
}

export function useStartConnectorOAuth() {
  return useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.POST("/workshop/connectors/{connectorId}/oauth/start", {
          params: { path: { connectorId: id } },
        }),
      ),
  });
}

async function postForm<T>(path: string, form: FormData): Promise<T> {
  const csrf = getCsrfToken();
  const res = await fetch(`${globalThis.location?.origin ?? ""}/api/v1${path}`, {
    method: "POST",
    credentials: "same-origin",
    headers: csrf ? { "X-CSRF-Token": csrf } : {},
    body: form,
  });
  const text = await res.text();
  let parsed: unknown;
  try {
    parsed = text ? JSON.parse(text) : undefined;
  } catch {
    parsed = undefined;
  }
  if (!res.ok) {
    throw new ApiError(res.status, parsed as Problem | undefined);
  }
  return parsed as T;
}

export function useInspectConnectorArchive() {
  return useMutation({
    mutationFn: async (file: File) => {
      const form = new FormData();
      form.append("file", file);
      return postForm<InspectArchiveResponse>("/workshop/connectors/inspect-archive", form);
    },
  });
}

export function useConnectorVersions(connectorId: string, enabled = true) {
  return useQuery({
    queryKey: workshopKeys.connectorVersions(connectorId),
    enabled: enabled && Boolean(connectorId),
    queryFn: async () =>
      unwrap(
        await api.GET("/workshop/connectors/{connectorId}/versions", {
          params: { path: { connectorId } },
        }),
      ).versions,
  });
}

export interface UploadConnectorVersionInput {
  connectorId: string;
  sourceKind: "archive" | "git";
  file?: File | null;
  gitUrl?: string;
  gitRef?: string;
  runtime: "node" | "python";
  installCommand?: string;
  buildCommand?: string;
  startCommand: string;
  startArgs: string[];
  acceptRisk: boolean;
}

export function useCreateConnectorVersion() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (input: UploadConnectorVersionInput) => {
      if (input.sourceKind === "archive" && input.file) {
        const form = new FormData();
        form.append("file", input.file);
        form.append("source_kind", "archive");
        form.append("runtime", input.runtime);
        if (input.installCommand) form.append("install_command", input.installCommand);
        if (input.buildCommand) form.append("build_command", input.buildCommand);
        form.append("start_command", input.startCommand);
        form.append("start_args", JSON.stringify(input.startArgs));
        form.append("accept_risk", input.acceptRisk ? "true" : "false");
        return postForm<ConnectorVersion>(`/workshop/connectors/${input.connectorId}/versions`, form);
      }
      return unwrap(
        await api.POST("/workshop/connectors/{connectorId}/versions", {
          params: { path: { connectorId: input.connectorId } },
          body: {
            source_kind: input.sourceKind,
            ...(input.gitUrl ? { git_url: input.gitUrl } : {}),
            ...(input.gitRef ? { git_ref: input.gitRef } : {}),
            runtime: input.runtime,
            ...(input.installCommand ? { install_command: input.installCommand } : {}),
            ...(input.buildCommand ? { build_command: input.buildCommand } : {}),
            start_command: input.startCommand,
            start_args: input.startArgs,
            accept_risk: input.acceptRisk,
          },
        }),
      );
    },
    onSuccess: done,
  });
}

export function useActivateConnectorVersion() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async ({
      connectorId,
      version,
      acceptRisk,
    }: {
      connectorId: string;
      version: number;
      acceptRisk?: boolean;
    }) =>
      unwrap(
        await api.POST("/workshop/connectors/{connectorId}/versions/{version}/activate", {
          params: { path: { connectorId, version } },
          body: { accept_risk: Boolean(acceptRisk) },
        }),
      ),
    onSuccess: done,
  });
}

export function useSetApprovalOff() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async ({ id, off }: { id: string; off: boolean }) =>
      unwrap(
        await api.PUT("/workshop/connectors/{connectorId}/approval", {
          params: { path: { connectorId: id } },
          body: { approval_off: off },
        }),
      ),
    onSuccess: done,
  });
}

export function useSetToolRisk() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async ({
      id,
      tool,
      risk,
    }: {
      id: string;
      tool: string;
      risk: Schemas["ToolRiskRequest"]["risk"];
    }) =>
      unwrap(
        await api.PUT("/workshop/connectors/{connectorId}/tools/{tool}/risk", {
          params: { path: { connectorId: id, tool } },
          body: { risk },
        }),
      ),
    onSuccess: done,
  });
}

export function useGrants(enabled = true) {
  return useQuery({
    queryKey: workshopKeys.grants,
    enabled,
    queryFn: async () => unwrap(await api.GET("/workshop/grants")).grants,
  });
}

export function useAddGrant() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (body: Schemas["AddToolGrantRequest"]) =>
      unwrap(await api.POST("/workshop/grants", { body })),
    onSuccess: done,
  });
}

export function useRevokeGrant() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.DELETE("/workshop/grants/{grantId}", {
          params: { path: { grantId: id } },
        }),
      ),
    onSuccess: done,
  });
}

export function useToolCalls(targetId: string, enabled = true) {
  return useQuery({
    queryKey: workshopKeys.calls(targetId),
    enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/workshop/calls", {
          params: {
            query: { limit: 100, ...(targetId ? { target_id: targetId } : {}) },
          },
        }),
      ).calls,
  });
}

export type Extension = Schemas["Extension"];
export type ExtensionVersion = Schemas["ExtensionVersion"];
export type ExtensionDiff = Schemas["ExtensionDiff"];

export const extensionKeys = {
  list: ["workshop", "extensions"] as const,
  version: (id: string, v: number) =>
    ["workshop", "extensions", id, v] as const,
};

export function useExtensions(enabled = true) {
  return useQuery({
    queryKey: extensionKeys.list,
    enabled,
    queryFn: async () => unwrap(await api.GET("/workshop/extensions")),
  });
}

export function useExtensionVersion(
  id: string,
  version: number,
  enabled = true,
) {
  return useQuery({
    queryKey: extensionKeys.version(id, version),
    enabled: enabled && version > 0,
    queryFn: async () =>
      unwrap(
        await api.GET("/workshop/extensions/{extensionId}/versions/{version}", {
          params: { path: { extensionId: id, version } },
        }),
      ),
  });
}

export function useCreateExtension() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (body: Schemas["CreateExtensionRequest"]) =>
      unwrap(await api.POST("/workshop/extensions", { body })),
    onSuccess: done,
  });
}

export function useAddVersion(id: string) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (body: Schemas["AddExtensionVersionRequest"]) =>
      unwrap(
        await api.POST("/workshop/extensions/{extensionId}/versions", {
          params: { path: { extensionId: id } },
          body,
        }),
      ),
    onSuccess: done,
  });
}

export function useApproveVersion(id: string) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (version: number) =>
      unwrap(
        await api.POST(
          "/workshop/extensions/{extensionId}/versions/{version}/approve",
          { params: { path: { extensionId: id, version } } },
        ),
      ),
    onSuccess: done,
  });
}

export function useTestTool(id: string) {
  return useMutation({
    mutationFn: async ({
      version,
      tool,
      input,
    }: {
      version: number;
      tool: string;
      input: Record<string, unknown>;
    }) =>
      unwrap(
        await api.POST(
          "/workshop/extensions/{extensionId}/versions/{version}/test",
          {
            params: { path: { extensionId: id, version } },
            body: { tool, input },
          },
        ),
      ),
  });
}

export function useRollback(id: string) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (version: number) =>
      unwrap(
        await api.POST("/workshop/extensions/{extensionId}/rollback", {
          params: { path: { extensionId: id } },
          body: { version },
        }),
      ),
    onSuccess: done,
  });
}

export function useSetExtensionEnabled(id: string) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (enabled: boolean) =>
      unwrap(
        await api.PUT("/workshop/extensions/{extensionId}/enabled", {
          params: { path: { extensionId: id } },
          body: { enabled },
        }),
      ),
    onSuccess: done,
  });
}

export function useSetExtensionApprovalOff(id: string) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (off: boolean) =>
      unwrap(
        await api.PUT("/workshop/extensions/{extensionId}/approval", {
          params: { path: { extensionId: id } },
          body: { approval_off: off },
        }),
      ),
    onSuccess: done,
  });
}

export function useTakeOver(id: string) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async () =>
      unwrap(
        await api.POST("/workshop/extensions/{extensionId}/take-over", {
          params: { path: { extensionId: id } },
        }),
      ),
    onSuccess: done,
  });
}

export function useDeleteExtension() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (id: string) =>
      unwrap(
        await api.DELETE("/workshop/extensions/{extensionId}", {
          params: { path: { extensionId: id } },
        }),
      ),
    onSuccess: done,
  });
}

export function useRoutines(id: string, enabled = true) {
  return useQuery({
    queryKey: ["workshop", "extensions", id, "routines"] as const,
    enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/workshop/extensions/{extensionId}/routines", {
          params: { path: { extensionId: id } },
        }),
      ),
  });
}

export function useCreateWebhook(id: string) {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (routine: string) =>
      unwrap(
        await api.POST(
          "/workshop/extensions/{extensionId}/routines/{routine}/webhook",
          { params: { path: { extensionId: id, routine } } },
        ),
      ),
    onSuccess: done,
  });
}

export type Bundle = Schemas["ExtensionBundle"];

export async function exportExtension(id: string): Promise<Bundle> {
  return unwrap(
    await api.GET("/workshop/extensions/{extensionId}/export", {
      params: { path: { extensionId: id } },
    }),
  );
}

export function useImportExtension() {
  const done = useInvalidate();
  return useMutation({
    mutationFn: async (body: Schemas["ImportExtensionRequest"]) =>
      unwrap(await api.POST("/workshop/extensions/import", { body })),
    onSuccess: done,
  });
}
