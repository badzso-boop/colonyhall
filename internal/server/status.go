// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package server

import (
	"context"
	"net/http"
	"net/netip"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"colonyhall/internal/apispec"
	"colonyhall/internal/eventlog"
	"colonyhall/internal/gateway"
	"colonyhall/internal/httpx"
	"colonyhall/internal/modules/compaction"
	"colonyhall/internal/modules/dbstats"
	"colonyhall/internal/modules/hosts"
	"colonyhall/internal/modules/identity"
	idhttp "colonyhall/internal/modules/identity/httpapi"
	"colonyhall/internal/modules/schedule"
	"colonyhall/internal/modules/search"
	searchhttp "colonyhall/internal/modules/search/httpapi"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/textutil"
)

// guardOnlineWindow is how long a guard counts as online after it was seen.
const guardOnlineWindow = 90 * time.Second

// statusDeps is what the system status reads.
type statusDeps struct {
	Identity    *identity.Service
	Hosts       *hosts.Service
	Schedules   schedule.Store
	Compactions compaction.Store
	DBStats     *dbstats.Service
	Events      eventlog.Store
	Consumers   []*eventlog.Consumer
	Gateway     *gateway.Gateway
	HostGateway *gateway.HostGateway
	Ready       func(context.Context) error
	Clock       clock.Clock
	StartedAt   time.Time
	GiteaOn     bool
	WebhookOn   bool
	MaxUploadMB int
	Search      *search.Service
	// Round 40: the login limits' card.
	Multitenant    bool
	LoginAllowlist []netip.Prefix
	TrustedProxies bool
}

func registerStatus(mux *http.ServeMux, d statusDeps) {
	mux.Handle("GET /api/v1/admin/status", httpx.RequireAuth(d.Identity, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		by := httpx.Actor(r)
		ws, err := d.Identity.Workspace(r.Context(), by)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out := idhttp.WorkspaceStatus(ws)
		// Agents with an admin role read the banner only.
		if by.Kind == identity.KindHuman && by.IsAdmin() {
			sys, err := d.system(r.Context(), by)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			out.System = &sys
		}
		httpx.JSON(w, http.StatusOK, out)
	})))
}

func (d statusDeps) system(ctx context.Context, by identity.Actor) (apispec.SystemStatus, error) {
	now := d.Clock.Now()
	out := apispec.SystemStatus{Version: Version, UptimeSeconds: int64(now.Sub(d.StartedAt).Seconds()), GiteaConfigured: d.GiteaOn,
		GiteaWebhookConfigured: d.WebhookOn, MaxUploadMb: d.MaxUploadMB,
		Consumers: []apispec.StatusConsumer{}, Guards: []apispec.StatusGuard{}}

	begin := time.Now()
	out.Database.Ok = d.Ready(ctx) == nil
	out.Database.LatencyMs = float64(time.Since(begin).Microseconds()) / 1000
	// Round 51: in multi-tenant mode the whole database is the operator's
	// to see (GET /operator/system/database), not a customer admin's.
	if d.Multitenant {
		hidden := true
		out.Database.OperatorOnly = &hidden
	} else if err := d.databaseSize(ctx, &out); err != nil {
		return out, err
	}

	head, err := d.Events.Head(ctx)
	if err != nil {
		return out, err
	}
	out.EventHead = head
	for _, c := range d.Consumers {
		offset, err := d.Events.Offset(ctx, c.Name)
		if err != nil {
			return out, err
		}
		row := apispec.StatusConsumer{Name: c.Name, Offset: offset, Lag: max(head-offset, 0)}
		if row.Lag > 0 {
			oldest, err := d.Events.Since(ctx, offset, 1)
			if err != nil {
				return out, err
			}
			if len(oldest) == 1 {
				row.LagSeconds = max(int64(now.Sub(oldest[0].At).Seconds()), 0)
			}
		}
		out.Consumers = append(out.Consumers, row)
	}

	out.Connections.Human, out.Connections.Agent = d.Gateway.ConnectionCounts()
	out.Connections.Host = d.HostGateway.Connections()

	views, err := d.Hosts.ListHosts(ctx, by)
	if err != nil {
		return out, err
	}
	for _, h := range views {
		row := apispec.StatusGuard{Id: h.ID, Name: h.Name, LastSeenAt: h.LastSeenAt, GuardVersion: textutil.EmptyAsNull(h.Report.GuardVersion)}
		row.Online = h.LastSeenAt != nil && now.Sub(*h.LastSeenAt) <= guardOnlineWindow
		out.Guards = append(out.Guards, row)
	}

	list, err := d.Schedules.List(ctx, by.WorkspaceID)
	if err != nil {
		return out, err
	}
	since := now.Add(-24 * time.Hour)
	for _, sc := range list {
		if sc.State == schedule.StateActive && (out.Scheduler.NextRunAt == nil || sc.NextRunAt.Before(*out.Scheduler.NextRunAt)) {
			at := sc.NextRunAt
			out.Scheduler.NextRunAt = &at
		}
		if sc.LastError != "" && sc.LastRunAt != nil && sc.LastRunAt.After(since) {
			out.Scheduler.Failed24h++
		}
	}

	out.Compaction.Running, out.Compaction.Failed24h, err = d.Compactions.CompactionCounts(ctx, by.WorkspaceID, since)
	if err != nil {
		return out, err
	}
	sec, err := d.security(ctx, by, since)
	if err != nil {
		return out, err
	}
	out.Security = sec
	if d.Search != nil {
		st, err := d.Search.Status(ctx, by.WorkspaceID)
		if err != nil {
			return out, err
		}
		ss := searchhttp.Status(st)
		out.Search = &ss
	}
	return out, nil
}

