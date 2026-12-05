// Package bootstrap is the composition root: it builds adapters, wires them
// into application services through their ports, and nothing else.
package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	fpg "github.com/aice09/plm-platform/services/api/internal/finance/adapters/postgres"
	fapp "github.com/aice09/plm-platform/services/api/internal/finance/application"
	gpg "github.com/aice09/plm-platform/services/api/internal/governance/adapters/postgres"
	gapp "github.com/aice09/plm-platform/services/api/internal/governance/application"
	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	mpg "github.com/aice09/plm-platform/services/api/internal/membership/adapters/postgres"
	mapp "github.com/aice09/plm-platform/services/api/internal/membership/application"
	opspg "github.com/aice09/plm-platform/services/api/internal/operations/adapters/postgres"
	opsapp "github.com/aice09/plm-platform/services/api/internal/operations/application"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	ldapadapter "github.com/aice09/plm-platform/services/api/internal/organization/adapters/ldap"
	"github.com/aice09/plm-platform/services/api/internal/organization/adapters/mock"
	orgpg "github.com/aice09/plm-platform/services/api/internal/organization/adapters/postgres"
	"github.com/aice09/plm-platform/services/api/internal/organization/adapters/talaan"
	oapp "github.com/aice09/plm-platform/services/api/internal/organization/application"
	"github.com/aice09/plm-platform/services/api/internal/outbox"
	ptpg "github.com/aice09/plm-platform/services/api/internal/participation/adapters/postgres"
	ptapp "github.com/aice09/plm-platform/services/api/internal/participation/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/config"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/internal/platform/secrets"
	ppg "github.com/aice09/plm-platform/services/api/internal/project/adapters/postgres"
	papp "github.com/aice09/plm-platform/services/api/internal/project/application"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
	rmsmock "github.com/aice09/plm-platform/services/api/internal/rms/adapters/mock"
	rmspg "github.com/aice09/plm-platform/services/api/internal/rms/adapters/postgres"
	rmsapp "github.com/aice09/plm-platform/services/api/internal/rms/application"
	sharingalarm "github.com/aice09/plm-platform/services/api/internal/sharing/adapters/alarm"
	sharingmock "github.com/aice09/plm-platform/services/api/internal/sharing/adapters/mock"
	sharingapp "github.com/aice09/plm-platform/services/api/internal/sharing/application"
	transport "github.com/aice09/plm-platform/services/api/internal/transport/http"
)

// App is the wired application.
type App struct {
	DB         *database.DB
	Directory  organization.Directory
	Projects   *papp.Service
	Members    *mapp.Service
	Department *ptapp.Service
	Finance    *fapp.Service
	Governance *gapp.Service
	RMS        *rmsapp.Service
	Sharing    *sharingapp.Service
	Owners     *oapp.Service
	// DirectorySync copies the source into the directory tables; the worker runs it (ADR-0021).
	DirectorySync      *oapp.SyncService
	DirectorySyncStore *orgpg.SyncStore
	// DirectorySource administers the stored directory source (ADR-0021): the API, and the start-up check.
	DirectorySource *oapp.SourceService
	// DirectoryLocal administers the directory tables in local mode (ORG-5, ADR-0021).
	DirectoryLocal *oapp.LocalService
	// storedSource picks the worker's source per run; ConnectSecrets gives it the key.
	storedSource *oapp.StoredSource
	Ops          *opsapp.Service
	Catalog      *mpg.Catalog
	GovRepo      *gpg.Repository
	ProjRepo     *ppg.Repository
	Clock        kernel.Clock
}

func Directory(cfg config.Config) (organization.Directory, error) {
	switch cfg.TalaanMode {
	case "http":
		return talaan.New(talaan.Config{URL: cfg.TalaanURL, Username: cfg.TalaanUsername, Password: cfg.TalaanPassword,
			BaseDN: cfg.TalaanBaseDN, CAFile: cfg.TalaanCAFile})
	case "mock":
		if cfg.TalaanFixtures == "" {
			return mock.New(), nil
		}
		return mock.Load(cfg.TalaanFixtures)
	}
	return nil, fmt.Errorf("unknown PLM_TALAAN_MODE %q", cfg.TalaanMode)
}

