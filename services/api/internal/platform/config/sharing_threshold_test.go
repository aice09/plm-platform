package config

import "testing"

// SHR-9: PLM_SHARING_MISSING_THRESHOLD defaults to 0.2 and must be a share above 0 and at most 1.
func TestSharingMissingThreshold(t *testing.T) {
	cases := []struct {
		value string
		want  float64
		ok    bool
	}{
		{"", 0.2, true},
		{"0.5", 0.5, true},
		{"1", 1, true},
		{"0", 0, false},
		{"-0.1", 0, false},
		{"1.5", 0, false},
		{"half", 0, false},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			t.Setenv("PLM_SHARING_MISSING_THRESHOLD", c.value)
			cfg, err := Load()
			if (err == nil) != c.ok {
				t.Fatalf("Load() error = %v, want ok=%v", err, c.ok)
			}
			if c.ok && cfg.SharingMissingThreshold != c.want {
				t.Fatalf("SharingMissingThreshold = %v, want %v", cfg.SharingMissingThreshold, c.want)
			}
		})
	}
}
