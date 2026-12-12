// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package httpapi serves the projects REST endpoints (/api/v1/projects).
package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/projects"
	"colonyhall/internal/platform/ids"
)

func init() {
	httpx.RegisterStatus(http.StatusNotFound, projects.ErrNotFound, projects.ErrVersionNotFound, projects.ErrEnvironmentAbsent,
		projects.ErrTestSuiteAbsent, projects.ErrProposalNotFound)
	httpx.RegisterForbidden(projects.ErrForbidden)
	httpx.RegisterStatus(http.StatusConflict, projects.ErrNameTaken, projects.ErrEnvironmentTaken, projects.ErrTestSuiteTaken,
		projects.ErrStaleVersion, projects.ErrArchived, projects.ErrProposalDecided, projects.ErrProposalStale)
	httpx.RegisterValidation(projects.ErrNameInvalid, projects.ErrDescriptionLong, projects.ErrMergeStyle, projects.ErrTypeInvalid, projects.ErrCommandInvalid,
		projects.ErrTestCommandBad, projects.ErrRepoInvalid, projects.ErrTooMany, projects.ErrRulesEmpty, projects.ErrSectionInvalid,
		projects.ErrSectionDuplicate, projects.ErrNoteTooLong, projects.ErrEnvironmentBad, projects.ErrTestSuiteBad,
		projects.ErrHostNotFound, projects.ErrChannelNotFound, projects.ErrLocationBad, projects.ErrProposalBad,
		projects.ErrProposalNoChange, projects.ErrProposalAbsent, projects.ErrDecisionNoteLong)
}

