// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, unwrap, type Schemas } from "@/shared/api";

export type Project = Schemas["Project"];
export type RulesVersion = Schemas["ProjectRulesVersion"];
export type RulesSection = Schemas["ProjectRulesSection"];
export type Environment = Schemas["ProjectEnvironment"];
export type EnvironmentInput = Schemas["ProjectEnvironmentInput"];
export type TestSuite = Schemas["ProjectTestSuite"];
export type RulesProposal = Schemas["ProjectRulesProposal"];
export type CreateProject = Schemas["CreateProjectRequest"];
export type UpdateProject = Schemas["UpdateProjectRequest"];
export type DeployRequest = Schemas["DeployRequest"];
export type DeployRunLog = Schemas["DeployRunLog"];
export type CreateDeployRequest = Schemas["CreateDeployRequest"];

export const projectKeys = {
  all: ["projects"] as const,
  list: (archived: boolean) => ["projects", "list", archived] as const,
  one: (id: string) => ["projects", "one", id] as const,
  rules: (id: string) => ["projects", "rules", id] as const,
  versions: (id: string) => ["projects", "versions", id] as const,
  proposals: (id: string) => ["projects", "proposals", id] as const,
  locations: (id: string) => ["projects", "locations", id] as const,
  environments: (id: string) => ["projects", "environments", id] as const,
  suites: (id: string) => ["projects", "suites", id] as const,
  deploys: (id: string) => ["projects", "deploys", id] as const,
  deployLogs: (deployId: string) => ["projects", "deployLogs", deployId] as const,
};

const path = (projectId: string) => ({ params: { path: { projectId } } });

export function useProjects(archived: boolean, enabled = true) {
  return useQuery({
    queryKey: projectKeys.list(archived),
    enabled,
    queryFn: async () =>
      unwrap(await api.GET("/projects", { params: { query: { archived } } }))
        .projects,
  });
}

export function useProject(id: string, enabled = true) {
  return useQuery({
    queryKey: projectKeys.one(id),
    enabled: Boolean(id) && enabled,
    queryFn: async () =>
      unwrap(await api.GET("/projects/{projectId}", path(id))),
  });
}

/** The latest rules; null while the project has none (the server answers 404). */
export function useRules(id: string) {
  return useQuery({
    queryKey: projectKeys.rules(id),
    queryFn: async () => {
      const res = await api.GET("/projects/{projectId}/rules", path(id));
      if (res.response.status === 404) return null;
      return unwrap(res);
    },
  });
}

export function useRulesVersions(id: string, enabled = true) {
  return useQuery({
    queryKey: projectKeys.versions(id),
    enabled,
    queryFn: async () =>
      unwrap(await api.GET("/projects/{projectId}/rules/versions", path(id)))
        .versions,
  });
}

/** The open rules proposals (part 15), newest first. */
export function useRulesProposals(id: string, enabled = true) {
  return useQuery({
    queryKey: projectKeys.proposals(id),
    enabled,
    queryFn: async () =>
      unwrap(
        await api.GET("/projects/{projectId}/rules/proposals", {
          params: { path: { projectId: id }, query: { status: "open" } },
        }),
      ).proposals,
  });
}

/** Accepts (a new rules version) or rejects an open proposal; note is optional. */
export function useDecideProposal(id: string) {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async ({
      proposalId,
      accept,
      note,
    }: {
      proposalId: string;
      accept: boolean;
      note?: string;
    }) => {
      const params = { path: { projectId: id, proposalId } };
      const body = note ? { note } : {};
      if (accept)
        unwrap(
          await api.POST(
            "/projects/{projectId}/rules/proposals/{proposalId}/accept",
            { params, body },
          ),
        );
      else
        unwrap(
          await api.POST(
            "/projects/{projectId}/rules/proposals/{proposalId}/reject",
            { params, body },
          ),
        );
    },
    onSettled: done,
  });
}

/** Opens the DM with the steward and, when text is given, sends it; returns the DM's id. */
export function useAskSteward() {
  return useMutation({
    mutationFn: async ({
      stewardId,
      text,
    }: {
      stewardId: string;
      text?: string;
    }) => {
      const dm = unwrap(
        await api.POST("/dms", { body: { actor_ids: [stewardId] } }),
      );
      if (text)
        unwrap(
          await api.POST("/channels/{channelId}/messages", {
            params: { path: { channelId: dm.id } },
            body: { body: text },
          }),
        );
      return dm.id;
    },
  });
}

export function useLocations(id: string, enabled = true) {
  return useQuery({
    queryKey: projectKeys.locations(id),
    enabled: Boolean(id) && enabled,
    queryFn: async () =>
      unwrap(await api.GET("/projects/{projectId}/locations", path(id)))
        .locations,
  });
}

export function useEnvironments(id: string) {
  return useQuery({
    queryKey: projectKeys.environments(id),
    queryFn: async () =>
      unwrap(await api.GET("/projects/{projectId}/environments", path(id)))
        .environments,
  });
}

