// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package httpapi exposes test runs over REST (Focus plan, docs/27 §10.5).
package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/identity"
	"colonyhall/internal/modules/testruns"
	"colonyhall/internal/platform/ids"
)

func init() {
	httpx.RegisterForbidden(testruns.ErrForbidden)
	httpx.RegisterValidation(testruns.ErrInvalidLevel, testruns.ErrInvalidFormat, testruns.ErrInvalidStatus,
		testruns.ErrTooManyCases, testruns.ErrInvalidCase, testruns.ErrFieldTooLong, testruns.ErrHostRequired, testruns.ErrUnknownHost,
		testruns.ErrProjectRequired, testruns.ErrUnknownProject, testruns.ErrCommandFromProject, testruns.ErrNoTestCommand, testruns.ErrProjectNotOnHost,
		testruns.ErrUnknownAttachment)
	httpx.RegisterStatus(http.StatusNotFound, testruns.ErrNotFound, testruns.ErrNoAttachmentStore)
	httpx.RegisterStatus(http.StatusConflict, testruns.ErrFinished, testruns.ErrNotStarted, testruns.ErrDuplicateCase, testruns.ErrTooManyAttachments)
}

// Register mounts the test-run routes on mux.
func Register(mux *http.ServeMux, svc *testruns.Service, auth identity.RequestAuthenticator) {
	wrap := func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(auth, h) }
	registerAttachments(mux, svc, auth)

	mux.Handle("GET /api/v1/test-runs", wrap(func(w http.ResponseWriter, r *http.Request) {
		f, err := listFilter(r)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		list, err := svc.List(r.Context(), httpx.Actor(r), f)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.TestRunList{TestRuns: make([]apispec.TestRun, 0, len(list))}
		for _, run := range list {
			out.TestRuns = append(out.TestRuns, runToAPI(run))
		}
		httpx.JSON(w, http.StatusOK, out)
	}))

	start := func(call func(*http.Request, testruns.RunInput) (testruns.Run, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var in apispec.TestRunInput
			if err := httpx.Decode(r, &in); err != nil {
				httpx.Error(w, r, err)
				return
			}
			run, err := call(r, runInput(in))
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			httpx.JSON(w, http.StatusCreated, runToAPI(run))
		}
	}
	mux.Handle("POST /api/v1/test-runs", wrap(start(func(r *http.Request, in testruns.RunInput) (testruns.Run, error) {
		return svc.Start(r.Context(), httpx.Actor(r), in)
	})))
	mux.Handle("POST /api/v1/test-runs/request", wrap(start(func(r *http.Request, in testruns.RunInput) (testruns.Run, error) {
		return svc.Request(r.Context(), httpx.Actor(r), in)
	})))

	mux.Handle("GET /api/v1/test-runs/{testRunId}", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "testRunId")
		if !ok {
			return
		}
		run, err := svc.Get(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, runToAPI(run))
	}))

	mux.Handle("GET /api/v1/test-runs/{testRunId}/cases", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "testRunId")
		if !ok {
			return
		}
		actor := httpx.Actor(r)
		cases, err := svc.Cases(r.Context(), actor, id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		flaky, err := svc.Flaky(r.Context(), actor, id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := casesToAPI(cases)
		keys := make([]apispec.TestCaseKey, 0, len(flaky))
		for _, k := range flaky {
			keys = append(keys, apispec.TestCaseKey{File: k.File, Name: k.Name})
		}
		out.Flaky = &keys
		httpx.JSON(w, http.StatusOK, out)
	}))

	mux.Handle("POST /api/v1/test-runs/{testRunId}/cases", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "testRunId")
		if !ok {
			return
		}
		var in apispec.ReportTestCasesRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		out, err := svc.ReportCases(r.Context(), httpx.Actor(r), id, caseInputs(in))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, casesToAPI(out))
	}))

	mux.Handle("POST /api/v1/test-runs/{testRunId}/finish", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "testRunId")
		if !ok {
			return
		}
		var in apispec.FinishTestRunRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		run, err := svc.Finish(r.Context(), httpx.Actor(r), id, finishInput(in))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, runToAPI(run))
	}))
}

func caseInputs(in apispec.ReportTestCasesRequest) []testruns.CaseInput {
	cases := make([]testruns.CaseInput, 0, len(in.Cases))
	for _, c := range in.Cases {
		cases = append(cases, caseInput(c))
	}
	return cases
}