// Register mounts the projects endpoints on mux (only with the Focus
// switch on: the server decides).
func Register(mux *http.ServeMux, svc *projects.Service, auth identity.RequestAuthenticator, hostAuth HostAuthenticator) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(auth, h) }
	registerHost(mux, svc, hostAuth)

	mux.Handle("GET /api/v1/projects", wrap(func(w http.ResponseWriter, r *http.Request) {
		archived, _ := strconv.ParseBool(r.URL.Query().Get("archived"))
		list, err := svc.List(r.Context(), httpx.Actor(r), archived)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ProjectList{Projects: make([]apispec.Project, len(list))}
		for i, p := range list {
			out.Projects[i] = toProject(p)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/projects", wrap(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.CreateProjectRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		pi := projects.ProjectInput{Name: in.Name, ChannelID: in.ChannelId}
		if in.Description != nil {
			pi.Description = *in.Description
		}
		if in.Types != nil {
			pi.Types = fromTypes(*in.Types)
		}
		if in.Commands != nil {
			pi.Commands = *in.Commands
		}
		if in.TestCommands != nil {
			pi.TestCommands = fromTestCommands(*in.TestCommands)
		}
		if in.Repos != nil {
			pi.Repos = fromRepos(*in.Repos)
		}
		if in.MergeStyle != nil {
			pi.MergeStyle = string(*in.MergeStyle)
		}
		p, err := svc.Create(r.Context(), httpx.Actor(r), pi)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, toProject(p))
	}))

	mux.Handle("GET /api/v1/projects/{projectId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		p, err := svc.Get(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toProject(p))
	}))

	mux.Handle("PATCH /api/v1/projects/{projectId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		patch, err := decodePatch(r)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		p, err := svc.Update(r.Context(), httpx.Actor(r), id, patch)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toProject(p))
	}))

	mux.Handle("POST /api/v1/projects/{projectId}/archive", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		p, err := svc.Archive(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toProject(p))
	}))

	mux.Handle("GET /api/v1/projects/{projectId}/rules", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		version := 0
		if q := r.URL.Query().Get("version"); q != "" {
			v, err := strconv.Atoi(q)
			if err != nil || v < 1 {
				httpx.Error(w, r, &httpx.BadRequest{Detail: "version must be a positive integer"})
				return
			}
			version = v
		}
		var sections []string
		if q := strings.TrimSpace(r.URL.Query().Get("sections")); q != "" {
			sections = strings.Split(q, ",")
		}
		v, err := svc.Rules(r.Context(), httpx.Actor(r), id, version, sections)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toVersion(v))
	}))

	mux.Handle("POST /api/v1/projects/{projectId}/rules", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		var in apispec.SaveProjectRulesRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		secs := make([]projects.Section, len(in.Sections))
		for i, s := range in.Sections {
			secs[i] = projects.Section{Key: s.Key, Title: s.Title, Body: s.Body}
		}
		note := ""
		if in.Note != nil {
			note = *in.Note
		}
		v, err := svc.SaveRules(r.Context(), httpx.Actor(r), id, secs, note, in.BaseVersion)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, toVersion(v))
	}))

	mux.Handle("GET /api/v1/projects/{projectId}/rules/versions", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		list, err := svc.RulesVersions(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ProjectRulesVersionList{Versions: make([]apispec.ProjectRulesVersion, len(list))}
		for i, v := range list {
			out.Versions[i] = toVersion(v)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/projects/{projectId}/rules/proposals", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		list, err := svc.Proposals(r.Context(), httpx.Actor(r), id, r.URL.Query().Get("status"))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ProjectRulesProposalList{Proposals: make([]apispec.ProjectRulesProposal, len(list))}
		for i, p := range list {
			out.Proposals[i] = toProposal(p)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/projects/{projectId}/rules/proposals/{proposalId}/accept", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, pid, note, ok := decodeDecision(w, r)
		if !ok {
			return
		}
		p, v, err := svc.AcceptProposal(r.Context(), httpx.Actor(r), id, pid, note)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.AcceptProjectRulesProposalResult{Proposal: toProposal(p), Version: toVersion(v)})
	}))

	mux.Handle("POST /api/v1/projects/{projectId}/rules/proposals/{proposalId}/reject", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, pid, note, ok := decodeDecision(w, r)
		if !ok {
			return
		}
		p, err := svc.RejectProposal(r.Context(), httpx.Actor(r), id, pid, note)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toProposal(p))
	}))

	mux.Handle("GET /api/v1/projects/{projectId}/locations", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		list, err := svc.Locations(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ProjectLocationList{Locations: make([]apispec.ProjectLocation, len(list))}
		for i, l := range list {
			out.Locations[i] = apispec.ProjectLocation{Id: l.ID, HostId: l.HostID, Path: l.Path, ReportedAt: l.ReportedAt}
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("GET /api/v1/projects/{projectId}/environments", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		list, err := svc.Environments(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ProjectEnvironmentList{Environments: make([]apispec.ProjectEnvironment, len(list))}
		for i, e := range list {
			out.Environments[i] = toEnvironment(e)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/projects/{projectId}/environments", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		in, ok := decodeEnvironment(w, r)
		if !ok {
			return
		}
		e, err := svc.AddEnvironment(r.Context(), httpx.Actor(r), id, in)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, toEnvironment(e))
	}))

	mux.Handle("PUT /api/v1/projects/{projectId}/environments/{environmentId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		envID, ok := httpx.PathID(w, r, "environmentId")
		if !ok {
			return
		}
		in, ok := decodeEnvironment(w, r)
		if !ok {
			return
		}
		e, err := svc.UpdateEnvironment(r.Context(), httpx.Actor(r), id, envID, in)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, toEnvironment(e))
	}))

	mux.Handle("DELETE /api/v1/projects/{projectId}/environments/{environmentId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		envID, ok := httpx.PathID(w, r, "environmentId")
		if !ok {
			return
		}
		if err := svc.DeleteEnvironment(r.Context(), httpx.Actor(r), id, envID); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("GET /api/v1/projects/{projectId}/test-suites", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		list, err := svc.TestSuites(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.ProjectTestSuiteList{TestSuites: make([]apispec.ProjectTestSuite, len(list))}
		for i, t := range list {
			out.TestSuites[i] = toTestSuite(t)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/projects/{projectId}/test-suites", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		var in apispec.ProjectTestSuiteInput
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		cmd := ""
		if in.Command != nil {
			cmd = *in.Command
		}
		t, err := svc.AddTestSuite(r.Context(), httpx.Actor(r), id, string(in.Kind), in.Path, cmd)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, toTestSuite(t))
	}))

	mux.Handle("DELETE /api/v1/projects/{projectId}/test-suites/{testSuiteId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "projectId")
		if !ok {
			return
		}
		suiteID, ok := httpx.PathID(w, r, "testSuiteId")
		if !ok {
			return
		}
		if err := svc.DeleteTestSuite(r.Context(), httpx.Actor(r), id, suiteID); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// decodePatch reads an UpdateProjectRequest, telling a channel_id of null
// (remove the channel) from a missing one (keep it).
func decodePatch(r *http.Request) (projects.ProjectPatch, error) {
	var raw map[string]json.RawMessage
	if err := httpx.Decode(r, &raw); err != nil {
		return projects.ProjectPatch{}, err
	}
	var in apispec.UpdateProjectRequest
	body, _ := json.Marshal(raw)
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return projects.ProjectPatch{}, &httpx.BadRequest{Detail: "invalid JSON body: " + err.Error()}
	}
	var p projects.ProjectPatch
	p.Description = in.Description
	if in.Types != nil {
		t := fromTypes(*in.Types)
		p.Types = &t
	}
	if in.Commands != nil {
		c := map[string]string(*in.Commands)
		p.Commands = &c
	}
	if in.TestCommands != nil {
		tc := fromTestCommands(*in.TestCommands)
		p.TestCommands = &tc
	}
	if in.Repos != nil {
		rs := fromRepos(*in.Repos)
		p.Repos = &rs
	}
	if in.MergeStyle != nil {
		ms := string(*in.MergeStyle)
		p.MergeStyle = &ms
	}
	if v, ok := raw["channel_id"]; ok {
		if len(v) == 0 || string(v) == "null" {
			p.ClearChannel = true
		} else {
			p.ChannelID = in.ChannelId
		}
	}
	return p, nil
}

