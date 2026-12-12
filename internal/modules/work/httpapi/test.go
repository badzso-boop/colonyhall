// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package httpapi

import (
	"net/http"

	"colonyhall/internal/apispec"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/work"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/ptr"
	"colonyhall/internal/platform/textutil"
)

// registerTestRoutes mounts the plan's integration test and its test
// reports (docs/27 10.1, part 12a).
func registerTestRoutes(mux *http.ServeMux, svc *work.Service, wrap func(http.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/v1/plans/{planId}/integration-test", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		var in apispec.FocusPlanTest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		v := work.Verdict{Pass: in.Pass, Note: ptr.Value(in.Note), Commit: ptr.Value(in.Commit), Environment: ptr.Value(in.Environment),
			Steps: fromSteps(ptr.Value(in.Steps)), FileIDs: ptr.Value(in.FileIds)}
		rep, err := svc.PlanTest(r.Context(), httpx.Actor(r), id, v)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, ToTestReport(rep))
	}))

	mux.Handle("GET /api/v1/plans/{planId}/test-reports", wrap(func(w http.ResponseWriter, r *http.Request) {
		id, ok := httpx.PathID(w, r, "planId")
		if !ok {
			return
		}
		list, err := svc.TestReports(r.Context(), httpx.Actor(r), id)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := apispec.FocusTestReportList{Items: make([]apispec.FocusTestReport, len(list))}
		for i, t := range list {
			out.Items[i] = ToTestReport(t)
		}
		httpx.JSON(w, http.StatusOK, out)
	}))
}

func fromSteps(in []apispec.FocusTestStep) []work.TestStep {
	out := make([]work.TestStep, len(in))
	for i, st := range in {
		out[i] = work.TestStep{Ref: ptr.Value(st.Ref), Action: st.Action, Expected: ptr.Value(st.Expected), Actual: ptr.Value(st.Actual),
			OK: st.Ok}
	}
	return out
}

// ToTestReport converts a tester's report.
func ToTestReport(t work.TestReport) apispec.FocusTestReport {
	steps := make([]apispec.FocusTestStep, len(t.Steps))
	for i, st := range t.Steps {
		steps[i] = apispec.FocusTestStep{Ref: textutil.EmptyAsNull(st.Ref), Action: st.Action, Expected: textutil.EmptyAsNull(st.Expected),
			Actual: textutil.EmptyAsNull(st.Actual), Ok: st.OK}
	}
	files := t.FileIDs
	if files == nil {
		files = []ids.ID{}
	}
	return apispec.FocusTestReport{Id: t.ID, PlanId: t.PlanID, WorkItemId: t.WorkItemID, TesterId: t.TesterID, Pass: t.Pass,
		Commit: t.Commit, Environment: t.Environment, Note: t.Note, Steps: steps, FileIds: files, CreatedAt: t.CreatedAt}
}
