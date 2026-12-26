// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package server is the composition root: it picks the store backend,
// wires the modules together and builds the HTTP handler. Nothing else in
// the code base knows which concrete adapters are in use.
package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"colonyhall/internal/apispec"
	"colonyhall/internal/eventlog"
	evmem "colonyhall/internal/eventlog/memory"
	evpg "colonyhall/internal/eventlog/postgres"
	"colonyhall/internal/extrunner"
	"colonyhall/internal/gateway"
	"colonyhall/internal/httpserver"
	"colonyhall/internal/httpx"
	"colonyhall/internal/mcpserver"
	"colonyhall/internal/modules/activity"
	activityhttp "colonyhall/internal/modules/activity/httpapi"
	activitymem "colonyhall/internal/modules/activity/memory"
	activitypg "colonyhall/internal/modules/activity/postgres"
	"colonyhall/internal/modules/agentrules"
	ruleshttp "colonyhall/internal/modules/agentrules/httpapi"
	rulesmem "colonyhall/internal/modules/agentrules/memory"
	rulespg "colonyhall/internal/modules/agentrules/postgres"
	"colonyhall/internal/modules/agents"
	agentsmem "colonyhall/internal/modules/agents/memory"
	agentspg "colonyhall/internal/modules/agents/postgres"
	"colonyhall/internal/modules/approval"
	apphttp "colonyhall/internal/modules/approval/httpapi"
	appmcp "colonyhall/internal/modules/approval/mcptools"
	appmem "colonyhall/internal/modules/approval/memory"
	apppg "colonyhall/internal/modules/approval/postgres"
	"colonyhall/internal/modules/audit"
	audhttp "colonyhall/internal/modules/audit/httpapi"
	audmem "colonyhall/internal/modules/audit/memory"
	audpg "colonyhall/internal/modules/audit/postgres"
	"colonyhall/internal/modules/compaction"
	compactionhttp "colonyhall/internal/modules/compaction/httpapi"
	compmem "colonyhall/internal/modules/compaction/memory"
	comppg "colonyhall/internal/modules/compaction/postgres"
	"colonyhall/internal/modules/conversation"
	convhttp "colonyhall/internal/modules/conversation/httpapi"
	convmcp "colonyhall/internal/modules/conversation/mcptools"
	convmem "colonyhall/internal/modules/conversation/memory"
	convpg "colonyhall/internal/modules/conversation/postgres"
	"colonyhall/internal/modules/dbstats"
	dbstatsmem "colonyhall/internal/modules/dbstats/memory"
	dbstatspg "colonyhall/internal/modules/dbstats/postgres"
	"colonyhall/internal/modules/decision"
	dechttp "colonyhall/internal/modules/decision/httpapi"
	decmcp "colonyhall/internal/modules/decision/mcptools"
	decmem "colonyhall/internal/modules/decision/memory"
	decpg "colonyhall/internal/modules/decision/postgres"
	"colonyhall/internal/modules/delegation"
	delegationhttp "colonyhall/internal/modules/delegation/httpapi"
	delegationmem "colonyhall/internal/modules/delegation/memory"
	delegationpg "colonyhall/internal/modules/delegation/postgres"
	"colonyhall/internal/modules/delivery"
	delhttp "colonyhall/internal/modules/delivery/httpapi"
	delmcp "colonyhall/internal/modules/delivery/mcptools"
	delmem "colonyhall/internal/modules/delivery/memory"
	delpg "colonyhall/internal/modules/delivery/postgres"
	"colonyhall/internal/modules/deploy"
	deployhttp "colonyhall/internal/modules/deploy/httpapi"
	deploymcp "colonyhall/internal/modules/deploy/mcptools"
	deploymem "colonyhall/internal/modules/deploy/memory"
	deploypg "colonyhall/internal/modules/deploy/postgres"
	"colonyhall/internal/modules/draft"
	drafthttp "colonyhall/internal/modules/draft/httpapi"
	draftmem "colonyhall/internal/modules/draft/memory"
	draftpg "colonyhall/internal/modules/draft/postgres"
	"colonyhall/internal/modules/files"
	fileshttp "colonyhall/internal/modules/files/httpapi"
	filesmcp "colonyhall/internal/modules/files/mcptools"
	filesmem "colonyhall/internal/modules/files/memory"
	filespg "colonyhall/internal/modules/files/postgres"
	filesstorage "colonyhall/internal/modules/files/storage"
	"colonyhall/internal/modules/git"
	githttp "colonyhall/internal/modules/git/httpapi"
	gitmcp "colonyhall/internal/modules/git/mcptools"
	gitmem "colonyhall/internal/modules/git/memory"
	gitpg "colonyhall/internal/modules/git/postgres"
	"colonyhall/internal/modules/git/provider"
	"colonyhall/internal/modules/hosts"
	hosthttp "colonyhall/internal/modules/hosts/httpapi"
	hostsmcp "colonyhall/internal/modules/hosts/mcptools"
	hostmem "colonyhall/internal/modules/hosts/memory"
	hostpg "colonyhall/internal/modules/hosts/postgres"
	"colonyhall/internal/modules/identity"
	idhttp "colonyhall/internal/modules/identity/httpapi"
	idmem "colonyhall/internal/modules/identity/memory"
	idpg "colonyhall/internal/modules/identity/postgres"
	"colonyhall/internal/modules/lease"
	leaseshttp "colonyhall/internal/modules/lease/httpapi"
	leasesmcp "colonyhall/internal/modules/lease/mcptools"
	leasesmem "colonyhall/internal/modules/lease/memory"
	leasespg "colonyhall/internal/modules/lease/postgres"
	"colonyhall/internal/modules/notes"
	noteshttp "colonyhall/internal/modules/notes/httpapi"
	notesmcp "colonyhall/internal/modules/notes/mcptools"
	notesmem "colonyhall/internal/modules/notes/memory"
	notespg "colonyhall/internal/modules/notes/postgres"
	"colonyhall/internal/modules/operator"
	ophttp "colonyhall/internal/modules/operator/httpapi"
	opmem "colonyhall/internal/modules/operator/memory"
	oppg "colonyhall/internal/modules/operator/postgres"
	"colonyhall/internal/modules/planner"
	plannerfetch "colonyhall/internal/modules/planner/fetch"
	plannerhttp "colonyhall/internal/modules/planner/httpapi"
	plannermcp "colonyhall/internal/modules/planner/mcptools"
	plannermem "colonyhall/internal/modules/planner/memory"
	plannerpg "colonyhall/internal/modules/planner/postgres"
	"colonyhall/internal/modules/plans"
	planshttp "colonyhall/internal/modules/plans/httpapi"
	plansmcp "colonyhall/internal/modules/plans/mcptools"
	plansmem "colonyhall/internal/modules/plans/memory"
	planspg "colonyhall/internal/modules/plans/postgres"
	"colonyhall/internal/modules/preview"
	previewhttp "colonyhall/internal/modules/preview/httpapi"
	previewmcp "colonyhall/internal/modules/preview/mcptools"
	previewmem "colonyhall/internal/modules/preview/memory"
	previewpg "colonyhall/internal/modules/preview/postgres"
	"colonyhall/internal/modules/projects"
	projectshttp "colonyhall/internal/modules/projects/httpapi"
	projectsmcp "colonyhall/internal/modules/projects/mcptools"
	projectsmem "colonyhall/internal/modules/projects/memory"
	projectspg "colonyhall/internal/modules/projects/postgres"
	"colonyhall/internal/modules/question"
	qhttp "colonyhall/internal/modules/question/httpapi"
	qmcp "colonyhall/internal/modules/question/mcptools"
	qmem "colonyhall/internal/modules/question/memory"
	qpg "colonyhall/internal/modules/question/postgres"
	"colonyhall/internal/modules/runs"
	runhttp "colonyhall/internal/modules/runs/httpapi"
	runmem "colonyhall/internal/modules/runs/memory"
	runpg "colonyhall/internal/modules/runs/postgres"
	"colonyhall/internal/modules/saved"
	savedhttp "colonyhall/internal/modules/saved/httpapi"
	savedmem "colonyhall/internal/modules/saved/memory"
	savedpg "colonyhall/internal/modules/saved/postgres"
	"colonyhall/internal/modules/schedule"
	schedhttp "colonyhall/internal/modules/schedule/httpapi"
	schedmem "colonyhall/internal/modules/schedule/memory"
	schedpg "colonyhall/internal/modules/schedule/postgres"
	"colonyhall/internal/modules/search"
	"colonyhall/internal/modules/search/embedhttp"
	searchhttp "colonyhall/internal/modules/search/httpapi"
	searchmcp "colonyhall/internal/modules/search/mcptools"
	searchmem "colonyhall/internal/modules/search/memory"
	searchpg "colonyhall/internal/modules/search/postgres"
	"colonyhall/internal/modules/secrets"
	secretsmem "colonyhall/internal/modules/secrets/memory"
	secretspg "colonyhall/internal/modules/secrets/postgres"
	"colonyhall/internal/modules/sessions"
	sessionshttp "colonyhall/internal/modules/sessions/httpapi"
	sessionsmcp "colonyhall/internal/modules/sessions/mcptools"
	sessionsmem "colonyhall/internal/modules/sessions/memory"
	sessionspg "colonyhall/internal/modules/sessions/postgres"
	"colonyhall/internal/modules/sidebar"
	sidebarhttp "colonyhall/internal/modules/sidebar/httpapi"
	sidebarmem "colonyhall/internal/modules/sidebar/memory"
	sidebarpg "colonyhall/internal/modules/sidebar/postgres"
	"colonyhall/internal/modules/testruns"
	testrunhttp "colonyhall/internal/modules/testruns/httpapi"
	testrunmem "colonyhall/internal/modules/testruns/memory"
	testrunpg "colonyhall/internal/modules/testruns/postgres"
	"colonyhall/internal/modules/wiki"
	wikihttp "colonyhall/internal/modules/wiki/httpapi"
	wikimcp "colonyhall/internal/modules/wiki/mcptools"
	wikimem "colonyhall/internal/modules/wiki/memory"
	wikipg "colonyhall/internal/modules/wiki/postgres"
	"colonyhall/internal/modules/work"
	workhttp "colonyhall/internal/modules/work/httpapi"
	workmcp "colonyhall/internal/modules/work/mcptools"
	workmem "colonyhall/internal/modules/work/memory"
	workpg "colonyhall/internal/modules/work/postgres"
	"colonyhall/internal/modules/workshop"
	"colonyhall/internal/modules/workshop/compile"
	workshophttp "colonyhall/internal/modules/workshop/httpapi"
	"colonyhall/internal/modules/workshop/mcpremote"
	workshopmcp "colonyhall/internal/modules/workshop/mcptools"
	workshopmem "colonyhall/internal/modules/workshop/memory"
	workshoppg "colonyhall/internal/modules/workshop/postgres"
	"colonyhall/internal/platform/bus"
	"colonyhall/internal/platform/clientip"
	"colonyhall/internal/platform/clock"
	"colonyhall/internal/platform/config"
	"colonyhall/internal/platform/db"
	"colonyhall/internal/platform/db/system"
	"colonyhall/internal/platform/egress"
	"colonyhall/internal/platform/ids"
	"colonyhall/internal/platform/secretbox"
	"colonyhall/internal/policy"
	"colonyhall/migrations"
)