func decodeEnvironment(w http.ResponseWriter, r *http.Request) (projects.EnvironmentInput, bool) {
	var in apispec.ProjectEnvironmentInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Error(w, r, err)
		return projects.EnvironmentInput{}, false
	}
	e := projects.EnvironmentInput{Name: in.Name, Kind: string(in.Kind), HostID: in.HostId}
	if in.Production != nil {
		e.Production = *in.Production
	}
	if in.Ref != nil {
		e.Ref = *in.Ref
	}
	if in.Url != nil {
		e.URL = *in.Url
	}
	if in.Approval != nil {
		e.Approval = string(*in.Approval)
	}
	if in.Lease != nil {
		e.Lease = *in.Lease
	}
	if in.TtlMinutes != nil {
		e.TTLMinutes = *in.TtlMinutes
	}
	if in.SecretNames != nil {
		e.SecretNames = *in.SecretNames
	}
	return e, true
}

func fromTypes(in []apispec.ProjectType) []string {
	out := make([]string, len(in))
	for i, t := range in {
		out[i] = string(t)
	}
	return out
}

func fromTestCommands(in []apispec.ProjectTestCommand) []projects.TestCommand {
	out := make([]projects.TestCommand, len(in))
	for i, t := range in {
		out[i] = projects.TestCommand{Level: string(t.Level), Command: t.Command, Format: string(t.Format)}
	}
	return out
}

func fromRepos(in []apispec.ProjectRepo) []projects.Repo {
	out := make([]projects.Repo, len(in))
	for i, r := range in {
		out[i] = projects.Repo{URL: r.Url, Provider: string(r.Provider)}
		if r.DefaultBranch != nil {
			out[i].DefaultBranch = *r.DefaultBranch
		}
	}
	return out
}

