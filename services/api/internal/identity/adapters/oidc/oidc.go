// Package oidc authenticates Keycloak access tokens and resolves them to a
// stable Talaan identity (ADR-0004). Keycloak's `sub` is never used as the
// PLM user id: it is mapped once to the Talaan entryUUID and remembered.
package oidc

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"

	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/platform/database"
)

type Config struct {
	Issuer      string
	Audience    string   // the API's client id; tokens for other audiences are refused
	Authorized  []string // client ids allowed as azp (the web client); checked when the token carries an azp
	TalaanClaim string   // optional trusted claim carrying the Talaan entryUUID; used only for a first link
	CAFile      string   // optional PEM bundle trusted for discovery and JWKS instead of the system roots
}

type Authenticator struct {
	cfg       Config
	verifier  *gooidc.IDTokenVerifier
	db        *database.DB
	directory organization.Directory
}

// New discovers the issuer (JWKS) and builds a verifier that checks signature,
// issuer, audience and expiry.
func New(ctx context.Context, cfg Config, db *database.DB, dir organization.Directory) (*Authenticator, error) {
	if cfg.Issuer == "" || cfg.Audience == "" {
		return nil, errors.New("OIDC issuer and audience are required")
	}
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("OIDC CA file has no certificates")
		}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		// go-oidc keeps this client for later JWKS refreshes too.
		ctx = gooidc.ClientContext(ctx, &http.Client{Transport: tr, Timeout: 10 * time.Second})
	}
	provider, err := gooidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, err
	}
	v := provider.Verifier(&gooidc.Config{ClientID: cfg.Audience, SupportedSigningAlgs: []string{"RS256", "ES256", "PS256"}})
	return &Authenticator{cfg: cfg, verifier: v, db: db, directory: dir}, nil
}

// NewWithVerifier is used by tests with a local key set.
func NewWithVerifier(cfg Config, v *gooidc.IDTokenVerifier, db *database.DB, dir organization.Directory) *Authenticator {
	return &Authenticator{cfg: cfg, verifier: v, db: db, directory: dir}
}

type claims struct {
	Realm struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
	PreferredUsername string `json:"preferred_username"`
}

// Authenticate verifies a bearer token and returns the resolved subject.
func (a *Authenticator) Authenticate(ctx context.Context, raw string) (identity.Subject, error) {
	tok, err := a.verifier.Verify(ctx, raw)
	if err != nil {
		return identity.Subject{}, kernel.Errf(kernel.CodeUnauthenticated, "invalid token")
	}
	var c claims
	var all map[string]any
	if err := tok.Claims(&c); err != nil {
		return identity.Subject{}, kernel.Errf(kernel.CodeUnauthenticated, "invalid token claims")
	}
	_ = tok.Claims(&all)
	if !a.authorizedParty(all) {
		return identity.Subject{}, kernel.Errf(kernel.CodeUnauthenticated, "invalid token")
	}
	claim, _ := all[a.cfg.TalaanClaim].(string) // "" when TalaanClaim is unset or absent
	userID, err := a.resolve(ctx, tok.Issuer, tok.Subject, c.PreferredUsername, claim)
	if err != nil {
		return identity.Subject{}, err
	}
	// Current organizational facts come from the directory, not from token claims.
	u, err := a.directory.User(ctx, userID)
	if err != nil {
		if kernel.CodeOf(err) == kernel.CodeNotFound {
			return identity.Subject{}, kernel.Errf(kernel.CodeForbidden, "your account is not in the directory")
		}
		return identity.Subject{}, err
	}
	var roles []string
	for _, r := range c.Realm.Roles {
		if slices.Contains(identity.KnownPlatformRoles, r) {
			roles = append(roles, r)
		}
	}
	return identity.Subject{UserID: u.ID, Issuer: tok.Issuer, KeycloakSub: tok.Subject, Username: u.Username,
		Relationship: identity.Relationship(u.Relationship), OrgID: u.OrgID, DepartmentID: u.DepartmentID,
		Active: u.Active, PlatformRoles: roles}, nil
}

// authorizedParty accepts a token without azp, and one whose azp is an authorized client.
func (a *Authenticator) authorizedParty(all map[string]any) bool {
	v, present := all["azp"]
	if !present {
		return true
	}
	s, _ := v.(string)
	return s != "" && slices.Contains(a.cfg.Authorized, s)
}

// resolve maps (issuer, sub) to a Talaan entryUUID. Once linked, the stored link is the only
// source: the token's username and trusted claim cannot change it. A first link uses the trusted
// claim or else one username lookup, and a directory account is linked to one login only.
func (a *Authenticator) resolve(ctx context.Context, iss, sub, username, claim string) (kernel.ExternalRef, error) {
	var linked string
	err := a.db.Pool.QueryRow(ctx, `UPDATE identity_links SET last_seen_at=now() WHERE issuer=$1 AND subject=$2
		RETURNING talaan_user_id`, iss, sub).Scan(&linked)
	if err == nil {
		if claim != "" && claim != linked {
			return "", kernel.Errf(kernel.CodeForbidden, "your login is linked to another directory account")
		}
		return kernel.ExternalRef(linked), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	id, err := a.firstLinkTarget(ctx, username, claim)
	if err != nil {
		return "", err
	}
	return a.link(ctx, iss, sub, username, id)
}

func (a *Authenticator) firstLinkTarget(ctx context.Context, username, claim string) (kernel.ExternalRef, error) {
	if claim != "" {
		return kernel.ExternalRef(claim), nil // existence in the directory is checked by Authenticate
	}
	if username == "" {
		return "", kernel.Errf(kernel.CodeForbidden, "token has no username to map to the directory")
	}
	u, err := a.directory.UserByUsername(ctx, username)
	if err != nil {
		if kernel.CodeOf(err) == kernel.CodeNotFound {
			return "", kernel.Errf(kernel.CodeForbidden, "your account is not in the directory")
		}
		return "", err
	}
	return u.ID, nil
}

// link records the first login of (iss, sub). A directory account already linked to another login is
// refused, so a new Keycloak account reusing an old username or claim cannot inherit that identity.
func (a *Authenticator) link(ctx context.Context, iss, sub, username string, id kernel.ExternalRef) (kernel.ExternalRef, error) {
	tx, err := a.db.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, string(id)); err != nil {
		return "", err
	}
	var others int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM identity_links WHERE talaan_user_id=$1 AND (issuer<>$2 OR subject<>$3)`,
		string(id), iss, sub).Scan(&others); err != nil {
		return "", err
	}
	if others > 0 {
		return "", kernel.Errf(kernel.CodeForbidden, "this directory account is already linked to another login; an administrator must remove the old link")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO identity_links (issuer, subject, talaan_user_id, username, last_seen_at)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (issuer, subject) DO NOTHING`, iss, sub, string(id), username, time.Now()); err != nil {
		return "", err
	}
	// A concurrent first login may have linked (iss, sub) first; its stored link wins.
	var linked string
	if err := tx.QueryRow(ctx, `SELECT talaan_user_id FROM identity_links WHERE issuer=$1 AND subject=$2`,
		iss, sub).Scan(&linked); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return kernel.ExternalRef(linked), nil
}