// Wire builds the application services over db. source is the configured directory adapter: services read
// through the cutover gate (the tables once a sync has succeeded), and the sync reads source directly.
func Wire(db *database.DB, source organization.Directory, clock kernel.Clock, codePrefix string) *App {
	tables := &orgpg.Directory{DB: db}
	syncStore := &orgpg.SyncStore{DB: db}
	// Until ConnectSecrets, no key is configured: a stored LDAP source then cannot be opened, and its run fails.
	disabled, _ := secrets.NewKeyring("", "")
	sourceStore := &orgpg.Source{DB: db}
	stored := &oapp.StoredSource{Store: sourceStore, Env: source, Secrets: disabled, NewLDAP: newLDAPSource}
	// A local source is PLM-managed: the tables answer as soon as the gate rechecks (ORG-5).
	dir := &oapp.Cutover{Source: source, Tables: tables, Succeeded: tables.HasSucceeded, Local: stored.LocalMode,
		Clock: clock, Recheck: 30 * time.Second}
	dirSync := &oapp.SyncService{Store: syncStore, Source: source, Sources: stored, Clock: clock}
	localStore := &orgpg.Local{DB: db}
	dirSource := &oapp.SourceService{UoW: db, Store: sourceStore, Sealer: disabled, Audit: db, Clock: clock, Tables: localStore}
	dirLocal := &oapp.LocalService{UoW: db, Store: localStore, Sources: sourceStore, Audit: db, Clock: clock}
	memRepo := &mpg.Repository{DB: db}
	catalog := &mpg.Catalog{DB: db, TTL: 30 * time.Second}
	az := &authz.Authorizer{Members: memRepo, Catalog: catalog, Clock: clock}
	projRepo := &ppg.Repository{DB: db, Clock: clock}
	govRepo := &gpg.Repository{DB: db}
	gov := &gapp.Service{UoW: db, Repo: govRepo, Policies: govRepo, Audit: db, Clock: clock, Authz: az}
	partRepo := &ptpg.Repository{DB: db}
	rms := &rmsapp.Service{UoW: db, Repo: &rmspg.Repository{DB: db}, Projects: projRepo, Authz: az, Clock: clock}
	projects := &papp.Service{UoW: db, Repo: projRepo, Events: db, Codes: &ppg.Codes{DB: db}, Directory: dir,
		Authz: az, Approvals: gov, Participations: partRepo, Catalog: &ppg.Catalog{DB: db}, Audit: db,
		Clock: clock, CodePrefix: codePrefix, Journal: db, LineageRepo: &ppg.Lineage{DB: db},
		Closure: closureFacts{members: memRepo, rms: rms, rmsRepo: rms.Repo, gov: govRepo}}
	// Data Sharing revalidates external grants; the port stays nil (no notices are sent) until ConnectDataSharing.
	// main.go sets the SHR-9 breaker threshold from PLM_SHARING_MISSING_THRESHOLD.
	sharing := &sharingapp.Service{UoW: db, Repo: memRepo, Projects: projRepo, Catalog: catalog, Directory: dir,
		Approvals: govRepo, Authz: az, Clock: clock, Alarm: sharingalarm.Logger{Log: slog.Default()}}
	members := &mapp.Service{UoW: db, Repo: memRepo, Projects: projRepo, Catalog: catalog, RoleWrites: catalog, Audit: db,
		Directory: dir, Authz: az, Approvals: gov, Clock: clock, Revalidator: sharing}
	depts := &ptapp.Service{UoW: db, Repo: partRepo, Projects: projRepo, Directory: dir, Authz: az, Approvals: gov, Clock: clock}
	// The RMS port stays nil (requests answer 503) until ConnectRMS is called.
	gov.Projects = projectFacts{repo: projRepo}
	fin := &fapp.Service{UoW: db, Repo: &fpg.Repository{DB: db}, Projects: projRepo, Directory: dir, Authz: az, Approvals: gov, Clock: clock}
	gov.Executors = map[string]gapp.Executor{"project": projects, "membership": members, "participation": depts, "finance": fin}
	owners := &oapp.Service{UoW: db, Store: &orgpg.Owners{DB: db}, Directory: dir, Audit: db, Clock: clock}
	ops := &opsapp.Service{Store: &opspg.Store{DB: db}, Clock: clock}
	return &App{DB: db, Directory: dir, Projects: projects, Members: members, Department: depts, Finance: fin, Governance: gov,
		RMS: rms, Sharing: sharing, Owners: owners, DirectorySync: dirSync, DirectorySyncStore: syncStore,
		DirectorySource: dirSource, DirectoryLocal: dirLocal, storedSource: stored, Ops: ops,
		Catalog: catalog, GovRepo: govRepo, ProjRepo: projRepo, Clock: clock}
}

