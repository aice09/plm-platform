// Command plm runs the PLM API (serve), background worker (worker) or the
// database migrations (migrate). One binary, one image.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/aice09/plm-platform/services/api/internal/bootstrap"
	"github.com/aice09/plm-platform/services/api/internal/identity/adapters/oidc"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	opsapp "github.com/aice09/plm-platform/services/api/internal/operations/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/config"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
	"github.com/aice09/plm-platform/services/api/internal/platform/observability"
	"github.com/aice09/plm-platform/services/api/internal/platform/secrets"
	transport "github.com/aice09/plm-platform/services/api/internal/transport/http"
	"github.com/aice09/plm-platform/services/api/migrations"
)

// set with -ldflags "-X main.version=... -X main.commit=..."
var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: plm serve|worker|migrate|version")
		os.Exit(2)
	}
	cmd := os.Args[1]
	if cmd == "version" {
		fmt.Println(version)
		return
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid configuration:", err)
		os.Exit(2)
	}
	log := observability.Logger(cfg.LogLevel).With("cmd", cmd, "version", version, "commit", commit)
	if err := cfg.Validate(cmd); err != nil {
		log.Error("invalid configuration", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "migrate":
		err = migrate(ctx, cfg, log)
	case "serve":
		err = serve(ctx, cfg, log)
	case "worker":
		err = work(ctx, cfg, log)
	default:
		err = fmt.Errorf("unknown command %q", cmd)
	}
	if err != nil {
		log.Error("exit", "err", err)
		os.Exit(1)
	}
}

func migrate(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	db, err := database.Open(ctx, cfg.DatabaseURL, 2)
	if err != nil {
		return err
	}
	defer db.Pool.Close()
	n, err := database.Migrate(ctx, db, migrations.FS, log)
	log.Info("migrations done", "applied", n)
	return err
}

func setup(ctx context.Context, cfg config.Config) (*bootstrap.App, func(context.Context) error, error) {
	shutdown, err := observability.Tracing(ctx)
	if err != nil {
		return nil, nil, err
	}
	db, err := database.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return nil, nil, err
	}
	dir, err := bootstrap.Directory(cfg)
	if err != nil {
		return nil, nil, err
	}
	app := bootstrap.Wire(db, dir, kernel.SystemClock{}, cfg.CodePrefix)
	keys, err := secrets.NewKeyring(cfg.SecretsKey, cfg.SecretsKeyPrevious)
	if err != nil {
		return nil, nil, err
	}
	app.ConnectSecrets(keys)
	// A stored LDAP source needs its key before the server or worker starts (ADR-0021).
	if err := app.CheckDirectorySource(ctx); err != nil {
		return nil, nil, err
	}
	rmsPort, err := bootstrap.RMSPort(cfg)
	if err != nil {
		return nil, nil, err
	}
	app.ConnectRMS(rmsPort)
	sharingPort, err := bootstrap.DataSharingPort(cfg)
	if err != nil {
		return nil, nil, err
	}
	app.ConnectDataSharing(sharingPort)
	app.Sharing.MissingThreshold = cfg.SharingMissingThreshold
	app.Ops.Build = opsapp.Build{Version: version, Commit: commit}
	return app, func(ctx context.Context) error { db.Pool.Close(); return shutdown(ctx) }, nil
}

