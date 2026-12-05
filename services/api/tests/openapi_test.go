package tests

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	fapp "github.com/aice09/plm-platform/services/api/internal/finance/application"
	fdomain "github.com/aice09/plm-platform/services/api/internal/finance/domain"
	gdomain "github.com/aice09/plm-platform/services/api/internal/governance/domain"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	mdomain "github.com/aice09/plm-platform/services/api/internal/membership/domain"
	opsapp "github.com/aice09/plm-platform/services/api/internal/operations/application"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	ptdomain "github.com/aice09/plm-platform/services/api/internal/participation/domain"
	papp "github.com/aice09/plm-platform/services/api/internal/project/application"
	pdomain "github.com/aice09/plm-platform/services/api/internal/project/domain"
	rmsdomain "github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

// The OpenAPI document is the contract (spec section 22.1). These tests keep it
// in step with the router and with the JSON the handlers actually produce.

var (
	routeRE     = regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) (/[^"]*)"`)
	pathParamRE = regexp.MustCompile(`\{([a-z_]+)\}`)
	statusRE    = regexp.MustCompile(`kernel\.(Code\w+):\s*(\d{3})`)
	httpMethods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true, "trace": true}
)

func loadSpec(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile("../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatalf("openapi.yaml is not valid YAML: %v", err)
	}
	return doc
}

// registeredRoutes parses the "METHOD /path" patterns from the router source.
func registeredRoutes(t *testing.T) map[string]bool {
	t.Helper()
	src, err := os.ReadFile("../internal/transport/http/handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, m := range routeRE.FindAllStringSubmatch(string(src), -1) {
		out[m[1]+" "+m[2]] = true
	}
	return out
}

func TestOpenAPIMatchesRouter(t *testing.T) {
	routes := registeredRoutes(t)
	if len(routes) < 25 {
		t.Fatalf("only %d routes parsed from handlers.go; the pattern no longer matches the source", len(routes))
	}
	spec := loadSpec(t)
	if v, _ := spec["openapi"].(string); !strings.HasPrefix(v, "3.1.") {
		t.Fatalf("want OpenAPI 3.1, got %q", v)
	}
	documented := map[string]bool{}
	for path, item := range spec["paths"].(map[string]any) {
		for key := range item.(map[string]any) {
			if httpMethods[key] {
				documented[strings.ToUpper(key)+" "+path] = true
			}
		}
	}
	for r := range routes {
		if !documented[r] {
			t.Errorf("route %s is registered in handlers.go but missing from the OpenAPI document", r)
		}
	}
	for d := range documented {
		if !routes[d] {
			t.Errorf("%s is documented in the OpenAPI document but not registered in handlers.go", d)
		}
	}
}

func resolves(spec map[string]any, ref string) bool {
	if !strings.HasPrefix(ref, "#/") {
		return false
	}
	var cur any = spec
	for _, part := range strings.Split(ref[2:], "/") {
		m, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		if cur, ok = m[part]; !ok {
			return false
		}
	}
	return true
}

// Every $ref must resolve, every operation needs a unique id and responses, and
// every path template variable must be declared as an in: path parameter.
func TestOpenAPIIsWellFormed(t *testing.T) {
	spec := loadSpec(t)
	var walk func(v any, at string)
	walk = func(v any, at string) {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok && !resolves(spec, ref) {
				t.Errorf("%s: unresolved $ref %s", at, ref)
			}
			for k, c := range x {
				walk(c, at+"/"+k)
			}
		case []any:
			for _, c := range x {
				walk(c, at)
			}
		}
	}
	walk(spec, "")

	paramIn := func(item map[string]any, name string) bool {
		list, _ := item["parameters"].([]any)
		for _, p := range list {
			m, _ := p.(map[string]any)
			if ref, ok := m["$ref"].(string); ok && resolves(spec, ref) {
				m = resolveMap(spec, ref)
			}
			if m["in"] == "path" && m["name"] == name {
				return true
			}
		}
		return false
	}
	ids := map[string]bool{}
	for path, raw := range spec["paths"].(map[string]any) {
		item := raw.(map[string]any)
		for key, rawOp := range item {
			if !httpMethods[key] {
				continue
			}
			op := rawOp.(map[string]any)
			id, _ := op["operationId"].(string)
			if id == "" || ids[id] {
				t.Errorf("%s %s: operationId missing or duplicated (%q)", key, path, id)
			}
			ids[id] = true
			if resp, _ := op["responses"].(map[string]any); len(resp) == 0 {
				t.Errorf("%s %s: no responses", key, path)
			}
			for _, m := range pathParamRE.FindAllStringSubmatch(path, -1) {
				if !paramIn(item, m[1]) && !paramIn(op, m[1]) {
					t.Errorf("%s %s: path variable {%s} is not declared as an in: path parameter", key, path, m[1])
				}
			}
		}
	}
}

func resolveMap(spec map[string]any, ref string) map[string]any {
	var cur any = spec
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		cur = cur.(map[string]any)[part]
	}
	m, _ := cur.(map[string]any)
	return m
}

// jsonNames returns the wire names of a struct: the json tag, or the Go field name when there is none.
func jsonNames(typ reflect.Type) []string {
	var out []string
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		name := f.Name
		if tag, ok := f.Tag.Lookup("json"); ok {
			n, _, _ := strings.Cut(tag, ",")
			if n == "-" {
				continue
			}
			if n != "" {
				name = n
			}
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// The schemas must list exactly the keys the Go types serialize.
func TestOpenAPISchemasMatchWireFormat(t *testing.T) {
	spec := loadSpec(t)
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	cases := map[string]reflect.Type{
		"ProjectState":       reflect.TypeOf(pdomain.State{}),
		"ProjectOrigin":      reflect.TypeOf(pdomain.Origin{}),
		"Membership":         reflect.TypeOf(mdomain.Membership{}),
		"Participation":      reflect.TypeOf(ptdomain.Participation{}),
		"Approval":           reflect.TypeOf(gdomain.Approval{}),
		"Event":              reflect.TypeOf(kernel.Event{}),
		"Actor":              reflect.TypeOf(kernel.Actor{}),
		"Role":               reflect.TypeOf(mdomain.Role{}),
		"Organization":       reflect.TypeOf(organization.Organization{}),
		"Department":         reflect.TypeOf(organization.Department{}),
		"User":               reflect.TypeOf(organization.User{}),
		"BudgetView":         reflect.TypeOf(fapp.BudgetView{}),
		"BudgetVersion":      reflect.TypeOf(fdomain.BudgetVersion{}),
		"CostAllocation":     reflect.TypeOf(fdomain.Allocation{}),
		"ResourceRequest":    reflect.TypeOf(rmsdomain.Request{}),
		"ResourceProjection": reflect.TypeOf(rmsdomain.Resource{}),
		"ClosureChecklist":   reflect.TypeOf(papp.ClosureChecklist{}),
		"ChecklistItem":      reflect.TypeOf(pdomain.ChecklistItem{}),
		"OperationsSummary":  reflect.TypeOf(opsapp.Summary{}),
	}
	for name, typ := range cases {
		props := schemas[name].(map[string]any)["properties"].(map[string]any)
		want := jsonNames(typ)
		got := sortedKeys(props)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("schema %s does not match %s:\n  spec: %v\n  go:   %v", name, typ, got, want)
		}
	}

	// ProjectView = ProjectState plus the caller's permissions and actions.
	view := schemas["ProjectView"].(map[string]any)["allOf"].([]any)
	if ref := view[0].(map[string]any)["$ref"]; ref != "#/components/schemas/ProjectState" {
		t.Errorf("ProjectView must extend ProjectState, got %v", ref)
	}
	extra := sortedKeys(view[1].(map[string]any)["properties"].(map[string]any))
	if !reflect.DeepEqual(extra, []string{"allowed_actions", "permissions"}) {
		t.Errorf("ProjectView extra keys: %v", extra)
	}
}

// Enumerations must mirror the Go constants they document.
func TestOpenAPIEnumsMatchCode(t *testing.T) {
	spec := loadSpec(t)
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	enum := func(name string) []string {
		var out []string
		for _, v := range schemas[name].(map[string]any)["enum"].([]any) {
			out = append(out, v.(string))
		}
		sort.Strings(out)
		return out
	}
	wantCodes := []string{"approval_required", "conflict", "dependency_unavailable", "forbidden", "governance_frozen", "internal", "invalid_transition", "not_found", "precondition_required", "retry_later", "unauthenticated", "validation_failed", "version_mismatch"}
	if got := enum("ErrorCode"); !reflect.DeepEqual(got, wantCodes) {
		t.Errorf("ErrorCode enum: %v", got)
	}
	var kinds []string
	for _, k := range gdomain.Kinds {
		kinds = append(kinds, string(k))
	}
	sort.Strings(kinds)
	if got := enum("ApprovalKind"); !reflect.DeepEqual(got, kinds) {
		t.Errorf("ApprovalKind enum %v must equal governance kinds %v", got, kinds)
	}
	statuses := []pdomain.Status{pdomain.Draft, pdomain.Proposed, pdomain.UnderReview, pdomain.Approved, pdomain.Active,
		pdomain.OnHold, pdomain.Suspended, pdomain.Closing, pdomain.Closed, pdomain.Archived, pdomain.Rejected,
		pdomain.Cancelled, pdomain.Split, pdomain.Merged}
	var want []string
	for _, s := range statuses {
		want = append(want, string(s))
	}
	sort.Strings(want)
	if got := enum("ProjectStatus"); !reflect.DeepEqual(got, want) {
		t.Errorf("ProjectStatus enum %v must equal %v", got, want)
	}
	// The {action} path takes only real transitions; allowed_actions adds freeze, which has its own endpoint.
	lifecycle := enum("LifecycleAction")
	for _, a := range lifecycle {
		if _, ok := pdomain.ParseAction(a); !ok {
			t.Errorf("LifecycleAction %q is not accepted by ParseAction", a)
		}
	}
	// And the reverse: every action a status can take is in the enum, so a new transition cannot be missed.
	for _, st := range statuses {
		for _, a := range pdomain.AllowedActions(st) {
			if !slices.Contains(lifecycle, string(a)) {
				t.Errorf("action %q (from %s) is missing from the LifecycleAction enum", a, st)
			}
		}
	}
	if _, ok := pdomain.ParseAction(string(pdomain.ActFreeze)); ok {
		t.Error("freeze must not be a lifecycle action")
	}
	allowed := append(slices.Clone(lifecycle), string(pdomain.ActFreeze))
	sort.Strings(allowed)
	if got := enum("AllowedAction"); !reflect.DeepEqual(got, allowed) {
		t.Errorf("AllowedAction enum %v must equal LifecycleAction plus freeze %v", got, allowed)
	}
}

// The error codes documented in the spec must carry the HTTP status that
// transport/http/server.go maps them to (statusOf); unmapped codes are 500.
func TestOpenAPIErrorStatusesMatchServer(t *testing.T) {
	src, err := os.ReadFile("../internal/transport/http/server.go")
	if err != nil {
		t.Fatal(err)
	}
	constValue := map[string]kernel.Code{"CodeValidation": kernel.CodeValidation, "CodeNotFound": kernel.CodeNotFound,
		"CodeConflict": kernel.CodeConflict, "CodeVersionMismatch": kernel.CodeVersionMismatch,
		"CodePreconditionRequired": kernel.CodePreconditionRequired, "CodeForbidden": kernel.CodeForbidden,
		"CodeUnauthenticated": kernel.CodeUnauthenticated, "CodeInvalidTransition": kernel.CodeInvalidTransition,
		"CodeApprovalRequired": kernel.CodeApprovalRequired, "CodeGovernanceFrozen": kernel.CodeGovernanceFrozen,
		"CodeDependency": kernel.CodeDependency, "CodeRateLimited": kernel.CodeRateLimited,
		"CodeRetryLater": kernel.Code("retry_later")}
	server := map[string]string{}
	for _, m := range statusRE.FindAllStringSubmatch(string(src), -1) {
		server[string(constValue[m[1]])] = m[2]
	}
	if len(server) != len(constValue) {
		t.Fatalf("parsed %d statusOf entries from server.go, want %d", len(server), len(constValue))
	}
	spec := loadSpec(t)
	desc := spec["components"].(map[string]any)["schemas"].(map[string]any)["ErrorCode"].(map[string]any)["description"].(string)
	documented := map[string]string{}
	for _, line := range strings.Split(desc, "\n") {
		parts := strings.SplitN(strings.TrimPrefix(strings.TrimSpace(line), "- "), ": ", 2)
		if len(parts) == 2 && strings.HasPrefix(line, "- ") {
			documented[parts[0]] = parts[1]
		}
	}
	server["internal"] = "500"
	if !reflect.DeepEqual(documented, server) {
		t.Errorf("ErrorCode status table drifted from server.go:\n  spec: %v\n  go:   %v", documented, server)
	}
}