// newLDAPSource builds the LDAP client of one sync run from the stored source (ADR-0021).
func newLDAPSource(s oapp.LDAPSettings) (oapp.SyncSource, error) {
	c, err := ldapadapter.New(ldapadapter.Config{URL: s.URL, BindDN: s.BindDN, BindPassword: s.BindPassword,
		BaseDN: s.BaseDN, CAPEM: s.CAPEM})
	if err != nil {
		return nil, fmt.Errorf("directory source: %w", err)
	}
	return c, nil
}

// ConnectSecrets gives the directory source its key: the admin API seals the bind password with it, and the
// worker opens it. Until it is called the key is disabled.
func (a *App) ConnectSecrets(k *secrets.Keyring) {
	a.DirectorySource.Sealer = k
	a.storedSource.Secrets = k
}

// CheckDirectorySource refuses start-up when the stored directory source is LDAP and its bind password cannot be
// opened with the configured keys (ADR-0021). With no stored source, or local mode, it passes.
func (a *App) CheckDirectorySource(ctx context.Context) error {
	r, err := a.DirectorySource.Store.Read(ctx, false)
	if err != nil {
		return err
	}
	if r == nil || r.Mode != oapp.ModeLDAP {
		return nil
	}
	if !a.DirectorySource.Sealer.Enabled() {
		return fmt.Errorf("the directory source is ldap but PLM_SECRETS_KEY is not configured")
	}
	if _, err := a.DirectorySource.Sealer.Open(r.PasswordCiphertext); err != nil {
		return fmt.Errorf("the directory source is ldap but its bind password cannot be opened with PLM_SECRETS_KEY or PLM_SECRETS_KEY_PREVIOUS")
	}
	return nil
}

// DataSharingPort builds the Data Sharing adapter selected by PLM_DATA_SHARING_MODE.
// "disabled" yields nil: revocations are still made in PLM, and their notices wait until a port is connected.
func DataSharingPort(cfg config.Config) (sharingapp.Port, error) {
	switch cfg.DataSharingMode {
	case "disabled", "":
		return nil, nil
	case "mock":
		return sharingmock.New(), nil
	}
	return nil, fmt.Errorf("unknown PLM_DATA_SHARING_MODE %q", cfg.DataSharingMode)
}

// ConnectDataSharing installs the Data Sharing adapter. Call it before the worker starts.
func (a *App) ConnectDataSharing(p sharingapp.Port) { a.Sharing.Port = p }

// RMSPort builds the Resource Management adapter selected by PLM_RMS_MODE.
// "disabled" yields nil, which makes resource endpoints answer 503.
func RMSPort(cfg config.Config) (rmsapp.Port, error) {
	switch cfg.RMSMode {
	case "disabled", "":
		return nil, nil
	case "mock":
		return rmsmock.New(), nil
	}
	return nil, fmt.Errorf("unknown PLM_RMS_MODE %q", cfg.RMSMode)
}

// ConnectRMS installs the RMS adapter. Call it before the handler and worker start.
func (a *App) ConnectRMS(p rmsapp.Port) { a.RMS.Port = p }

// projectFacts adapts the project repository to governance's port.
type projectFacts struct {
	repo *ppg.Repository
}

