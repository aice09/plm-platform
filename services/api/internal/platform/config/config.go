// Package config reads runtime configuration from the environment.
// Secrets arrive as environment variables injected from Kubernetes Secrets.
package config

import (
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/platform/secrets"
)

type Config struct {
	HTTPAddr, AdminAddr, LogLevel string
	DatabaseURL                   string
	DBMaxConns                    int32

	OIDCIssuer, OIDCAudience, OIDCTalaanClaim string
	// OIDCCAFile is a PEM bundle for an issuer whose certificate is not publicly trusted; empty = system roots.
	OIDCCAFile string
	// OIDCAuthorizedParties are the client ids allowed as a token's azp (the web client, plm-web in Keycloak).
	OIDCAuthorizedParties []string

	TalaanMode, TalaanURL, TalaanUsername, TalaanPassword, TalaanBaseDN, TalaanCAFile string
	TalaanFixtures                                                                    string // mock mode only

	RMSMode string // disabled (default; requests answer 503) | mock (tests and local runs only)

	// DataSharingMode: disabled (default; grants are still revalidated in PLM, and notices wait in the database)
	// | mock (tests and local runs only; the worker sends the notices to an in-memory fake).
	DataSharingMode string

	OutboxURLs   []string
	OutboxSecret string

	CodePrefix string
	AllowMocks bool

	WorkerInterval time.Duration

	// DirectorySyncInterval is how often the worker copies the directory source into PLM's tables
	// (PLM_DIRECTORY_SYNC_INTERVAL, default 10m, at most 15m: ADR-0021).
	DirectorySyncInterval time.Duration
	// DirectorySyncMaxRemovedPercent bounds the share of active users one sync run may deactivate
	// (PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT, 1 to 100, default 50). Up to 5 users may always be removed,
	// but never every active user unless the value is 100.
	DirectorySyncMaxRemovedPercent int

	// SecretsKey seals stored secrets such as the directory bind password (ADR-0021): "<keyid>:<base64 of 32 bytes>".
	// SecretsKeyPrevious is the key before a rotation; it only opens. Both come from a Kubernetes Secret.
	SecretsKey, SecretsKeyPrevious string

	// RateLimitPerSecond and RateLimitBurst bound each subject's requests (and each client address's
	// unauthenticated ones). A per-second rate of 0 disables the limit.
	RateLimitPerSecond float64
	RateLimitBurst     int

	// SharingMissingThreshold is the share of directory reads that may come back missing in one revalidation run
	// before the SHR-9 breaker stops revocations (PLM_SHARING_MISSING_THRESHOLD, default 0.2).
	SharingMissingThreshold float64
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func Load() (Config, error) {
	c := Config{
		HTTPAddr: env("PLM_HTTP_ADDR", ":8080"), AdminAddr: env("PLM_ADMIN_ADDR", ":9090"), LogLevel: env("PLM_LOG_LEVEL", "info"),
		DatabaseURL: os.Getenv("PLM_DATABASE_URL"), DBMaxConns: 10,
		OIDCIssuer: os.Getenv("PLM_OIDC_ISSUER"), OIDCAudience: env("PLM_OIDC_AUDIENCE", "plm-api"),
		OIDCTalaanClaim: os.Getenv("PLM_OIDC_TALAAN_CLAIM"), OIDCCAFile: os.Getenv("PLM_OIDC_CA_FILE"),
		TalaanMode: env("PLM_TALAAN_MODE", "http"), TalaanURL: os.Getenv("PLM_TALAAN_URL"),
		TalaanUsername: os.Getenv("PLM_TALAAN_USERNAME"), TalaanPassword: os.Getenv("PLM_TALAAN_PASSWORD"),
		TalaanBaseDN: os.Getenv("PLM_TALAAN_BASE_DN"), TalaanCAFile: os.Getenv("PLM_TALAAN_CA_FILE"),
		TalaanFixtures: os.Getenv("PLM_TALAAN_FIXTURES"),
		OutboxSecret:   os.Getenv("PLM_OUTBOX_SIGNING_SECRET"), CodePrefix: env("PLM_PROJECT_CODE_PREFIX", "PRJ"),
		AllowMocks: os.Getenv("PLM_ALLOW_MOCKS") == "true", WorkerInterval: 2 * time.Second,
		RMSMode:         env("PLM_RMS_MODE", "disabled"),
		DataSharingMode: env("PLM_DATA_SHARING_MODE", "disabled"),
		SecretsKey:      os.Getenv("PLM_SECRETS_KEY"), SecretsKeyPrevious: os.Getenv("PLM_SECRETS_KEY_PREVIOUS"),
	}
	perSecond, err := strconv.ParseFloat(env("PLM_RATE_LIMIT_PER_SECOND", "10"), 64)
	if err != nil || perSecond < 0 {
		return Config{}, errors.New("PLM_RATE_LIMIT_PER_SECOND must be a number of requests per second, 0 or more")
	}
	burst, err := strconv.Atoi(env("PLM_RATE_LIMIT_BURST", "60"))
	if err != nil || burst < 1 {
		return Config{}, errors.New("PLM_RATE_LIMIT_BURST must be a whole number, 1 or more")
	}
	c.RateLimitPerSecond, c.RateLimitBurst = perSecond, burst
	missing, err := strconv.ParseFloat(env("PLM_SHARING_MISSING_THRESHOLD", "0.2"), 64)
	if err != nil || missing <= 0 || missing > 1 {
		return Config{}, errors.New("PLM_SHARING_MISSING_THRESHOLD must be a share above 0 and at most 1")
	}
	c.SharingMissingThreshold = missing
	syncEvery, err := time.ParseDuration(env("PLM_DIRECTORY_SYNC_INTERVAL", "10m"))
	if err != nil || syncEvery <= 0 || syncEvery > 15*time.Minute {
		return Config{}, errors.New("PLM_DIRECTORY_SYNC_INTERVAL must be a duration above 0 and at most 15m")
	}
	c.DirectorySyncInterval = syncEvery
	maxRemoved, err := strconv.Atoi(env("PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT", "50"))
	if err != nil || maxRemoved < 1 || maxRemoved > 100 {
		return Config{}, errors.New("PLM_DIRECTORY_SYNC_MAX_REMOVED_PERCENT must be a whole number from 1 to 100")
	}
	c.DirectorySyncMaxRemovedPercent = maxRemoved
	for _, u := range strings.Split(os.Getenv("PLM_OUTBOX_WEBHOOK_URLS"), ",") {
		if u = strings.TrimSpace(u); u != "" {
			c.OutboxURLs = append(c.OutboxURLs, u)
		}
	}
	for _, p := range strings.Split(os.Getenv("PLM_OIDC_AUTHORIZED_PARTIES"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			c.OIDCAuthorizedParties = append(c.OIDCAuthorizedParties, p)
		}
	}
	return c, nil
}

// Validate refuses unsafe or incomplete configuration for the given command.
func (c Config) Validate(cmd string) error {
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("PLM_DATABASE_URL is required"))
	}
	if cmd == "migrate" {
		return errors.Join(errs...)
	}
	if c.TalaanMode == "mock" && !c.AllowMocks {
		errs = append(errs, errors.New("PLM_TALAAN_MODE=mock needs PLM_ALLOW_MOCKS=true (never in a deployed environment)"))
	}
	switch c.RMSMode {
	case "disabled":
	case "mock":
		if !c.AllowMocks {
			errs = append(errs, errors.New("PLM_RMS_MODE=mock needs PLM_ALLOW_MOCKS=true (never in a deployed environment)"))
		}
	default:
		errs = append(errs, errors.New("PLM_RMS_MODE must be disabled or mock"))
	}
	switch c.DataSharingMode {
	case "", "disabled": // "" is the unset default, as in Load
	case "mock":
		if !c.AllowMocks {
			errs = append(errs, errors.New("PLM_DATA_SHARING_MODE=mock needs PLM_ALLOW_MOCKS=true (never in a deployed environment)"))
		}
	default:
		errs = append(errs, errors.New("PLM_DATA_SHARING_MODE must be disabled or mock"))
	}
	if c.TalaanMode == "http" && (c.TalaanURL == "" || c.TalaanBaseDN == "" || c.TalaanUsername == "") {
		errs = append(errs, errors.New("PLM_TALAAN_URL, PLM_TALAAN_BASE_DN and PLM_TALAAN_USERNAME are required"))
	}
	// The Talaan bind password travels in Basic auth: https unless mocks (local development and tests) are allowed.
	if c.TalaanMode == "http" && c.TalaanURL != "" && !c.AllowMocks {
		if u, err := url.Parse(c.TalaanURL); err != nil || u.Scheme != "https" || u.Host == "" {
			errs = append(errs, errors.New("PLM_TALAAN_URL must be an https:// URL (http needs PLM_ALLOW_MOCKS=true)"))
		}
	}
	// A malformed key is refused by the serving commands. A missing key is checked at start-up against the stored
	// directory source (bootstrap.CheckDirectorySource).
	if cmd == "serve" || cmd == "worker" {
		if _, err := secrets.NewKeyring(c.SecretsKey, c.SecretsKeyPrevious); err != nil {
			errs = append(errs, err)
		}
	}
	if cmd == "serve" && c.OIDCIssuer == "" {
		errs = append(errs, errors.New("PLM_OIDC_ISSUER is required (authentication cannot be disabled)"))
	}
	if cmd == "serve" && len(c.OIDCAuthorizedParties) == 0 {
		errs = append(errs, errors.New("PLM_OIDC_AUTHORIZED_PARTIES is required (the web client id; Keycloak sets it as the token azp)"))
	}
	if cmd == "worker" && len(c.OutboxURLs) > 0 && len(c.OutboxSecret) < 32 {
		errs = append(errs, errors.New("PLM_OUTBOX_SIGNING_SECRET must be at least 32 bytes when webhooks are configured"))
	}
	return errors.Join(errs...)
}
