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
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	mpg "github.com/aice09/plm-platform/services/api/internal/membership/adapters/postgres"
	mapp "github.com/aice09/plm-platform/services/api/internal/membership/application"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/organization/adapters/mock"
	orgpg "github.com/aice09/plm-platform/services/api/internal/organization/adapters/postgres"
	"github.com/aice09/plm-platform/services/api/internal/organization/adapters/talaan"
	"github.com/aice09/plm-platform/services/api/internal/outbox"
	ptpg "github.com/aice09/plm-platform/services/api/internal/participation/adapters/postgres"
	ptapp "github.com/aice09/plm-platform/services/api/internal/participation/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/config"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	ppg "github.com/aice09/plm-platform/services/api/internal/project/adapters/postgres"
	papp "github.com/aice09/plm-platform/services/api/internal/project/application"
	rmsmock "github.com/aice09/plm-platform/services/api/internal/rms/adapters/mock"
	rmspg "github.com/aice09/plm-platform/services/api/internal/rms/adapters/postgres"
	rmsapp "github.com/aice09/plm-platform/services/api/internal/rms/application"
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
	GovRepo    *gpg.Repository
	ProjRepo   *ppg.Repository
	Clock      kernel.Clock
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

// Wire builds the application services over db and dir.
func Wire(db *database.DB, dir organization.Directory, clock kernel.Clock, codePrefix string) *App {
	memRepo := &mpg.Repository{DB: db}
	catalog := &mpg.Catalog{DB: db, TTL: 30 * time.Second}
	az := &authz.Authorizer{Members: memRepo, Catalog: catalog, Clock: clock}
	projRepo := &ppg.Repository{DB: db, Clock: clock}
	govRepo := &gpg.Repository{DB: db}
	gov := &gapp.Service{UoW: db, Repo: govRepo, Policies: govRepo, Audit: db, Clock: clock}
	partRepo := &ptpg.Repository{DB: db}
	projects := &papp.Service{UoW: db, Repo: projRepo, Events: db, Codes: &ppg.Codes{DB: db}, Directory: dir,
		Authz: az, Approvals: gov, Participations: partRepo, Catalog: &ppg.Catalog{DB: db}, Audit: db,
		Clock: clock, CodePrefix: codePrefix}
	members := &mapp.Service{UoW: db, Repo: memRepo, Projects: projRepo, Catalog: catalog, RoleWrites: catalog, Audit: db,
		Directory: dir, Authz: az, Approvals: gov, Clock: clock}
	depts := &ptapp.Service{UoW: db, Repo: partRepo, Projects: projRepo, Directory: dir, Authz: az, Approvals: gov, Clock: clock}
	// The RMS port stays nil (requests answer 503) until ConnectRMS is called.
	rms := &rmsapp.Service{UoW: db, Repo: &rmspg.Repository{DB: db}, Projects: projRepo, Authz: az, Clock: clock}
	gov.Projects = projectFacts{repo: projRepo, az: az}
	fin := &fapp.Service{UoW: db, Repo: &fpg.Repository{DB: db}, Projects: projRepo, Directory: dir, Authz: az, Approvals: gov, Clock: clock}
	gov.Executors = map[string]gapp.Executor{"project": projects, "membership": members, "participation": depts, "finance": fin}
	return &App{DB: db, Directory: dir, Projects: projects, Members: members, Department: depts, Finance: fin, Governance: gov,
		RMS: rms, GovRepo: govRepo, ProjRepo: projRepo, Clock: clock}
}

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

// projectFacts adapts the project repository and policy to governance's port.
type projectFacts struct {
	repo *ppg.Repository
	az   *authz.Authorizer
}

func (f projectFacts) InitiatorOf(ctx context.Context, id kernel.ID) (kernel.ExternalRef, error) {
	p, err := f.repo.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return p.State().Origin.InitiatorID, nil
}

func (f projectFacts) CanRead(ctx context.Context, sub identity.Subject, id kernel.ID) (bool, error) {
	p, err := f.repo.Get(ctx, id)
	if err != nil {
		return false, err
	}
	perms, err := f.az.Permissions(ctx, sub, p.State())
	return perms[authz.ProjectRead], err
}

// HTTPHandler builds the API handler.
func (a *App) HTTPHandler(log *slog.Logger, auth transport.Authenticator) http.Handler {
	h := &transport.Handlers{Projects: a.Projects, Members: a.Members, Department: a.Department, Finance: a.Finance, Governance: a.Governance, GovRepo: a.GovRepo,
		RMS: a.RMS, Directory: a.Directory, Chain: a.DB, Integration: map[string]transport.HealthCheck{
			"postgres": func(ctx context.Context) error { return a.DB.Pool.Ping(ctx) },
			"talaan": func(ctx context.Context) error {
				_, err := a.Directory.Organizations(ctx)
				return err
			},
		}}
	return (&transport.Server{Log: log, Auth: auth, DB: a.DB, API: h}).Handler()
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