func finishInput(in apispec.FinishTestRunRequest) testruns.FinishInput {
	fin := testruns.FinishInput{ExitCode: in.ExitCode, DurationMS: httpx.Deref(in.DurationMs, 0)}
	if in.Status != nil {
		fin.Status = testruns.Status(*in.Status)
	}
	return fin
}

func listFilter(r *http.Request) (testruns.ListFilter, error) {
	q := r.URL.Query()
	var f testruns.ListFilter
	for name, dst := range map[string]*ids.ID{"project_id": &f.ProjectID, "plan_id": &f.PlanID, "work_item_id": &f.WorkItemID, "host_id": &f.HostID} {
		v := strings.TrimSpace(q.Get(name))
		if v == "" {
			continue
		}
		id, err := ids.Parse(v)
		if err != nil {
			return f, &httpx.BadRequest{Detail: name + " must be a UUID"}
		}
		*dst = id
	}
	f.Commit = strings.TrimSpace(q.Get("commit"))
	if s := q.Get("status"); s != "" {
		f.Status = testruns.Status(s)
		if f.Status != testruns.StatusQueued && f.Status != testruns.StatusRunning && !f.Status.Final() {
			return f, testruns.ErrInvalidStatus
		}
	}
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return f, &httpx.BadRequest{Detail: "limit must be a positive integer"}
		}
		f.Limit = n
	}
	return f, nil
}

func runInput(in apispec.TestRunInput) testruns.RunInput {
	out := testruns.RunInput{
		ProjectID: httpx.Deref(in.ProjectId, ids.Nil), PlanID: httpx.Deref(in.PlanId, ids.Nil),
		WorkItemID: httpx.Deref(in.WorkItemId, ids.Nil), HostID: httpx.Deref(in.HostId, ids.Nil),
		Ref: httpx.Deref(in.Ref, ""), Commit: httpx.Deref(in.Commit, ""), Level: testruns.Level(in.Level),
		Command: httpx.Deref(in.Command, ""),
	}
	if in.Format != nil {
		out.Format = string(*in.Format)
	}
	return out
}

func caseInput(c apispec.TestCaseInput) testruns.CaseInput {
	out := testruns.CaseInput{
		File: httpx.Deref(c.File, ""), Name: c.Name, Status: testruns.CaseStatus(c.Status),
		DurationMS: httpx.Deref(c.DurationMs, 0), Message: httpx.Deref(c.Message, ""),
		Location: httpx.Deref(c.Location, ""), Retried: httpx.Deref(c.Retried, false),
	}
	for _, a := range httpx.Deref(c.Attachments, nil) {
		out.Attachments = append(out.Attachments, testruns.Attachment{Name: a.Name, ContentType: a.ContentType, FileID: a.FileId})
	}
	return out
}

func runToAPI(r testruns.Run) apispec.TestRun {
	return apispec.TestRun{
		Id: r.ID, ProjectId: httpx.Ptr(r.ProjectID), PlanId: httpx.Ptr(r.PlanID), WorkItemId: httpx.Ptr(r.WorkItemID),
		HostId: httpx.Ptr(r.HostID), Source: apispec.TestRunSource(r.Source), RequestedBy: r.RequestedBy,
		RunnerId: httpx.Ptr(r.RunnerID), Ref: r.Ref, Commit: r.Commit, Level: apispec.TestRunLevel(r.Level),
		Command: r.Command, Format: r.Format, Status: apispec.TestRunStatus(r.Status), ExitCode: r.ExitCode, Url: r.URL,
		Total: r.Counts.Total, Passed: r.Counts.Passed, Failed: r.Counts.Failed, Skipped: r.Counts.Skipped, Flaky: r.Counts.Flaky,
		DurationMs: r.DurationMS, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
}

func casesToAPI(cases []testruns.CaseResult) apispec.TestCaseList {
	out := apispec.TestCaseList{Cases: make([]apispec.TestCase, 0, len(cases))}
	for _, c := range cases {
		att := make([]apispec.TestAttachment, 0, len(c.Attachments))
		for _, a := range c.Attachments {
			att = append(att, apispec.TestAttachment{Name: a.Name, ContentType: a.ContentType, FileId: a.FileID})
		}
		out.Cases = append(out.Cases, apispec.TestCase{
			Id: c.ID, RunId: c.RunID, Seq: c.Seq, File: c.File, Name: c.Name, Status: apispec.TestCaseStatus(c.Status),
			DurationMs: c.DurationMS, Message: c.Message, Location: c.Location, Retried: c.Retried, Attachments: att,
			CreatedAt: c.CreatedAt,
		})
	}
	return out
}
