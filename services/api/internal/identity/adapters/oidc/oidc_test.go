package oidc

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// An issuer behind a private CA is reachable only with CAFile (LAN Keycloak, cert from an internal CA).
func TestNewTrustsCAFile(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": srv.URL, "jwks_uri": srv.URL + "/jwks",
			"authorization_endpoint": srv.URL + "/auth", "token_endpoint": srv.URL + "/token"})
	}))
	defer srv.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.crt")
	if err := os.WriteFile(empty, []byte("no pem here"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cfg := Config{Issuer: srv.URL, Audience: "plm-api"}
	if _, err := New(ctx, cfg, nil, nil); err == nil {
		t.Fatal("system roots must not trust the test CA")
	}
	for _, bad := range []string{empty, filepath.Join(dir, "missing.crt")} {
		cfg.CAFile = bad
		if _, err := New(ctx, cfg, nil, nil); err == nil {
			t.Fatalf("CAFile %s must fail", bad)
		}
	}
	cfg.CAFile = ca
	if _, err := New(ctx, cfg, nil, nil); err != nil {
		t.Fatalf("with CAFile: %v", err)
	}
}