export function useTestSuites(id: string) {
  return useQuery({
    queryKey: projectKeys.suites(id),
    queryFn: async () =>
      unwrap(await api.GET("/projects/{projectId}/test-suites", path(id)))
        .test_suites,
  });
}

function useInvalidateAll() {
  const qc = useQueryClient();
  return () => void qc.invalidateQueries({ queryKey: projectKeys.all });
}

export function useCreateProject() {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async (body: CreateProject) =>
      unwrap(await api.POST("/projects", { body })),
    onSettled: done,
  });
}

export function useUpdateProject(id: string) {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async (body: UpdateProject) =>
      unwrap(await api.PATCH("/projects/{projectId}", { ...path(id), body })),
    onSettled: done,
  });
}

export function useArchiveProject(id: string) {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async () =>
      unwrap(await api.POST("/projects/{projectId}/archive", path(id))),
    onSettled: done,
  });
}

export function useSaveRules(id: string) {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async (body: Schemas["SaveProjectRulesRequest"]) =>
      unwrap(
        await api.POST("/projects/{projectId}/rules", { ...path(id), body }),
      ),
    onSettled: done,
  });
}

export function useSaveEnvironment(id: string) {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async ({
      envId,
      body,
    }: {
      envId?: string;
      body: EnvironmentInput;
    }) =>
      envId
        ? unwrap(
            await api.PUT(
              "/projects/{projectId}/environments/{environmentId}",
              {
                params: { path: { projectId: id, environmentId: envId } },
                body,
              },
            ),
          )
        : unwrap(
            await api.POST("/projects/{projectId}/environments", {
              ...path(id),
              body,
            }),
          ),
    onSettled: done,
  });
}

export function useDeleteEnvironment(id: string) {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async (envId: string) => {
      unwrap(
        await api.DELETE("/projects/{projectId}/environments/{environmentId}", {
          params: { path: { projectId: id, environmentId: envId } },
        }),
      );
    },
    onSettled: done,
  });
}

export function useAddTestSuite(id: string) {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async (body: Schemas["ProjectTestSuiteInput"]) =>
      unwrap(
        await api.POST("/projects/{projectId}/test-suites", {
          ...path(id),
          body,
        }),
      ),
    onSettled: done,
  });
}

export function useDeleteTestSuite(id: string) {
  const done = useInvalidateAll();
  return useMutation({
    mutationFn: async (suiteId: string) => {
      unwrap(
        await api.DELETE("/projects/{projectId}/test-suites/{testSuiteId}", {
          params: { path: { projectId: id, testSuiteId: suiteId } },
        }),
      );
    },
    onSettled: done,
  });
}

export function useDeploys(projectId: string) {
  return useQuery({
    queryKey: projectKeys.deploys(projectId),
    enabled: Boolean(projectId),
    queryFn: async () =>
      unwrap(
        await api.GET("/deploys", {
          params: { query: { project_id: projectId } },
        }),
      ).deploys ?? [],
  });
}

export function useDeployLogs(deployId: string | null) {
  return useQuery({
    queryKey: projectKeys.deployLogs(deployId ?? ""),
    enabled: Boolean(deployId),
    queryFn: async () =>
      unwrap(
        await api.GET("/deploys/{deployId}/logs", {
          params: { path: { deployId: deployId! } },
        }),
      ).logs,
  });
}

export function useCreateDeploy(projectId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreateDeployRequest) =>
      unwrap(await api.POST("/deploys", { body })),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: projectKeys.deploys(projectId) });
      void qc.invalidateQueries({ queryKey: ["focus", "attention"] });
    },
  });
}

export function useApproveDeploy(projectId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ deployId, reason }: { deployId: string; reason?: string }) =>
      unwrap(
        await api.POST("/deploys/{deployId}/approve", {
          params: { path: { deployId } },
          body: reason ? { reason } : {},
        }),
      ),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: projectKeys.deploys(projectId) });
      void qc.invalidateQueries({ queryKey: ["focus", "attention"] });
    },
  });
}

export function useRejectDeploy(projectId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ deployId, reason }: { deployId: string; reason?: string }) =>
      unwrap(
        await api.POST("/deploys/{deployId}/reject", {
          params: { path: { deployId } },
          body: reason ? { reason } : {},
        }),
      ),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: projectKeys.deploys(projectId) });
      void qc.invalidateQueries({ queryKey: ["focus", "attention"] });
    },
  });
}

export function useStopDeploy(projectId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ deployId, reason }: { deployId: string; reason?: string }) =>
      unwrap(
        await api.POST("/deploys/{deployId}/stop", {
          params: { path: { deployId } },
          body: reason ? { reason } : {},
        }),
      ),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: projectKeys.deploys(projectId) });
      void qc.invalidateQueries({ queryKey: ["focus", "attention"] });
    },
  });
}