func (f projectFacts) State(ctx context.Context, id kernel.ID) (pdomain.State, error) {
	p, err := f.repo.Get(ctx, id)
	if err != nil {
		return pdomain.State{}, err
	}
	return p.State(), nil
}

// closureFacts gathers what the closure checklist counts, from the membership, RMS and governance stores.
type closureFacts struct {
	members *mpg.Repository
	rms     *rmsapp.Service
	rmsRepo rmsapp.Repository
	gov     *gpg.Repository
}

func (c closureFacts) ClosureFacts(ctx context.Context, projectID kernel.ID, now time.Time, exclude kernel.ID) (pdomain.ClosureFacts, error) {
	var f pdomain.ClosureFacts
	// Not bounded by valid_from: a future-dated external grant becomes effective on the closed project.
	ms, err := c.members.List(ctx, projectID, nil, false) // status ACTIVE: not removed, not yet expired
	if err != nil {
		return f, err
	}
	for _, m := range ms {
		ended := m.ValidUntil != nil && !m.ValidUntil.After(now)
		if m.Relationship != string(identity.Internal) && !ended && m.RemovedAt == nil {
			f.ActiveExternalMemberships++
		}
	}
	f.ResourcesChecked = c.rms.Enabled()
	if f.ResourcesChecked {
		reqs, err := c.rmsRepo.List(ctx, projectID)
		if err != nil {
			return f, err
		}
		for _, r := range reqs {
			if !r.Status.Terminal() {
				f.OpenResourceRequests++
			}
		}
		rs, err := c.rmsRepo.Resources(ctx, projectID)
		if err != nil {
			return f, err
		}
		f.ProjectedResources = len(rs)
	}
	lf := gapp.ListFilter{ProjectID: &projectID, Status: string(gdomain.Pending), Limit: 200}
	for {
		page, err := c.gov.List(ctx, lf)
		if err != nil {
			return f, err
		}
		for _, a := range page.Items {
			if a.ID != exclude {
				f.PendingApprovals++
			}
		}
		if page.NextCursor == "" {
			return f, nil
		}
		lf.Cursor = page.NextCursor
	}
}

// HTTPHandler builds the API handler.
func (a *App) HTTPHandler(log *slog.Logger, auth transport.Authenticator, limit *transport.RateLimiter, cursors *transport.CursorCodec) http.Handler {
	h := &transport.Handlers{Projects: a.Projects, Members: a.Members, Department: a.Department, Finance: a.Finance, Governance: a.Governance,
		RMS: a.RMS, Owners: a.Owners, Ops: a.Ops, DirectorySync: a.DirectorySync, DirectorySource: a.DirectorySource,
		DirectoryLocal: a.DirectoryLocal,
		Directory:      a.Directory, Chain: a.DB,
		Cursors: cursors, Log: log, Integration: map[string]transport.HealthCheck{
			"postgres": func(ctx context.Context) error { return a.DB.Pool.Ping(ctx) },
			// The source itself, not the cutover gate: after cutover the gate reads the tables, which answer when the
			// directory is down.
			"talaan": func(ctx context.Context) error {
				_, err := a.DirectorySync.Source.Organizations(ctx)
				return err
			},
		}}
	return (&transport.Server{Log: log, Auth: auth, DB: a.DB, API: h, Limit: limit}).Handler()
}

// Publisher builds the outbox publisher.
func (a *App) Publisher(cfg config.Config, log *slog.Logger) *outbox.Publisher {
	return &outbox.Publisher{DB: a.DB, URLs: cfg.OutboxURLs, Secret: []byte(cfg.OutboxSecret),
		Client: &http.Client{Timeout: 15 * time.Second}, Log: log, Batch: 100, MaxWait: time.Hour}
}

// Reconcile runs one directory reconciliation pass.
func (a *App) Reconcile(ctx context.Context) (organization.ReconcileResult, error) {
	return organization.Reconcile(ctx, a.Directory, &orgpg.Store{DB: a.DB, Clock: a.Clock}, a.Clock)
}