// maxSummaryBytes bounds a compaction summary read for the search index.
const maxSummaryBytes = 1 << 20

// Version is set at build time with -ldflags "-X colonyhall/internal/server.Version=…".
var Version = "dev"

// Options configures New.
type Options struct {
	// HTTPTimeouts bounds ordinary requests (not WebSockets, not /mcp).
	HTTPTimeouts httpserver.Timeouts

	Store       string // "postgres" or "memory"
	DatabaseURL string
	Clock       clock.Clock   // default: system clock
	IDs         ids.Generator // default: UUIDv7
	Logger      *slog.Logger
	// OriginPatterns allows cross-origin WebSocket clients.
	OriginPatterns []string
	// SecureCookies marks the session cookie HTTPS-only.
	SecureCookies bool
	// FilesDir is the root directory for uploaded files (default: "./data/files").
	FilesDir string
	// MaxUploadMB is the maximum upload size in megabytes (default: 25).
	MaxUploadMB int
	// StorageBackend overrides the default file storage adapter.
	StorageBackend files.StorageBackend
	// FilesStore overrides the default files metadata store.
	FilesStore files.Store

	// Gitea integration options (optional: if omitted, git module is inactive)
	GiteaURL   string
	GiteaToken string
	// GiteaWriteToken: the Focus integration's write token (docs/27 9.2).
	GiteaWriteToken string
	// GitWriter replaces the Gitea writer built from GiteaWriteToken (tests).
	GitWriter git.RepoWriter
	// GitHubWriteToken and GitHubAPIURL: the Focus integration on GitHub
	// (docs/27 9.2); GitHubWriter replaces the writer built from them (tests).
	GitHubWriteToken   string
	GitHubAPIURL       string
	GitHubWriter       git.RepoWriter
	GiteaPublicURL     string
	GiteaWebhookSecret string
	GitProvider        provider.GitProvider
	// PreviewAddr and PreviewOrigin: the preview listener (round 57,
	// config.PreviewAddr); App.PreviewHandler serves it.
	PreviewAddr   string
	PreviewOrigin string
	// PreviewNets are the networks the proxy may reach previews on
	// (COLONY_PREVIEW_NETS); empty: previewhttp.DefaultNets (Tailscale).
	PreviewNets []netip.Prefix

	// CalendarRefresh is how often subscribed calendars are fetched
	// (default 15 minutes); CalendarFetcher replaces the safe fetcher in tests.
	CalendarRefresh time.Duration
	CalendarFetcher planner.Fetcher

	// Search (round 36a): the embedding server (the Raspberry Pi) and the
	// reranker (the homelab); empty means keyword search only / no rerank.
	EmbedURL  string
	RerankURL string
	RerankTop int
	// RerankTimeout bounds one rerank call (0: the search default).
	RerankTimeout time.Duration
	// Embedder and Reranker override the URLs (tests).
	Embedder search.Embedder
	Reranker search.Reranker
	// SourceURL is where this server's source can be downloaded (AGPL
	// section 13, COLONY_SOURCE_URL); empty: the upstream repository.
	SourceURL string
	// FeatureFocus is COLONY_FEATURE_FOCUS: the Focus modules register their
	// routes, MCP tools and screens only when it is on (docs/27, 16.1).
	FeatureFocus bool
	// Multitenant picks the workspace from the subdomain <slug>.BaseDomain
	// (round 45, docs/23-elkulonites.md); off: one team, as before.
	Multitenant bool
	BaseDomain  string
	// TrustedProxies and LoginAllowlist: round 40 (COLONY_TRUSTED_PROXIES,
	// COLONY_LOGIN_ALLOWLIST); both empty by default.
	TrustedProxies []netip.Prefix
	LoginAllowlist []netip.Prefix
	// Round 51: the platform operator (multi-tenant mode only), on
	// admin.BaseDomain. SecretKeys encrypt the operators' TOTP secrets;
	// OperatorDevAccess is COLONY_OPERATOR_DEV_ACCESS (development only).
	SecretKeys        *secretbox.Keyring
	OperatorDevAccess bool
	// OperatorAllowlist: the addresses admin.<domain> answers; empty: any.
	OperatorAllowlist []netip.Prefix
	// Round 56a: the Workshop. EgressPolicy is COLONY_EGRESS_ALLOW (internal
	// addresses connectors may reach; empty: public https only).
	// PublicURL is COLONY_PUBLIC_URL (OAuth callback base URL).
	// WorkshopRemote and WorkshopOAuth replace the MCP/OAuth clients (tests).
	EgressPolicy   egress.Policy
	PublicURL      string
	WorkshopRemote workshop.Remote
	WorkshopOAuth  workshop.OAuthClient
	// Round 56b: ExtEngine runs the extensions' code tools (the ext-runner
	// client; nil: no code tools); ExtLimits are COLONY_EXT_*.
	// WorkshopFetcher replaces the extensions' outbound HTTP (tests).
	ExtEngine       extrunner.Engine
	ExtLimits       workshop.Limits
	WorkshopFetcher workshop.Fetcher
}

