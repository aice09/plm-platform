package config

import "testing"

func TestRMSModeValidation(t *testing.T) {
	base := Config{DatabaseURL: "postgres://plm@db/plm", TalaanMode: "http", TalaanURL: "https://talaan.example",
		TalaanBaseDN: "dc=example", TalaanUsername: "plm-ro", OIDCIssuer: "https://sso.example/realms/plm"}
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
