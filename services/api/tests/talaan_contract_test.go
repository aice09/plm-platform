package tests

import (
	"context"
	"os"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization/adapters/talaan"
)

// TestTalaanContract checks the real adapter against a live Talaan (ADR-0005).
// Opt-in: PLM_TALAAN_TEST_URL, _USER, _PASSWORD_FILE, _BASE_DN, optional _CA_FILE.
func TestTalaanContract(t *testing.T) {
	url := os.Getenv("PLM_TALAAN_TEST_URL")
	if url == "" {
		t.Skip("PLM_TALAAN_TEST_URL not set")
	}
	pw, err := os.ReadFile(os.Getenv("PLM_TALAAN_TEST_PASSWORD_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := talaan.New(talaan.Config{URL: url, Username: os.Getenv("PLM_TALAAN_TEST_USER"), Password: string(pw),
		BaseDN: os.Getenv("PLM_TALAAN_TEST_BASE_DN"), CAFile: os.Getenv("PLM_TALAAN_TEST_CA_FILE")})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	orgs, err := c.Organizations(ctx)
	if err != nil || len(orgs) == 0 {
		t.Fatalf("organizations: %v %v", orgs, err)
	}
	seenDept := false
	for _, o := range orgs {
		if _, err := c.Organization(ctx, o.ID); err != nil {
			t.Fatalf("organization %s: %v", o.ID, err)
		}
		depts, err := c.Departments(ctx, o.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range depts {
			got, err := c.Department(ctx, d.ID)
			if err != nil || got.OrgID != o.ID {
				t.Fatalf("department %s: org %s, want %s (%v)", d.ID, got.OrgID, o.ID, err)
			}
			seenDept = true
		}
		t.Logf("organization %q: %d departments", o.Name, len(depts))
	}
	if !seenDept {
		t.Fatal("no departments found")
	}
	if _, err := c.Department(ctx, "00000000-0000-0000-0000-000000000000"); kernel.CodeOf(err) != kernel.CodeNotFound {
		t.Fatalf("unknown department must be not_found, got %v", err)
	}
	if _, err := c.UserByUsername(ctx, "no-such-user-plm"); kernel.CodeOf(err) != kernel.CodeNotFound {
		t.Fatalf("unknown user must be not_found, got %v", err)
	}
	if _, _, err := c.Changes(ctx, 0, 100); err != nil {
		t.Fatalf("changes: %v", err)
	}
}
