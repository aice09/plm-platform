package tests

import (
	"os/exec"
	"strings"
	"testing"
)

// TestHexagonalDependencyRule enforces the dependency direction (spec §30.2):
// domain and application packages never import adapters, transport, platform,
// bootstrap or infrastructure libraries; domain packages import no application code.
func TestHexagonalDependencyRule(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}} {{join .Deps " "}}`, "../internal/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	const mod = "github.com/aice09/plm-platform/services/api/internal/"
	forbiddenForInner := []string{"/adapters/", mod + "transport", mod + "platform", mod + "bootstrap", mod + "outbox",
		"github.com/jackc/", "net/http", "github.com/coreos/go-oidc", "go.opentelemetry.io", "github.com/prometheus/"}
	checked := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pkg, deps, _ := strings.Cut(line, " ")
		inner := strings.HasSuffix(pkg, "/domain") || strings.HasSuffix(pkg, "/application") ||
			pkg == mod+"kernel" || pkg == mod+"authz" || pkg == mod+"identity"
		if !inner {
			continue
		}
		checked++
		for _, d := range strings.Fields(deps) {
			for _, f := range forbiddenForInner {
				if strings.Contains(d, f) {
					t.Errorf("%s must not depend on %s", pkg, d)
				}
			}
			if strings.HasSuffix(pkg, "/domain") && strings.HasSuffix(d, "/application") {
				t.Errorf("domain %s must not depend on application %s", pkg, d)
			}
		}
	}
	if checked < 8 {
		t.Fatalf("only %d inner packages found; the rule is not being applied", checked)
	}
}
