package config

import "testing"

func baseConfig() Config {
	return Config{DatabaseURL: "postgres://plm@db/plm", TalaanMode: "http", TalaanURL: "https://talaan.example",
		TalaanBaseDN: "dc=example", TalaanUsername: "plm-ro", OIDCIssuer: "https://sso.example/realms/plm",
		OIDCAuthorizedParties: []string{"plm-web"}, RMSMode: "disabled"}
}

// SEC-17: the Talaan URL must be https, except with the explicit mock flag (local development and tests).
func TestTalaanURLMustBeHTTPS(t *testing.T) {
	cases := []struct {
		name, url      string
		allowMocks, ok bool
	}{
		{"https is accepted", "https://talaan.example", false, true},
		{"http is refused", "http://talaan.talaan:8080", false, false},
		{"http is allowed with the mock flag", "http://localhost:8080", true, true},
		{"a bare host is refused", "talaan.example", false, false},
		{"a non-URL is refused", "https://", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := baseConfig()
			cfg.TalaanURL, cfg.AllowMocks = c.url, c.allowMocks
			if err := cfg.Validate("serve"); (err == nil) != c.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
		})
	}
}

// SEC-26: serving needs the authorized client ids, because Keycloak sets the token azp to the web client.
func TestAuthorizedPartiesRequiredToServe(t *testing.T) {
	cfg := baseConfig()
	cfg.OIDCAuthorizedParties = nil
	if err := cfg.Validate("serve"); err == nil {
		t.Fatal("serve without PLM_OIDC_AUTHORIZED_PARTIES must be refused")
	}
	if err := cfg.Validate("migrate"); err != nil {
		t.Fatalf("migrate does not need OIDC settings: %v", err)
	}
}

func TestRMSModeValidation(t *testing.T) {
	base := baseConfig()
	cases := []struct {
		name       string
		mode       string
		allowMocks bool
		ok         bool
	}{
		{"disabled is the default for production", "disabled", false, true},
		{"mock needs the explicit mock flag", "mock", true, true},
		{"mock without the flag is refused", "mock", false, false},
		{"unknown mode is refused", "http", true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := base
			cfg.RMSMode, cfg.AllowMocks = c.mode, c.allowMocks
			err := cfg.Validate("serve")
			if (err == nil) != c.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
		})
	}
}