// security is the login limits' card (round 40): the latest lockouts, the
// allowlist and whether proxies are trusted. In multi-tenant mode only the
// workspace's own lockouts; an unknown handle's belong to no workspace.
func (d statusDeps) security(ctx context.Context, by identity.Actor, since time.Time) (apispec.SecurityStatus, error) {
	out := apispec.SecurityStatus{Lockouts: []apispec.StatusLockout{}, Allowlist: []string{}, TrustedProxies: d.TrustedProxies}
	for _, p := range d.LoginAllowlist {
		out.Allowlist = append(out.Allowlist, p.String())
	}
	list, err := d.Identity.Lockouts(ctx, by, since, !d.Multitenant)
	if err != nil {
		return out, err
	}
	out.Lockouts24h = len(list)
	for i, l := range list {
		if i == 20 {
			break
		}
		out.Lockouts = append(out.Lockouts, apispec.StatusLockout{Scope: apispec.StatusLockoutScope(l.Scope), Handle: l.Handle, Ip: l.IP, At: l.At, Until: l.Until})
	}
	return out, nil
}

// databaseSize fills the size, the largest tables and the daily samples
// (round 50); the memory store has no database and leaves them out.
func (d statusDeps) databaseSize(ctx context.Context, out *apispec.SystemStatus) error {
	rep, ok, err := d.DBStats.Report(ctx)
	if err != nil || !ok {
		return err
	}
	tables := make([]apispec.StatusTableSize, 0, len(rep.Tables))
	for _, t := range rep.Tables {
		tables = append(tables, apispec.StatusTableSize{Name: t.Name, TotalBytes: t.TotalBytes, RowsEstimate: t.RowsEstimate})
	}
	growth := make([]apispec.StatusSizeSample, 0, len(rep.Growth))
	for _, g := range rep.Growth {
		growth = append(growth, apispec.StatusSizeSample{Date: openapi_types.Date{Time: g.Day}, SizeBytes: g.SizeBytes})
	}
	out.Database.SizeBytes = &rep.SizeBytes
	out.Database.Tables = &tables
	out.Database.Growth = &growth
	return nil
}

// operatorDatabase is round 50's database card for the operator (round 51).
func operatorDatabase(ctx context.Context, ready func(context.Context) error, ds *dbstats.Service) (apispec.OperatorDatabase, error) {
	begin := time.Now()
	out := apispec.OperatorDatabase{Ok: ready(ctx) == nil}
	out.LatencyMs = float64(time.Since(begin).Microseconds()) / 1000
	var sys apispec.SystemStatus
	if err := (statusDeps{DBStats: ds}).databaseSize(ctx, &sys); err != nil {
		return out, err
	}
	out.SizeBytes, out.Tables, out.Growth = sys.Database.SizeBytes, sys.Database.Tables, sys.Database.Growth
	return out, nil
}
