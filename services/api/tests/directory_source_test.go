package tests

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/organization/application"
	"github.com/aice09/plm-platform/services/api/internal/platform/secrets"
)

// ORG-4 step B (ADR-0021): the directory source, its secret, and the endpoints that set it.

const bindSecret = "bind-pw-7f3a9c-do-not-leak"

// keyString returns a fresh "<id>:<base64 key>" string. Test keys are generated per test and never stored.
func keyString(t *testing.T, id string) string {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return id + ":" + base64.StdEncoding.EncodeToString(raw)
}

// keyring builds a keyring from key strings (current, previous).
func keyring(t *testing.T, current, previous string) *secrets.Keyring {
	t.Helper()
	k, err := secrets.NewKeyring(current, previous)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// caPEM is a self-signed certificate in PEM: enough for the CA check (no server is dialled with it).
func caPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "plm test directory CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// closedLDAPURL is an ldaps address with nothing listening, so a sync against it fails as unreachable.
func closedLDAPURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return "ldaps://" + addr
}

// ldapBody is a PUT body for an ldap source. An empty password leaves bind_password out.
func ldapBody(t *testing.T, url, password string) map[string]any {
	t.Helper()
	b := map[string]any{"mode": "ldap", "url": url, "bind_dn": "cn=sync,dc=example,dc=test",
		"base_dn": "dc=example,dc=test", "ca_pem": caPEM(t), "reason": "connect the test directory"}
	if password != "" {
		b["bind_password"] = password
	}
	return b
}

func auditRows(t *testing.T, e *env, needle string) int {
	t.Helper()
	var n int
	if err := e.db.Pool.QueryRow(context.Background(),
		"SELECT count(*) FROM admin_audit a WHERE a::text LIKE '%'||$1||'%'", needle).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The endpoints: administrators write, administrators and auditors read, the others are refused. The password
// never appears in a response or in admin_audit, and a PUT without one keeps the stored password.
func TestDirectorySourceEndpointsAndSecrecy(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	auditor := e.token("auditor", []string{"plm-auditor"})
	plain := e.token("bob", nil)
	e.app.ConnectSecrets(keyring(t, keyString(t, "k1"), ""))

	e.must(e.do(admin, "GET", "/v1/admin/directory/source", nil), 404) // no row: the deploy-time adapter is the source
	e.must(e.do(plain, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), bindSecret)), 403)
	e.must(e.do(auditor, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), bindSecret)), 403)

	// Validation: a reason, ldaps only, a CA that parses, and a password on every new ldap source.
	noReason := ldapBody(t, closedLDAPURL(t), bindSecret)
	delete(noReason, "reason")
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", noReason), 422)
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, "ldap://127.0.0.1:389", bindSecret)), 422)
	badCA := ldapBody(t, closedLDAPURL(t), bindSecret)
	badCA["ca_pem"] = "not a certificate"
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", badCA), 422)
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), "")), 422)

	set := e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), bindSecret)), 200)
	if set.body["password_set"] != true {
		t.Fatalf("password_set after PUT: %v", set.body)
	}
	if strings.Contains(fmt.Sprint(set.body), bindSecret) {
		t.Fatal("PUT response carries the bind password")
	}
	got := e.must(e.do(auditor, "GET", "/v1/admin/directory/source", nil), 200)
	if got.body["password_set"] != true || got.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET: %v, Cache-Control %q", got.body, got.header.Get("Cache-Control"))
	}
	if strings.Contains(fmt.Sprint(got.body), bindSecret) {
		t.Fatal("GET response carries the bind password")
	}

	// An omitted password keeps the stored one: the audit says "unchanged", and the stored value is still there.
	// The PUT carries an Idempotency-Key: only POST replays are stored, so no request body reaches that table.
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), ""), "Idempotency-Key", "org4b-put-1"), 200)
	if n := rowCount(t, e, "SELECT count(*) FROM idempotency_keys"); n != 0 {
		t.Fatalf("a PUT was stored in idempotency_keys (%d rows)", n)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_source WHERE password_ciphertext IS NOT NULL"); n != 1 {
		t.Fatal("a PUT without bind_password dropped the stored password")
	}
	if n := rowCount(t, e, `SELECT count(*) FROM admin_audit WHERE after_state->>'bind_password' = 'unchanged'`); n != 1 {
		t.Fatalf("unchanged password audit rows: %d", n)
	}

	// Audit: one entry per change, and no row holds the password in any column.
	if n := rowCount(t, e, "SELECT count(*) FROM admin_audit WHERE action = 'directory_source.set'"); n != 2 {
		t.Fatalf("directory_source.set audit rows: %d", n)
	}
	if n := auditRows(t, e, bindSecret); n != 0 {
		t.Fatalf("%d admin_audit rows contain the bind password", n)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_source WHERE position('"+bindSecret+"' in password_ciphertext) > 0"); n != 0 {
		t.Fatal("the stored ciphertext contains the bind password")
	}
}

