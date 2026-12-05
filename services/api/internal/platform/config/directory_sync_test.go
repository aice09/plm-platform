package config

import (
	"testing"
	"time"
)

// ADR-0021: PLM_DIRECTORY_SYNC_INTERVAL defaults to 10m and is refused above 15m or at 0 and below.
func TestDirectorySyncIntervalCap(t *testing.T) {
	cases := []struct {
		value string
		want  time.Duration
		ok    bool
	}{
		{"", 10 * time.Minute, true},
		{"1m", time.Minute, true},
		{"15m", 15 * time.Minute, true},
		{"15m1s", 0, false},
		{"16m", 0, false},
		{"1h", 0, false},
		{"0s", 0, false},
		{"-1m", 0, false},
		{"soon", 0, false},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			t.Setenv("PLM_DIRECTORY_SYNC_INTERVAL", c.value)
			cfg, err := Load()
			if (err == nil) != c.ok {
				t.Fatalf("Load() error = %v, want ok=%v", err, c.ok)
			}
			if c.ok && cfg.DirectorySyncInterval != c.want {
				t.Fatalf("DirectorySyncInterval = %v, want %v", cfg.DirectorySyncInterval, c.want)
			}
		})
	}
}