func serve(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	app, closeFn, err := setup(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeFn(context.WithoutCancel(ctx)) //nolint:errcheck
	auth, err := oidc.New(ctx, oidc.Config{Issuer: cfg.OIDCIssuer, Audience: cfg.OIDCAudience,
		Authorized: cfg.OIDCAuthorizedParties, TalaanClaim: cfg.OIDCTalaanClaim, CAFile: cfg.OIDCCAFile}, app.DB, app.Directory)
	if err != nil {
		return fmt.Errorf("oidc discovery: %w", err)
	}
	cursors, err := transport.NewCursorCodec(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	api := &http.Server{Addr: cfg.HTTPAddr, Handler: otelhttp.NewHandler(app.HTTPHandler(log, auth, transport.NewRateLimiter(cfg.RateLimitPerSecond, cfg.RateLimitBurst), cursors), "plm-api"),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	admin := observability.AdminServer(cfg.AdminAddr, func(ctx context.Context) error { return app.DB.Pool.Ping(ctx) })
	return run(ctx, log, api, admin)
}

func run(ctx context.Context, log *slog.Logger, servers ...*http.Server) error {
	errc := make(chan error, len(servers))
	for _, s := range servers {
		go func() {
			log.Info("listening", "addr", s.Addr)
			if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	}
	select {
	case <-ctx.Done():
	case err := <-errc:
		return err
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	for _, s := range servers {
		_ = s.Shutdown(sctx)
	}
	return nil
}

// work runs the outbox publisher, membership expiry and directory reconciliation.
func work(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	app, closeFn, err := setup(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeFn(context.WithoutCancel(ctx)) //nolint:errcheck
	pub := app.Publisher(cfg, log)
	admin := observability.AdminServer(cfg.AdminAddr, func(ctx context.Context) error { return app.DB.Pool.Ping(ctx) })
	go func() { _ = run(ctx, log, admin) }()
	every := func(d time.Duration, name string, fn func(context.Context) error) {
		go func() {
			t := time.NewTicker(d)
			defer t.Stop()
			for {
				if err := fn(ctx); err != nil && ctx.Err() == nil {
					log.Error("worker task failed", "task", name, "err", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
	every(cfg.WorkerInterval, "outbox", func(ctx context.Context) error {
		for { // drain full batches before sleeping
			n, err := pub.RunOnce(ctx)
			if err != nil || n < pub.Batch {
				return err
			}
		}
	})
	every(15*time.Second, "outbox-metrics", pub.Measure)
	every(time.Minute, "membership-expiry", func(ctx context.Context) error {
		n, err := app.Members.ExpireDue(ctx, 200)
		if n > 0 {
			log.Info("memberships expired", "count", n)
		}
		return err
	})
	// Only the worker contacts the directory source (ADR-0021). A requested run is picked up within 15 seconds.
	app.DirectorySync.MaxRemovedPercent = cfg.DirectorySyncMaxRemovedPercent
	every(15*time.Second, "directory-sync", func(ctx context.Context) error {
		r, err := app.DirectorySync.RunDue(ctx, cfg.DirectorySyncInterval)
		if r != nil && r.Status == "FAILED" {
			log.Error("directory sync failed", "error_code", r.ErrorCode)
		}
		return err
	})
	every(15*time.Second, "directory-sync-metrics", app.DirectorySyncStore.MeasureFreshness)
	every(15*time.Minute, "directory-reconciliation", func(ctx context.Context) error {
		r, err := app.Reconcile(ctx)
		if err == nil && r.Drift > 0 {
			log.Warn("directory drift", "unknown_references", r.Drift, "projects_affected", r.Projects)
		}
		return err
	})
	if app.RMS.Port != nil { // RMS tasks run only when an RMS adapter is configured
		every(cfg.WorkerInterval, "rms-dispatch", func(ctx context.Context) error {
			for { // drain full batches before sleeping
				n, err := app.RMS.Dispatch(ctx, 50)
				if err != nil || n < 50 {
					return err
				}
			}
		})
		every(15*time.Second, "rms-measure", func(ctx context.Context) error {
			_, err := app.RMS.MeasureStale(ctx)
			return err
		})
		every(15*time.Minute, "rms-reconciliation", func(ctx context.Context) error {
			r, err := app.RMS.Reconcile(ctx)
			if err == nil && r.Drift > 0 {
				log.Warn("RMS drift", "findings", r.Drift, "projects_affected", r.Projects)
			}
			return err
		})
	}
	if app.Sharing.Enabled() { // Data Sharing notices run only when an adapter is configured (SHR-1)
		every(cfg.WorkerInterval, "sharing-notices", func(ctx context.Context) error {
			for { // drain full batches before sleeping
				n, err := app.Sharing.Dispatch(ctx, 50)
				if err != nil || n < 50 {
					return err
				}
			}
		})
	}
	log.Info("worker started")
	<-ctx.Done()
	return nil
}