// App is a wired-up Colonyhall server.
type App struct {
	Handler http.Handler
	// PreviewHandler serves the preview listener (the reverse proxy); nil
	// without Options.PreviewAddr.
	PreviewHandler http.Handler
	Identity       *identity.Service
	Conversation   *conversation.Service
	Delivery       *delivery.Service
	Audit          *audit.Service
	Hosts          *hosts.Service
	Schedule       *schedule.Service
	TestRuns       *testruns.Service
	Approval       *approval.Service
	Wiki           *wiki.Service
	Question       *question.Service
	Files          *files.Service
	Git            *git.Service
	Preview        *preview.Service
	AgentRules     *agentrules.Service
	Notes          *notes.Service
	Sessions       *sessions.Service
	Drafts         *draft.Service
	Saved          *saved.Service
	Workshop       *workshop.Service
	Secrets        *secrets.Service
	Activity       *activity.Service
	Planner        *planner.Service
	Decisions      *decision.Service
	Leases         *lease.Service
	// Projects is the Focus plan's projects module (part 1); its routes and
	// tools are registered only with Options.FeatureFocus.
	Projects *projects.Service
	// Plans is the Focus plan's plans module (part 3), registered like Projects.
	Plans *plans.Service
	// Work is the Focus plan's work module; its integration loop runs
	// when the server has a git write token (docs/27 9.2), its supervision
	// loop with Options.FeatureFocus (11).
	Work       *work.Service
	Deploy     *deploy.Service
	Sidebar    *sidebar.Service
	Compaction *compaction.Service
	Delegation *delegation.Service
	DBStats    *dbstats.Service
	// Operator is the platform operator (round 51); nil in single-tenant mode.
	Operator     *operator.Service
	Runs         *runs.Service
	Search       *search.Service
	Indexer      *search.Indexer
	Gateway      *gateway.Gateway
	HostGateway  *gateway.HostGateway
	HostFs       *hosts.FsRelay
	HostMCP      *hosts.McpRelay
	HostLogin    *hosts.LoginRelay
	logger       *slog.Logger
	calRefresh   time.Duration
	featureFocus bool
	Consumers    []*eventlog.Consumer
	Events       eventlog.Store
	Bus          bus.Bus
	close        func()
}