func toProject(p projects.Project) apispec.Project {
	out := apispec.Project{Id: p.ID, Name: p.Name, Description: p.Description, Commands: apispec.ProjectCommands(p.Commands),
		ChannelId: p.ChannelID, CreatedBy: p.CreatedBy, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, ArchivedAt: p.ArchivedAt,
		Types: make([]apispec.ProjectType, len(p.Types)), TestCommands: make([]apispec.ProjectTestCommand, len(p.TestCommands)),
		Repos: make([]apispec.ProjectRepo, len(p.Repos)), MergeStyle: apispec.ProjectMergeStyle(p.MergeStyle)}
	if out.Commands == nil {
		out.Commands = apispec.ProjectCommands{}
	}
	for i, t := range p.Types {
		out.Types[i] = apispec.ProjectType(t)
	}
	for i, t := range p.TestCommands {
		out.TestCommands[i] = apispec.ProjectTestCommand{Level: apispec.ProjectTestCommandLevel(t.Level), Command: t.Command,
			Format: apispec.ProjectTestCommandFormat(t.Format)}
	}
	for i, r := range p.Repos {
		branch := r.DefaultBranch
		out.Repos[i] = apispec.ProjectRepo{Url: r.URL, DefaultBranch: &branch, Provider: apispec.ProjectRepoProvider(r.Provider)}
	}
	return out
}

func toVersion(v projects.RulesVersion) apispec.ProjectRulesVersion {
	out := apispec.ProjectRulesVersion{ProjectId: v.ProjectID, Version: v.Version, Note: v.Note, AuthorId: v.AuthorID,
		CreatedAt: v.CreatedAt, Sections: make([]apispec.ProjectRulesSection, len(v.Sections))}
	for i, s := range v.Sections {
		out.Sections[i] = apispec.ProjectRulesSection{Key: s.Key, Title: s.Title, Body: s.Body}
	}
	return out
}

// decodeDecision reads the project and proposal ids and the optional note.
func decodeDecision(w http.ResponseWriter, r *http.Request) (projectID, proposalID ids.ID, note string, ok bool) {
	if projectID, ok = httpx.PathID(w, r, "projectId"); !ok {
		return
	}
	if proposalID, ok = httpx.PathID(w, r, "proposalId"); !ok {
		return
	}
	if r.ContentLength != 0 {
		var in apispec.DecideProjectRulesProposalRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return projectID, proposalID, "", false
		}
		if in.Note != nil {
			note = *in.Note
		}
	}
	return projectID, proposalID, note, true
}

func toProposal(p projects.Proposal) apispec.ProjectRulesProposal {
	return apispec.ProjectRulesProposal{Id: p.ID, ProjectId: p.ProjectID, BaseVersion: p.BaseVersion, Key: p.Key, Title: p.Title,
		Body: p.Body, Remove: p.Remove, BaseTitle: p.BaseTitle, BaseBody: p.BaseBody, Summary: p.Summary, Sources: p.Sources,
		Kind: apispec.ProjectRulesProposalKind(p.Kind), Status: apispec.ProjectRulesProposalStatus(p.Status), AuthorId: p.AuthorID,
		CreatedAt: p.CreatedAt, DecidedBy: p.DecidedBy, DecidedAt: p.DecidedAt, DecisionNote: p.DecisionNote,
		AcceptedVersion: p.AcceptedVersion}
}

func toEnvironment(e projects.Environment) apispec.ProjectEnvironment {
	names := e.SecretNames
	if names == nil {
		names = []string{}
	}
	return apispec.ProjectEnvironment{Id: e.ID, ProjectId: e.ProjectID, Name: e.Name, Kind: apispec.ProjectEnvironmentKind(e.Kind),
		Production: e.Production, HostId: e.HostID, Ref: e.Ref, Url: e.URL, Approval: apispec.ProjectEnvironmentApproval(e.Approval),
		Lease: e.Lease, TtlMinutes: e.TTLMinutes, SecretNames: names, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
}

func toTestSuite(t projects.TestSuite) apispec.ProjectTestSuite {
	return apispec.ProjectTestSuite{Id: t.ID, ProjectId: t.ProjectID, Kind: apispec.ProjectTestSuiteKind(t.Kind), Path: t.Path,
		Command: t.Command, CreatedAt: t.CreatedAt}
}