// Without PLM_SECRETS_KEY an ldap source cannot be stored (409). Local mode can, and a sync against it records
// nothing. Local to ldap is allowed again.
func TestDirectorySourceLocalModeAndNoKey(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	// A switch to local needs the administrator in the tables (ORG-5): sync first, while no source is stored.
	if run, err := e.app.DirectorySync.Run(context.Background()); err != nil || run.Status != application.StatusSucceeded {
		t.Fatalf("sync: %+v %v", run, err)
	}
	runsBeforeLocal := rowCount(t, e, "SELECT count(*) FROM directory_sync_runs")
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), bindSecret)), 409)

	e.app.ConnectSecrets(keyring(t, keyString(t, "k1"), ""))
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), bindSecret)), 200)
	view := e.must(e.do(admin, "PUT", "/v1/admin/directory/source", map[string]any{"mode": "local", "reason": "PLM-managed"}), 200)
	if view.body["mode"] != "local" {
		t.Fatalf("mode: %v", view.body)
	}
	if run, err := e.app.DirectorySync.Run(context.Background()); !errors.Is(err, application.ErrLocalMode) {
		t.Fatalf("local run: %+v %v", run, err)
	}
	e.must(e.do(admin, "POST", "/v1/admin/directory/sync", nil), 409)
	if n := rowCount(t, e, "SELECT count(*) FROM directory_sync_runs"); n != runsBeforeLocal {
		t.Fatalf("local mode recorded %d runs", n-runsBeforeLocal)
	}
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), "")), 200)
}

// A stored LDAP source is the run's source: an unreachable one fails the run with its code, and nothing is written.
// (The deploy-time adapter would succeed, so a SUCCEEDED run would show it was read instead.)
func TestStoredLDAPSourceIsTheRunSource(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	e.app.ConnectSecrets(keyring(t, keyString(t, "k1"), ""))
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), bindSecret)), 200)

	run, err := e.app.DirectorySync.Run(context.Background())
	if err != nil || run.Status != application.StatusFailed || run.ErrorCode != "unreachable" {
		t.Fatalf("run against a stored ldap source: %+v %v", run, err)
	}
	if n := rowCount(t, e, "SELECT count(*) FROM directory_users"); n != 0 {
		t.Fatalf("a failed run wrote %d users", n)
	}
	var code string
	if err := e.db.Pool.QueryRow(context.Background(), "SELECT coalesce(error_code, '') FROM directory_sync_runs").Scan(&code); err != nil {
		t.Fatal(err)
	}
	if code != "unreachable" {
		t.Fatalf("stored code: %q", code)
	}
}

// Rotation: a new key seals the password at the next update, and the previous key still opens it until then.
func TestDirectorySourceRotation(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	ctx := context.Background()
	oldKey := keyString(t, "old")
	e.app.ConnectSecrets(keyring(t, oldKey, ""))
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), bindSecret)), 200)

	e.app.ConnectSecrets(keyring(t, keyString(t, "new"), oldKey))
	if err := e.app.CheckDirectorySource(ctx); err != nil {
		t.Fatalf("start-up after rotation, with the previous key: %v", err)
	}
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), "")), 200)
	var kid string
	if err := e.db.Pool.QueryRow(ctx, "SELECT password_key_id FROM directory_source").Scan(&kid); err != nil {
		t.Fatal(err)
	}
	if kid != "new" {
		t.Fatalf("key id after the next update: %q", kid)
	}
	if err := e.app.CheckDirectorySource(ctx); err != nil {
		t.Fatalf("start-up after re-seal: %v", err)
	}
	// The re-sealed password needs the new key: the old key alone does not start the worker.
	e.app.ConnectSecrets(keyring(t, oldKey, ""))
	if err := e.app.CheckDirectorySource(ctx); err == nil {
		t.Fatal("a stored ldap source started without its current key")
	}
}

// Start-up: an ldap source needs a key that opens its password. Without an ldap source, no key is needed.
func TestStartupRefusesLDAPWithoutKey(t *testing.T) {
	e := setup(t)
	admin := e.token("alice", []string{"plm-admin"})
	ctx := context.Background()
	disabled := keyring(t, "", "")
	e.app.ConnectSecrets(disabled)
	if err := e.app.CheckDirectorySource(ctx); err != nil {
		t.Fatalf("no stored source, no key: %v", err)
	}
	e.app.ConnectSecrets(keyring(t, keyString(t, "k1"), ""))
	e.must(e.do(admin, "PUT", "/v1/admin/directory/source", ldapBody(t, closedLDAPURL(t), bindSecret)), 200)
	if err := e.app.CheckDirectorySource(ctx); err != nil {
		t.Fatalf("ldap source with its key: %v", err)
	}
	e.app.ConnectSecrets(keyring(t, keyString(t, "k2"), ""))
	if err := e.app.CheckDirectorySource(ctx); err == nil {
		t.Fatal("ldap source started with another key")
	}
	e.app.ConnectSecrets(disabled)
	err := e.app.CheckDirectorySource(ctx)
	if err == nil || !strings.Contains(err.Error(), "PLM_SECRETS_KEY") || strings.Contains(err.Error(), bindSecret) {
		t.Fatalf("ldap source without a key: %v", err)
	}
}