// New builds the application. For Store=postgres it also applies migrations.
func New(ctx context.Context, opt Options) (*App, error) {
	if opt.Clock == nil {
		opt.Clock = clock.System{}
	}
	if opt.IDs == nil {
		opt.IDs = ids.V7{}
	}
	if opt.Logger == nil {
		opt.Logger = slog.Default()
	}
	b := bus.NewInProc()

	var (
		tx              db.TxRunner
		events          eventlog.Store
		idStore         identity.Store
		cvStore         conversation.Store
		dlStore         delivery.Store
		auStore         audit.Store
		hoStore         hosts.Store
		ruStore         runs.Store
		scStore         schedule.Store
		trStore         testruns.Store
		dpStore         deploy.Store
		apStore         approval.Store
		wiStore         wiki.Store
		fiStore         files.Store
		qStore          question.Store
		storageBackend  files.StorageBackend
		mcpArchiveStore workshop.ArchiveStore
		ready           = func(context.Context) error { return nil }
		closeAll        = func() {}
		giStore         git.Store
		prStore         preview.Store
		rlStore         agentrules.Store
		ntStore         notes.Store
		drStore         draft.Store
		svStore         saved.Store
		secStore        secrets.Store
		wsStore         workshop.Store
		acStore         activity.Store
		agStore         agents.Store
		plStore         planner.Store
		dcStore         decision.Store
		lsStore         lease.Store
		pjStore         projects.Store
		pnStore         plans.Store
		wkStore         work.Store
		sbStore         sidebar.Store
		cmStore         compaction.Store
		dgStore         delegation.Store
		seStore         search.Store
		ssStore         sessions.Store
		dsStore         dbstats.Store
		opStore         operator.Store
	)
	switch opt.Store {
	case "memory":
		tx = &db.Memory{}
		events, idStore, cvStore, dlStore, auStore = evmem.New(), idmem.New(), convmem.New(), delmem.New(), audmem.New()
		hoStore = hostmem.New()
		ruStore = runmem.New()
		scStore = schedmem.New()
		trStore = testrunmem.New()
		dpStore = deploymem.New()
		apStore = appmem.New()
		wiStore = wikimem.New()
		qStore = qmem.New()
		fiStore = filesmem.NewStore()
		storageBackend = filesmem.NewStorage()
		mcpArchiveStore = filesmem.NewStorage()
		giStore = gitmem.New()
		prStore = previewmem.New()
		rlStore = rulesmem.New()
		ntStore = notesmem.New()
		drStore = draftmem.New()
		svStore = savedmem.New()
		acStore = activitymem.New()
		agStore = agentsmem.New()
		plStore = plannermem.New()
		dcStore = decmem.New()
		lsStore = leasesmem.New()
		pjStore = projectsmem.New()
		pnStore = plansmem.New()
		wkStore = workmem.New()
		sbStore = sidebarmem.New()
		cmStore = compmem.NewStore()
		dgStore = delegationmem.New()
		seStore = searchmem.New()
		ssStore = sessionsmem.New()
		dsStore = dbstatsmem.New()
		opStore = opmem.New()
		secStore = secretsmem.New()
		wsStore = workshopmem.New()
	case "postgres":
		pg, err := db.Open(ctx, opt.DatabaseURL)
		if err != nil {
			return nil, err
		}
		if err := migrations.Up(ctx, pg.Pool); err != nil {
			pg.Pool.Close()
			return nil, err
		}
		if err := checkDatabaseRole(ctx, pg, opt); err != nil {
			pg.Pool.Close()
			return nil, err
		}
		tx = pg
		events, idStore, cvStore, dlStore = &evpg.Store{DB: pg}, &idpg.Store{DB: pg}, &convpg.Store{DB: pg}, &delpg.Store{DB: pg}
		auStore = &audpg.Store{DB: pg}
		hoStore = &hostpg.Store{DB: pg}
		ruStore = &runpg.Store{DB: pg}
		scStore = &schedpg.Store{DB: pg}
		trStore = &testrunpg.Store{DB: pg}
		dpStore = &deploypg.Store{DB: pg}
		apStore = &apppg.Store{DB: pg}
		wiStore = &wikipg.Store{DB: pg}
		qStore = &qpg.Store{DB: pg}
		fiStore = &filespg.Store{DB: pg}
		filesDir := opt.FilesDir
		if filesDir == "" {
			filesDir = "./data/files"
		}
		storageBackend, err = filesstorage.NewFS(filesDir)
		if err != nil {
			pg.Pool.Close()
			return nil, err
		}
		mcpArchiveStore, err = filesstorage.NewFS(filepath.Join(filesDir, "mcp-archives"))
		if err != nil {
			pg.Pool.Close()
			return nil, err
		}
		giStore = &gitpg.Store{DB: pg}
		prStore = &previewpg.Store{DB: pg}
		rlStore = &rulespg.Store{DB: pg}
		ntStore = &notespg.Store{DB: pg}
		drStore = &draftpg.Store{DB: pg}
		svStore = &savedpg.Store{DB: pg}
		acStore = &activitypg.Store{DB: pg}
		agStore = &agentspg.Store{DB: pg}
		plStore = &plannerpg.Store{DB: pg}
		dcStore = &decpg.Store{DB: pg}
		lsStore = &leasespg.Store{DB: pg}
		pjStore = &projectspg.Store{DB: pg}
		pnStore = &planspg.Store{DB: pg}
		wkStore = &workpg.Store{DB: pg}
		sbStore = &sidebarpg.Store{DB: pg}
		cmStore = &comppg.Store{DB: pg}
		dgStore = &delegationpg.Store{DB: pg}
		seStore = &searchpg.Store{DB: pg}
		ssStore = &sessionspg.Store{DB: pg}
		dsStore = &dbstatspg.Store{DB: pg}
		opStore = &oppg.Store{DB: pg}
		secStore = &secretspg.Store{DB: pg}
		wsStore = &workshoppg.Store{DB: pg}
		ready = func(ctx context.Context) error { return pg.Pool.Ping(ctx) }
		closeAll = pg.Pool.Close
	default:
		return nil, fmt.Errorf("server: unknown store %q", opt.Store)
	}

	if opt.StorageBackend != nil {
		storageBackend = opt.StorageBackend
	}
	if opt.FilesStore != nil {
		fiStore = opt.FilesStore
	}

	idSvc := &identity.Service{Store: idStore, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock, Logger: opt.Logger,
		LoginAllowlist: opt.LoginAllowlist}
	cvSvc := &conversation.Service{Store: cvStore, Directory: idSvc, Owned: idSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	dlSvc := &delivery.Service{Store: dlStore, Conversation: cvSvc, Directory: idSvc, IDs: opt.IDs, Clock: opt.Clock}
	auSvc := &audit.Service{Store: auStore, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	hoSvc := &hosts.Service{Store: hoStore, Directory: idSvc, Tokens: idSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	// An agent without its own colour shows its machine's (round 33).
	idSvc.HostColors = hoSvc.AgentHostColors
	scSvc := &schedule.Service{Store: scStore, Conversation: cvSvc, Actors: idSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	apSvc := &approval.Service{Store: apStore, Conversation: cvSvc, Agents: idSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	wiSvc := &wiki.Service{Store: wiStore, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	qSvc := &question.Service{Store: qStore, Conversation: cvSvc, Directory: idSvc, Hosts: hoSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	fiSvc := &files.Service{
		Store:        fiStore,
		Storage:      storageBackend,
		Conversation: cvSvc,
		Actors:       idSvc,
		Hosts:        hoSvc,
		Events:       events,
		Bus:          b,
		Clock:        opt.Clock,
		IDs:          opt.IDs,
		Tx:           tx,
		MaxUploadMB:  opt.MaxUploadMB,
		DetectMime:   http.DetectContentType,
	}
	cvSvc.Attachments = fiSvc
	// Round 54: "My files" lists a person's agents' files; the owner hears
	// of 80%, 95% and full; the guards read the state in their host config.
	fiSvc.Agents = idSvc
	fiSvc.Notifier = &storageNotifier{identity: idSvc, conversation: cvSvc, logger: opt.Logger}
	hoSvc.Storage = storageStates{files: fiSvc}

	gitProv := opt.GitProvider
	if gitProv == nil && opt.GiteaURL != "" {
		p, err := provider.NewGitea(opt.GiteaURL, opt.GiteaToken, opt.GiteaPublicURL)
		if err != nil {
			return nil, fmt.Errorf("server: gitea config: %w", err)
		}
		gitProv = p
	}
	gitSvc := &git.Service{
		Store:    giStore,
		Provider: gitProv,
		NewProvider: func(url, token, publicURL string) (provider.GitProvider, error) {
			return provider.NewGitea(url, token, publicURL)
		},
		Conversation:  cvSvc,
		Identity:      idSvc,
		Clock:         opt.Clock,
		WebhookSecret: opt.GiteaWebhookSecret,
		Writer:        opt.GitWriter,
	}
	if gitSvc.Writer == nil && opt.GiteaURL != "" && opt.GiteaWriteToken != "" {
		w, err := provider.NewGiteaWriter(opt.GiteaURL, opt.GiteaWriteToken, opt.GiteaPublicURL)
		if err != nil {
			return nil, fmt.Errorf("server: gitea write config: %w", err)
		}
		gitSvc.Writer = w
	}
	if opt.GitHubWriter != nil {
		gitSvc.Writers = append(gitSvc.Writers, opt.GitHubWriter)
	} else if opt.GitHubWriteToken != "" {
		w, err := provider.NewGitHubWriter(opt.GitHubWriteToken, opt.GitHubAPIURL)
		if err != nil {
			return nil, fmt.Errorf("server: github write config: %w", err)
		}
		gitSvc.Writers = append(gitSvc.Writers, w)
	}
	cvSvc.LinkCards = gitSvc

	prSvc := &preview.Service{
		Store:        prStore,
		Hosts:        hoSvc,
		Conversation: cvSvc,
		Directory:    idSvc,
		Events:       events,
		Bus:          b,
		Tx:           tx,
		IDs:          opt.IDs,
		Clock:        opt.Clock,
	}
	hoSvc.Previews = prSvc
	rlSvc := &agentrules.Service{
		Store:        rlStore,
		Directory:    idSvc,
		Events:       events,
		Bus:          b,
		Tx:           tx,
		IDs:          opt.IDs,
		Clock:        opt.Clock,
		FeatureFocus: opt.FeatureFocus,
	}
	drSvc := &draft.Service{Store: drStore, Conversation: cvSvc, Files: fiSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	svSvc := &saved.Service{Store: svStore, Conversation: cvSvc, Directory: idSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	acSvc := &activity.Service{Store: acStore, Conversation: cvSvc, Directory: idSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	ntSvc := notes.NewService(ntStore, cvSvc, idSvc, opt.Clock, opt.IDs)
	dcSvc := decision.NewService(dcStore, wiSvc, cvSvc, tx, opt.Clock, opt.IDs)
	dcSvc.Events, dcSvc.Bus = events, b
	lsSvc := lease.NewService(lsStore, idSvc, events, b, tx, opt.Clock, opt.IDs)
	pjSvc := &projects.Service{Store: pjStore, Channels: cvSvc, Hosts: hoSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	pjSvc.Notify = func(ctx context.Context, by identity.Actor, to ids.ID, body string) error {
		// An agent's DM with the human who acted, as a system message: the
		// DM wakes it (docs/27 13.17). People see the decision on the tab.
		if a, err := idSvc.ActorByID(ctx, to); err != nil || a.Kind != identity.KindAgent {
			return err
		}
		dm, err := cvSvc.OpenDM(ctx, by, []ids.ID{to})
		if err != nil {
			return err
		}
		_, err = cvSvc.PostSystemMessage(ctx, by.WorkspaceID, dm.ID, ids.Nil, by.ID, body, nil)
		return err
	}
	pnSvc := &plans.Service{Store: pnStore, Conversation: cvSvc, Actors: idSvc, Projects: pjSvc, Deliveries: dlStore, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	sbSvc := sidebar.NewService(sbStore, cvSvc, opt.Clock, opt.IDs)
	cmSvc := &compaction.Service{
		Store:        cmStore,
		Conversation: cvSvc,
		Directory:    idSvc,
		Files:        fiSvc,
		Events:       events,
		Bus:          b,
		Clock:        opt.Clock,
		IDs:          opt.IDs,
		Tx:           tx,
	}
	cvSvc.Compactions = cmStore

	dgSvc := &delegation.Service{
		Store:        dgStore,
		Conversation: cvSvc,
		Directory:    idSvc,
		Hosts:        hoSvc,
		Question:     qSvc,
		Delivery:     dlStore,
		Events:       events,
		Bus:          b,
		Tx:           tx,
		IDs:          opt.IDs,
		Clock:        opt.Clock,
	}
	dlSvc.Approval = dgSvc
	dlSvc.FullAccess = hoSvc
	qSvc.Delegation = dgSvc
	// Agent lifecycle (round 33): one configuration at creation, deleting
	// archives. The delegation and inbox clean-ups run in its transaction.
	agSvc := &agents.Service{
		Store: agStore, Identity: idSvc, Hosts: hoSvc, Channels: cvSvc, Rules: rlSvc,
		RevokeDelegations: func(ctx context.Context, by identity.Actor, agentID ids.ID) error {
			grants, err := dgSvc.ListGrants(ctx, by, true)
			if err != nil {
				return err
			}
			for _, g := range grants {
				if g.AgentAID == agentID || g.AgentBID == agentID {
					if _, err := dgSvc.RevokeGrant(ctx, by, g.ID); err != nil {
						return err
					}
				}
			}
			return nil
		},
		AckInbox: func(ctx context.Context, agentID ids.ID) error {
			_, err := dlSvc.AckAllFor(ctx, agentID)
			return err
		},
		Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock,
	}
	rlSvc.OwnInstructions = agSvc.OwnInstructions

	embedder, reranker := opt.Embedder, opt.Reranker
	if embedder == nil && opt.EmbedURL != "" {
		c, err := embedhttp.New(opt.EmbedURL)
		if err != nil {
			return nil, fmt.Errorf("server: COLONY_EMBED_URL: %w", err)
		}
		embedder = c
	}
	if reranker == nil && opt.RerankURL != "" {
		c, err := embedhttp.New(opt.RerankURL)
		if err != nil {
			return nil, fmt.Errorf("server: COLONY_RERANK_URL: %w", err)
		}
		reranker = c
	}
	seSvc := &search.Service{Store: seStore, Conv: cvSvc, Directory: idSvc, Embedder: embedder, Reranker: reranker,
		RerankTop: opt.RerankTop, RerankTimeout: opt.RerankTimeout, IDs: opt.IDs, Clock: opt.Clock, Logger: opt.Logger}
	seIdx := &search.Indexer{Store: seStore, Conv: cvSvc, Directory: idSvc, Wiki: wiSvc, Decisions: dcSvc,
		Summaries: func(ctx context.Context, fileID ids.ID) (string, error) {
			_, rc, err := fiSvc.OpenContentAuthorized(ctx, fileID)
			if err != nil {
				return "", err
			}
			defer func() { _ = rc.Close() }()
			raw, err := io.ReadAll(io.LimitReader(rc, maxSummaryBytes))
			return string(raw), err
		},
		IDs: opt.IDs, Clock: opt.Clock, Logger: opt.Logger, Indexed: seSvc.Wake}

	consumers := []*eventlog.Consumer{
		{Name: delivery.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: dlSvc.HandleEvent, Logger: opt.Logger},
		{Name: audit.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: auSvc.HandleEvent, Logger: opt.Logger},
		{Name: approval.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: apSvc.HandleEvent, Logger: opt.Logger},
		{Name: git.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: gitSvc.HandleEvent, Logger: opt.Logger},
		{Name: preview.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: prSvc.HandleEvent, Logger: opt.Logger},
		{Name: lease.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: lsSvc.HandleEvent, Logger: opt.Logger},
		{Name: compaction.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: cmSvc.HandleEvent, Logger: opt.Logger},
		{Name: delegation.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: dgSvc.HandleEvent, Logger: opt.Logger},
		{Name: activity.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: acSvc.HandleEvent, Logger: opt.Logger},
		{Name: draft.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: drSvc.HandleEvent, Logger: opt.Logger},
		{Name: search.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: seIdx.HandleEvent, Logger: opt.Logger},
	}

	mux := http.NewServeMux()
	idhttp.Register(mux, idSvc, idhttp.Options{SecureCookies: opt.SecureCookies})
	convhttp.Register(mux, cvSvc, idSvc)
	delhttp.Register(mux, dlSvc, idSvc)
	audhttp.Register(mux, auSvc, idSvc, idSvc)
	hosthttp.Register(mux, hoSvc, idSvc)
	// Host-level folder listing: the guard's own WebSocket (host token)
	// carries host.fs.request frames; see round 33.
	hostGw := &gateway.HostGateway{Auth: hoSvc, Logger: opt.Logger}
	hostFs := &hosts.FsRelay{Hosts: hoSvc, Pusher: hostGw}
	hosthttp.RegisterFs(mux, hoSvc, hostFs, idSvc)
	hostMCP := &hosts.McpRelay{Hosts: hoSvc, Pusher: hostGw}
	hostLogin := &hosts.LoginRelay{Hosts: hoSvc, Pusher: hostGw, Limits: idSvc}
	hosthttp.RegisterLogin(mux, hoSvc, hostLogin, idSvc)
	mux.Handle("GET /ws/host", hostGw)
	wikihttp.Register(mux, wiSvc, idSvc)
	previewLinks := previewhttp.Links{Origin: opt.PreviewOrigin}
	if opt.PreviewAddr != "" {
		if _, port, err := net.SplitHostPort(opt.PreviewAddr); err == nil {
			previewLinks.Port = port
		}
	}
	previewhttp.Register(mux, prSvc, idSvc, hoSvc, previewLinks)
	{
		// The Focus API panel's sender (docs/27 10.2): the proxy's networks.
		nets := opt.PreviewNets
		if len(nets) == 0 {
			nets = previewhttp.DefaultNets
		}
		previewhttp.RegisterSend(mux, prSvc, func(h http.HandlerFunc) http.Handler { return httpx.RequireAuth(idSvc, h) }, opt.Logger, nets)
	}
	schedhttp.Register(mux, scSvc, idSvc)
	trSvc := testruns.NewService(trStore, events, b, tx, opt.Clock, opt.IDs)
	trSvc.Hosts = testruns.HostLookupFunc(func(ctx context.Context, id ids.ID) (ids.ID, error) {
		h, err := hoSvc.HostByID(ctx, id)
		return h.WorkspaceID, err
	})
	trSvc.Projects = testRunProjects{pjSvc}
	trSvc.Waker = testRunWaker{hostGw}
	trSvc.Artifacts = testRunArtifacts{fiSvc}
	trSvc.MaxUploadBytes = fiSvc.MaxUploadBytes()
	wkSvc := &work.Service{Store: wkStore, Plans: pnSvc, Conversation: cvSvc, Actors: idSvc, Projects: pjSvc, TestRuns: trSvc,
		Deliveries: dlStore, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	if opt.FeatureFocus && (gitSvc.Writer != nil || len(gitSvc.Writers) > 0) {
		wkSvc.Git = focusGit{git: gitSvc}
	}
	if opt.FeatureFocus {
		dgSvc.PlanGrants = wkSvc
		qSvc.Plans = questionPlans{wkSvc}
		qSvc.PlanTimeout = wkSvc.QuestionTimeout // the workspace's Focus settings (13.15)
		workhttp.Register(mux, wkSvc, idSvc)
		consumers = append(consumers, &eventlog.Consumer{Name: work.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: wkSvc.HandleEvent, Logger: opt.Logger})
	}
	dpSvc := &deploy.Service{
		Store:    dpStore,
		Projects: deployProjects{pjSvc},
		Leases:   deployLeases{svc: lsSvc, ids: idSvc},
		Hosts:    deployHosts{hoSvc},
		Waker:    deployWaker{hostGw},
		Plans:    deployPlans{svc: pnSvc, projects: pjSvc},
		Events:   events,
		Bus:      b,
		Tx:       tx,
		IDs:      opt.IDs,
		Clock:    opt.Clock,
	}
	if opt.FeatureFocus {
		deployhttp.Register(mux, dpSvc, idSvc)
		deployhttp.RegisterHost(mux, dpSvc, hoSvc)
	}
	if opt.FeatureFocus {
		// Focus plan, docs/27 §10.5 and §16.1: off by default.
		testrunhttp.Register(mux, trSvc, idSvc)
		testrunhttp.RegisterHost(mux, trSvc, hoSvc)
	}
	ruSvc := &runs.Service{Store: ruStore, Agents: idSvc, Conversation: cvSvc, Hosts: hoSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock, FeatureFocus: opt.FeatureFocus}
	runhttp.Register(mux, ruSvc, idSvc)
	wkSvc.Hosts = hoSvc
	wkSvc.Runs = ruSvc
	wkSvc.RunList = ruSvc
	wkSvc.PlanMetrics = pnSvc
	wkSvc.ActorDirectory = idSvc
	wkSvc.ConvMetrics = cvSvc
	wkSvc.QuestionMetrics = qSvc
	wkSvc.WorkspaceRuns = ruSvc
	if opt.FeatureFocus {
		hoSvc.OnReport = func(ctx context.Context, h hosts.Host, r hosts.Report) {
			_ = wkSvc.SyncHostQuotas(ctx, h, r)
		}
	}
	ssSvc := sessions.NewService(ssStore, cvSvc, idSvc, tx, events, b, opt.Clock, opt.IDs)
	ssSvc.Verbs = rlSvc
	ssSvc.Runs = ruSvc
	ssSvc.Decisions = sessionDecisionPromoter{decisions: dcSvc}
	ssSvc.Links = sessionLinkChecker{conv: cvSvc, questions: qSvc}
	wkSvc.SessionMetrics = ssSvc
	wkSvc.FocusSince = idSvc
	wkSvc.SessionNames = ssSvc
	ssSvc.ThreadName = wkSvc.ThreadSessionName // 19.3: the coder inherits the item's session name
	sessionshttp.Register(mux, ssSvc, idSvc, opt.FeatureFocus)
	if opt.FeatureFocus {
		ntSvc.Sessions = ssSvc
		consumers = append(consumers, &eventlog.Consumer{Name: sessions.ConsumerName, Store: events, Tx: tx, Bus: b, Handle: ssSvc.HandleEvent, Logger: opt.Logger})
	}
	apphttp.Register(mux, apSvc, idSvc)
	qhttp.Register(mux, qSvc, idSvc, cvSvc, idSvc)
	fileshttp.Register(mux, fiSvc, idSvc)
	githttp.Register(mux, gitSvc, idSvc)
	ruleshttp.Register(mux, rlSvc, idSvc, opt.FeatureFocus)
	noteshttp.Register(mux, ntSvc, idSvc)
	drafthttp.Register(mux, drSvc, idSvc)
	savedhttp.Register(mux, svSvc, cvSvc, idSvc)
	activityhttp.Register(mux, acSvc, idSvc)
	calFetcher := opt.CalendarFetcher
	if calFetcher == nil {
		calFetcher = plannerfetch.Safe{}
	}
	plSvc := &planner.Service{Store: plStore, Directory: idSvc, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock,
		Fetcher: calFetcher}
	plannerhttp.Register(mux, plSvc, idSvc)
	dechttp.Register(mux, dcSvc, idSvc)
	leaseshttp.Register(mux, lsSvc, idSvc)
	if opt.FeatureFocus {
		projectshttp.Register(mux, pjSvc, idSvc, hoSvc)
		planshttp.Register(mux, pnSvc, idSvc)
		registerFocus(mux, idSvc, pnSvc, pjSvc, wkSvc, dpSvc, qSvc, opt.Clock)
	}
	sidebarhttp.Register(mux, sbSvc, idSvc)
	compactionhttp.Register(mux, cmSvc, idSvc)
	delegationhttp.Register(mux, dgSvc, idSvc)
	searchhttp.Register(mux, seSvc, idSvc)
	secSvc := &secrets.Service{Store: secStore, Keys: opt.SecretKeys, Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock}
	mcpClient := &mcpremote.Client{Policy: opt.EgressPolicy, Clock: opt.Clock, Version: Version}
	remote := opt.WorkshopRemote
	if remote == nil {
		remote = mcpClient
	}
	oauthClient := opt.WorkshopOAuth
	if oauthClient == nil {
		oauthClient = mcpClient
	}
	fetcher := opt.WorkshopFetcher
	if fetcher == nil {
		fetcher = &mcpremote.Fetcher{Policy: opt.EgressPolicy}
	}
	wsSvc := &workshop.Service{Store: wsStore, Secrets: secSvc, Remote: remote, OAuth: oauthClient, PublicURL: opt.PublicURL,
		Approvals: apSvc, Directory: idSvc,
		Events: events, Bus: b, Tx: tx, IDs: opt.IDs, Clock: opt.Clock, Logger: opt.Logger,
		Engine: opt.ExtEngine, Compiler: compile.Esbuild{}, Fetcher: fetcher, Bots: idSvc, Limits: opt.ExtLimits,
		Budget: func(ctx context.Context, workspaceID ids.ID) (*int, error) {
			u, err := fiSvc.StorageState(ctx, workspaceID)
			if err != nil || u.Plan == nil || u.Plan.ExtCallsMonth <= 0 {
				return nil, err
			}
			n := u.Plan.ExtCallsMonth
			return &n, nil
		}}
	wsSvc.Channels = cvSvc
	wsSvc.Wiki = wiSvc
	wsSvc.Actors = idSvc
	wsSvc.Hosts = workshopHostLookup{hoSvc}
	wsSvc.Stdio = workshopStdioRelay{hostMCP}
	wsSvc.Archives = mcpArchiveStore
	wsSvc.Multitenant = opt.Multitenant
	hoSvc.MCPServers = hostMCPServerAdapter{wsSvc}
	hosthttp.RegisterMCP(mux, hoSvc, hostMCP, wsSvc)
	consumers = append(consumers, &eventlog.Consumer{Name: workshop.ConsumerName, Store: events, Tx: tx, Bus: b,
		Handle: wsSvc.HandleEvent, Logger: opt.Logger})
	workshophttp.Register(mux, wsSvc, idSvc)
	registerCore := func(s *mcp.Server, actor identity.Actor, r *http.Request) {
		current := func(ctx context.Context) (identity.Actor, error) { return idSvc.Current(ctx, actor.ID) }
		delmcp.Register(s, dlSvc, current)
		convmcp.Register(s, cvSvc, idSvc, current, r)
		appmcp.Register(s, apSvc, current, r.Header)
		wikimcp.Register(s, wiSvc, current)
		qmcp.Register(s, qSvc, cvSvc, current)
		filesmcp.Register(s, fiSvc, cvSvc, current)
		gitmcp.Register(s, gitSvc, current)
		previewmcp.Register(s, prSvc, current)
		notesmcp.Register(s, ntSvc, current, r)
		if opt.FeatureFocus {
			sessionsmcp.Register(s, ssSvc, idSvc, current, r)
		}
		plannermcp.Register(s, plSvc, current)
		decmcp.Register(s, dcSvc, current, r)
		leasesmcp.Register(s, lsSvc, current)
		if opt.FeatureFocus {
			projectsmcp.Register(s, pjSvc, current)
			plansmcp.Register(s, pnSvc, current)
			workmcp.Register(s, wkSvc, idSvc, current)
			qmcp.RegisterPlan(s, qSvc, current)
			deploymcp.Register(s, dpSvc, current)
		}
		searchmcp.Register(s, seSvc, current)
		hostsmcp.Register(s, hoSvc, idSvc, current)
		workshopmcp.RegisterAutomations(s, wsSvc, actor, current, r)
	}
	// ctx.colony in an extension's code: Colonyhall's own tools as the
	// calling actor, through an in-memory MCP session, so every check of a
	// tool applies exactly as for an agent (round 56b).
	wsSvc.Core = workshopmcp.CoreCaller(Version, registerCore)
	mcpHandler := mcpserver.Handler(idSvc, Version, func(s *mcp.Server, actor identity.Actor, r *http.Request) {
		registerCore(s, actor, r)
		current := func(ctx context.Context) (identity.Actor, error) { return idSvc.Current(ctx, actor.ID) }
		workshopmcp.Register(s, wsSvc, actor, current, r, opt.Logger)
		workshopmcp.RegisterBuilder(s, wsSvc, actor, current, r)
		if opt.FeatureFocus && actor.Kind == identity.KindAgent && policy.IsFocusRole(actor.AgentRole) {
			role := policy.AgentRole(actor.AgentRole)
			s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
				return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
					if method == "tools/call" {
						if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && !policy.AllowedMCPTool(role, p.Name) {
							return nil, fmt.Errorf("tool %q is not allowed for role %s", p.Name, role)
						}
					}
					res, err := next(ctx, method, req)
					if err != nil || method != "tools/list" {
						return res, err
					}
					if lr, ok := res.(*mcp.ListToolsResult); ok {
						filtered := make([]*mcp.Tool, 0, len(lr.Tools))
						for _, t := range lr.Tools {
							if policy.AllowedMCPTool(role, t.Name) {
								filtered = append(filtered, t)
							}
						}
						lr.Tools = filtered
					}
					return res, nil
				}
			})
		}
	}, func(ctx context.Context, actor identity.Actor) (string, error) {
		text, err := rlSvc.InstructionsForActor(ctx, actor)
		if err != nil || actor.Kind != identity.KindAgent {
			return text, err
		}
		out := text + searchmcp.Hint
		if opt.FeatureFocus {
			out += "\n\n" + agentrules.FocusOutputFormatRules
		}
		return out, nil
	}, opt.Logger, opt.Multitenant)
	for _, method := range []string{"GET", "POST", "DELETE"} {
		mux.Handle(method+" /mcp", mcpHandler)
	}
	gw := &gateway.Gateway{
		Events:         events,
		Bus:            b,
		Auth:           idSvc,
		Conversation:   cvSvc,
		Directory:      idSvc,
		Clock:          opt.Clock,
		Logger:         opt.Logger,
		OriginPatterns: opt.OriginPatterns,
	}
	fiSvc.FsPusher = gw
	fiSvc.Logger = opt.Logger
	mux.Handle("GET /ws/ui", gw)
	mux.Handle("POST /api/v1/agent/activity", httpx.RequireAuth(idSvc, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.AgentActivityRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		var threadRootID ids.ID
		if in.ThreadRootId != nil {
			threadRootID = ids.ID(*in.ThreadRootId)
		}
		err := gw.ReportActivity(r.Context(), httpx.Actor(r), ids.ID(in.ChannelId), threadRootID, string(in.State))
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	mux.Handle("POST /api/v1/agent/progress", httpx.RequireAuth(idSvc, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in apispec.AgentProgressRequest
		if err := httpx.Decode(r, &in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		if err := gw.ReportProgress(r.Context(), httpx.Actor(r), in); err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	mux.Handle("GET /api/v1/channels/{channelId}/progress", httpx.RequireAuth(idSvc, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chID, err := ids.Parse(r.PathValue("channelId"))
		if err != nil {
			httpx.Error(w, r, &httpx.BadRequest{Detail: "invalid channel id"})
			return
		}
		runs, err := gw.ChannelProgress(r.Context(), httpx.Actor(r), chID)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, apispec.ChannelProgressResponse{Runs: runs})
	})))
	registerOverview(mux, idSvc, cvSvc, hoSvc, ruSvc, ntSvc, lsSvc, qSvc, dlSvc, gw, opt.Clock)
	registerAgents(mux, idSvc, agSvc, opt.FeatureFocus)
	dsSvc := &dbstats.Service{Store: dsStore, Clock: opt.Clock}
	registerVersion(mux, cmp.Or(opt.SourceURL, config.DefaultSourceURL), apispec.Features{Focus: opt.FeatureFocus})
	registerStatus(mux, statusDeps{Identity: idSvc, Hosts: hoSvc, Schedules: scStore, Compactions: cmStore, DBStats: dsSvc, Events: events,
		Consumers: consumers, Gateway: gw, HostGateway: hostGw, Ready: ready, Clock: opt.Clock, StartedAt: opt.Clock.Now(), GiteaOn: gitProv != nil,
		WebhookOn: opt.GiteaWebhookSecret != "", MaxUploadMB: cmp.Or(opt.MaxUploadMB, files.DefaultMaxUploadMB), Search: seSvc,
		Multitenant: opt.Multitenant, LoginAllowlist: opt.LoginAllowlist, TrustedProxies: len(opt.TrustedProxies) > 0})

	var frameSrc []string
	switch {
	case opt.PreviewOrigin != "":
		frameSrc = []string{strings.TrimRight(opt.PreviewOrigin, "/")}
	case previewLinks.Port != "":
		frameSrc = []string{"http://*:" + previewLinks.Port, "https://*:" + previewLinks.Port}
	}
	handler := httpserver.NewWithOptions(mux, ready, opt.Logger, httpserver.Options{Timeouts: opt.HTTPTimeouts, FrameSrc: frameSrc, HSTS: opt.SecureCookies})
	var previewHandler http.Handler
	if opt.PreviewAddr != "" {
		pmux := http.NewServeMux()
		nets := opt.PreviewNets
		if len(nets) == 0 {
			nets = previewhttp.DefaultNets
		}
		previewhttp.RegisterProxy(pmux, prSvc, idSvc, opt.Logger, nets)
		previewHandler = httpserver.PreviewHandler(pmux, opt.Logger)
	}
	var opSvc *operator.Service
	if opt.Multitenant {
		// Round 51: a suspended workspace's schedules wait (the loop runs
		// in system mode, so the list covers every workspace).
		scSvc.Suspended = func(ctx context.Context) ([]ids.ID, error) {
			list, err := idStore.ListWorkspaces(ctx)
			var out []ids.ID
			for _, w := range list {
				if w.State == identity.WorkspaceSuspended {
					out = append(out, w.ID)
				}
			}
			return out, err
		}
		// Round 51: the operator lives on admin.<base domain>, with its own
		// routes only; the customers' API is not there.
		// The overview reads in the operator scope itself: Postgres through
		// colony_operator_overview(); the in-memory stores (no row-level
		// security) count from the modules' stores.
		overview, ok := opStore.(operator.Overview)
		if !ok {
			overview = &memoryOverview{identity: idSvc, idStore: idStore, hosts: hoStore, files: fiSvc, audit: auStore}
		}
		opSvc = &operator.Service{Store: opStore, Tx: tx, Keys: opt.SecretKeys, Limiter: idSvc, Clock: opt.Clock, IDs: opt.IDs,
			DevAccess: opt.OperatorDevAccess, BreakGlass: breakGlass{identity: idSvc},
			Customers: &customers{identity: idSvc, files: fiSvc, overview: overview, clock: opt.Clock,
				closeWorkspace: func(id ids.ID) {
					n, h := gw.CloseWorkspace(id), hostGw.CloseWorkspace(id)
					opt.Logger.Info("workspace suspended: sockets closed", "workspace", id, "browsers_and_agents", n, "guards", h)
				}}}
		adminMux := http.NewServeMux()
		ophttp.Register(adminMux, opSvc, ophttp.Options{SecureCookies: opt.SecureCookies,
			Database: func(ctx context.Context) (apispec.OperatorDatabase, error) {
				return operatorDatabase(ctx, ready, dsSvc)
			}})
		adminMux.Handle("GET /{$}", http.RedirectHandler("/agent/", http.StatusFound))
		admin := httpserver.NewWithOptions(adminMux, ready, opt.Logger, httpserver.Options{Timeouts: opt.HTTPTimeouts, HSTS: opt.SecureCookies})
		handler = tenantHandler(opt.BaseDomain, opt.SecureCookies, idStore, handler, admin, opt.OperatorAllowlist)
		if previewHandler != nil {
			// <slug>.<base domain> on the preview port: that workspace only.
			previewHandler = tenantHandler(opt.BaseDomain, opt.SecureCookies, idStore, previewHandler, http.NotFoundHandler(), opt.OperatorAllowlist)
		}
	}
	if previewHandler != nil {
		previewHandler = clientip.Resolver{Trusted: opt.TrustedProxies}.Handler(previewHandler)
	}
	// Outermost: everything after it (the tenant layer, the limits, the
	// logs) sees the same client address (round 40).
	handler = clientip.Resolver{Trusted: opt.TrustedProxies}.Handler(handler)
	return &App{
		Handler:        handler,
		PreviewHandler: previewHandler,
		Identity:       idSvc,
		Conversation:   cvSvc,
		Workshop:       wsSvc,
		Secrets:        secSvc,
		Delivery:       dlSvc,
		Audit:          auSvc,
		Hosts:          hoSvc,
		Schedule:       scSvc,
		TestRuns:       trSvc,
		Approval:       apSvc,
		Wiki:           wiSvc,
		Question:       qSvc,
		Files:          fiSvc,
		Git:            gitSvc,
		Preview:        prSvc,
		AgentRules:     rlSvc,
		Notes:          ntSvc,
		Sessions:       ssSvc,
		Drafts:         drSvc,
		Saved:          svSvc,
		Activity:       acSvc,
		Planner:        plSvc,
		calRefresh:     opt.CalendarRefresh,
		featureFocus:   opt.FeatureFocus,
		Decisions:      dcSvc,
		Leases:         lsSvc,
		Projects:       pjSvc,
		Plans:          pnSvc,
		Work:           wkSvc,
		Deploy:         dpSvc,
		Sidebar:        sbSvc,
		Compaction:     cmSvc,
		Delegation:     dgSvc,
		DBStats:        dsSvc,
		Operator:       opSvc,
		Runs:           ruSvc,
		Search:         seSvc,
		Indexer:        seIdx,
		Gateway:        gw,
		HostGateway:    hostGw,
		HostFs:         hostFs,
		HostMCP:        hostMCP,
		HostLogin:      hostLogin,
		logger:         opt.Logger,
		Consumers:      consumers,
		Events:         events,
		Bus:            b,
		close:          closeAll,
	}, nil
}

// MarkFocusStarted records, for every workspace that has not run with
// Focus on yet, that it does from now: the Focus session metrics count
// from then. Run calls it with Focus on.
func (a *App) MarkFocusStarted(ctx context.Context) {
	if err := a.Identity.MarkFocusStarted(system.Context(ctx)); err != nil && ctx.Err() == nil {
		a.logger.Warn("focus: start not recorded", "err", err)
	}
}

// Run starts the background consumers and blocks until ctx is cancelled.
func (a *App) Run(ctx context.Context) error {
	// The background work is for every workspace; each loop and consumer
	// narrows to one workspace per item it handles (round 45).
	ctx = system.Context(ctx)
	if a.featureFocus {
		a.MarkFocusStarted(ctx)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.Schedule.Loop(ctx, 15*time.Second, a.logger.Info)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.Question.Loop(ctx, 15*time.Second, a.logger.Info)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.Planner.Loop(ctx, a.calRefresh)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.Saved.Loop(ctx, 15*time.Second, a.logger.Info)
	}()
	if a.Work != nil && a.Work.Git != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.Work.IntegrationLoop(ctx, work.IntegrationInterval, a.logger.Info)
		}()
	}
	if a.Work != nil && a.featureFocus {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.Work.BudgetLoop(ctx, 30*time.Second, a.logger.Info)
		}()
		// The supervisor's rule-based signals and combined notices (docs/27 11).
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.Work.SupervisionLoop(ctx, work.SupervisionInterval, a.logger.Info)
		}()
	}
	if a.Deploy != nil && a.featureFocus {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				_, _ = a.Deploy.ExpireDue(ctx)
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if a.Files != nil {
					_, _ = a.Files.SweepPending(ctx)
				}
			}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.Search.RunEmbedder(ctx)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		// The search log is kept 30 days.
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			if n, err := a.Search.PurgeLogs(ctx); err != nil && ctx.Err() == nil {
				a.logger.Warn("search: log purge failed", "err", err)
			} else if n > 0 {
				a.logger.Info("search: old log rows removed", "rows", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.maintenanceLoop(ctx, maintenanceInterval)
	}()
	// Round 56c: the Workshop's routines (cron ticks and the run queue).
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.Workshop.RoutineLoop(ctx, 5*time.Second)
	}()
	for _, c := range a.Consumers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.Run(ctx)
		}()
	}
	wg.Wait()
	return nil
}

// Drain runs every consumer until it has processed all current events.
// Tests use it to make the asynchronous parts deterministic.
func (a *App) Drain(ctx context.Context) error {
	ctx = system.Context(ctx)
	for pass := 0; pass < 10; pass++ {
		var anyProcessed bool
		for _, c := range a.Consumers {
			offsetBefore, _ := c.Store.Offset(ctx, c.Name)
			if err := c.Drain(ctx); err != nil {
				return err
			}
			offsetAfter, _ := c.Store.Offset(ctx, c.Name)
			if offsetAfter > offsetBefore {
				anyProcessed = true
			}
		}
		if !anyProcessed {
			break
		}
	}
	return nil
}

// Close releases resources.
func (a *App) Close() { a.close() }

// Development seed: fixed credentials so a local stack is usable immediately.
// Never enable on a reachable server.
const (
	DevAdminToken    = "col_dev_admin_token_do_not_use_in_production"
	DevAgentToken    = "col_dev_agent_token_do_not_use_in_production"
	DevAdminPassword = "colonyhall-dev-password"
)

// SeedDev creates a workspace with @norbi (owner), @fake-agent and #general,
// unless the admin token already works.
func (a *App) SeedDev(ctx context.Context) error {
	ctx = system.Context(ctx) // creates the dev workspace and looks it up
	if owner, err := a.Identity.Authenticate(ctx, DevAdminToken); err == nil {
		// Already seeded; databases seeded before passwords existed get one now.
		if _, err := a.Identity.Store.Credential(ctx, owner.ID); errors.Is(err, db.ErrNotFound) {
			return a.Identity.ResetPassword(ctx, owner.ID, DevAdminPassword)
		}
		return nil
	} else if !errors.Is(err, identity.ErrUnauthorized) {
		return err
	}
	_, owner, _, err := a.Identity.Bootstrap(ctx, "colonyhall", "", "norbi", "Norbi", DevAdminToken)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	ctx = db.WithWorkspace(ctx, owner.WorkspaceID) // the rest happens inside the new workspace
	if err := a.Identity.ResetPassword(ctx, owner.ID, DevAdminPassword); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	agent, _, err := a.Identity.CreateAgentActor(ctx, owner, identity.AgentActorInput{
		Handle: "fake-agent", DisplayName: "Fake agent", WithToken: true, Secret: DevAgentToken,
	})
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	ch, err := a.Conversation.CreateChannel(ctx, owner, "general", "", conversation.KindPublic)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	return a.Conversation.AddMember(ctx, owner, ch.ID, agent.ID, true)
}

// checkDatabaseRole makes sure row-level security applies to the server's
// database role (round 45): a superuser or a BYPASSRLS role skips it even
// on forced tables. Multi-tenant mode refuses to start with such a role; a
// single-team server only warns (installs from before round 45 connect as
// the database superuser; docs/23-elkulonites.md, 6).
func checkDatabaseRole(ctx context.Context, pg *db.Postgres, opt Options) error {
	var role string
	var super, bypass bool
	err := pg.Pool.QueryRow(ctx, "SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&role, &super, &bypass)
	if err != nil {
		return fmt.Errorf("db: read the role: %w", err)
	}
	if !super && !bypass {
		return nil
	}
	if opt.Multitenant {
		return fmt.Errorf("db: role %q bypasses row-level security (superuser or BYPASSRLS); multi-tenant mode needs a role without it (docs/23-elkulonites.md)", role)
	}
	opt.Logger.Warn("the database role bypasses row-level security; the workspace isolation in the database is off (docs/23-elkulonites.md)",
		"role", role, "superuser", super, "bypassrls", bypass)
	return nil
}
