package config

import "testing"

// SEC-15: the rate limit is set by environment, with defaults of 10 requests a second and a burst of 60.
func TestRateLimitFromEnvironment(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if c.RateLimitPerSecond != 10 || c.RateLimitBurst != 60 {
			t.Fatalf("defaults: want 10/s burst 60, got %v/s burst %d", c.RateLimitPerSecond, c.RateLimitBurst)
		}
	})
	t.Run("set", func(t *testing.T) {
		t.Setenv("PLM_RATE_LIMIT_PER_SECOND", "2.5")
		t.Setenv("PLM_RATE_LIMIT_BURST", "7")
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if c.RateLimitPerSecond != 2.5 || c.RateLimitBurst != 7 {
			t.Fatalf("want 2.5/s burst 7, got %v/s burst %d", c.RateLimitPerSecond, c.RateLimitBurst)
		}
	})
	t.Run("invalid values are refused at startup", func(t *testing.T) {
		for name, v := range map[string]string{"PLM_RATE_LIMIT_PER_SECOND": "fast", "PLM_RATE_LIMIT_BURST": "0"} {
			t.Setenv(name, v)
			if _, err := Load(); err == nil {
				t.Fatalf("%s=%q was accepted", name, v)
			}
			t.Setenv(name, "")
		}
	})
}
