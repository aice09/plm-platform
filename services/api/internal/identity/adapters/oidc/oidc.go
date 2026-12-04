// Package oidc authenticates Keycloak access tokens and resolves them to a
// stable Talaan identity (ADR-0004). Keycloak's `sub` is never used as the
// PLM user id: it is mapped once to the Talaan entryUUID and remembered.
package oidc

import (
	"context"
	"errors"
	"strings"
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
	Audience    string // the API's client id; tokens for other audiences are refused
	TalaanClaim string // optional trusted claim carrying the Talaan entryUUID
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
	PreferredUsername string `json:"preferred_username"`
	Realm             struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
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
	userID, err := a.resolve(ctx, tok.Issuer, tok.Subject, c.PreferredUsername, all)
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
		if strings.HasPrefix(r, "plm-") {
			roles = append(roles, r)
		}
	}
	return identity.Subject{UserID: u.ID, Issuer: tok.Issuer, KeycloakSub: tok.Subject, Username: u.Username,
		Relationship: identity.Relationship(u.Relationship), OrgID: u.OrgID, DepartmentID: u.DepartmentID,
		Active: u.Active, PlatformRoles: roles}, nil
}

// resolve maps (issuer, sub) to a Talaan entryUUID: trusted claim first, then
// the remembered link, then a one-time lookup by username.
func (a *Authenticator) resolve(ctx context.Context, iss, sub, username string, all map[string]any) (kernel.ExternalRef, error) {
	if a.cfg.TalaanClaim != "" {
		if v, ok := all[a.cfg.TalaanClaim].(string); ok && v != "" {
			return kernel.ExternalRef(v), nil
		}
	}
	var id string
	err := a.db.Pool.QueryRow(ctx, `UPDATE identity_links SET last_seen_at=now() WHERE issuer=$1 AND subject=$2
		RETURNING talaan_user_id`, iss, sub).Scan(&id)
	if err == nil {
		return kernel.ExternalRef(id), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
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
	// First writer wins; a later login of the same subject reuses the link even
	// if the Keycloak username is renamed afterwards.
	_, err = a.db.Pool.Exec(ctx, `INSERT INTO identity_links (issuer, subject, talaan_user_id, username, last_seen_at)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (issuer, subject) DO NOTHING`, iss, sub, u.ID, username, time.Now())
	return u.ID, err
}
