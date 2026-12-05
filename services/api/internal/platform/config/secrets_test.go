package config

import (
	"encoding/base64"
	"testing"
)

// ADR-0021: a malformed PLM_SECRETS_KEY refuses start-up of the serving commands; an unset one is not an error here.
func TestSecretsKeyValidation(t *testing.T) {
	key := func(id string, n int) string { return id + ":" + base64.StdEncoding.EncodeToString(make([]byte, n)) }
	cases := []struct {
		name, key, previous string
		ok                  bool
	}{
		{"unset", "", "", true},
		{"valid", key("k1", 32), "", true},
		{"previous with current", key("k1", 32), key("k0", 32), true},
		{"malformed", "not-a-key", "", false},
		{"short", key("k1", 16), "", false},
		{"previous without current", "", key("k0", 32), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("PLM_DATABASE_URL", "postgres://x")
			t.Setenv("PLM_SECRETS_KEY", c.key)
			t.Setenv("PLM_SECRETS_KEY_PREVIOUS", c.previous)
			t.Setenv("PLM_TALAAN_MODE", "mock")
			t.Setenv("PLM_ALLOW_MOCKS", "true")
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if err := cfg.Validate("worker"); (err == nil) != c.ok {
				t.Fatalf("Validate(worker) = %v, want ok=%v", err, c.ok)
			}
		})
	}
}
