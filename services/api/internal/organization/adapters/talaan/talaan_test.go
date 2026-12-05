package talaan

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

const base = "dc=t"

// fakeTalaan answers the three searches the adapter makes for one organization with two departments, and records
// the filters it was asked for on people.
func fakeTalaan(t *testing.T, status int) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var peopleFilters []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		q := r.URL.Query()
		var out []map[string]any
		switch q.Get("base") {
		case "ou=organizations," + base:
			out = []map[string]any{{"dn": "o=org-a,ou=organizations," + base,
				"attributes": map[string]any{"entryUUID": []string{"org-a"}, "o": []string{"Alpha"}}}}
		case "o=org-a,ou=organizations," + base:
			out = []map[string]any{
				{"dn": "ou=r,o=org-a,ou=organizations," + base, "attributes": map[string]any{"entryUUID": []string{"dept-a1"}, "ou": []string{"R"}}},
				{"dn": "ou=o,o=org-a,ou=organizations," + base, "attributes": map[string]any{"entryUUID": []string{"dept-a2"}, "ou": []string{"O"}}},
			}
		case "ou=people," + base:
			mu.Lock()
			peopleFilters = append(peopleFilters, q.Get("filter"))
			mu.Unlock()
			out = []map[string]any{{"dn": "uid=bob,ou=people," + base,
				"attributes": map[string]any{"entryUUID": []string{"u-bob"}, "uid": []string{"bob"}, "cn": []string{"Bob"}}}}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return srv, &peopleFilters
}

func client(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	c, err := New(Config{URL: srv.URL, Username: "svc", Password: "pw", BaseDN: base})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The organization filter is part of the LDAP query: the organization's departmentNumber values, before the limit.
func TestSearchUsersFiltersByOrganizationInTheQuery(t *testing.T) {
	srv, filters := fakeTalaan(t, http.StatusOK)
	users, err := client(t, srv).SearchUsers(context.Background(), "bob", "org-a", 20)
	if err != nil || len(users) != 1 || users[0].ID != "u-bob" {
		t.Fatalf("search: %+v %v", users, err)
	}
	f := (*filters)[0]
	for _, want := range []string{"(uid=*bob*)", "(departmentNumber=dept-a1)", "(departmentNumber=dept-a2)"} {
		if !strings.Contains(f, want) {
			t.Fatalf("filter %q lacks %s", f, want)
		}
	}
	if _, err := client(t, srv).SearchUsers(context.Background(), "bob", "", 20); err != nil {
		t.Fatal(err)
	}
	if strings.Contains((*filters)[1], "departmentNumber") {
		t.Fatalf("no organization must not filter by department: %q", (*filters)[1])
	}
}

// A rejected bind is classified for the sync record; the kernel code still reads as a dependency failure.
func TestSourceFailureIsClassified(t *testing.T) {
	srv, _ := fakeTalaan(t, http.StatusUnauthorized)
	_, err := client(t, srv).AllUsers(context.Background())
	var se *organization.SourceError
	if !errors.As(err, &se) || se.Code != organization.SyncBindFailed {
		t.Fatalf("want bind_failed, got %v", err)
	}
	if kernel.CodeOf(err) != kernel.CodeDependency {
		t.Fatalf("the API code must stay dependency_unavailable: %v", kernel.CodeOf(err))
	}
}

func TestAllUsersReadsEveryPerson(t *testing.T) {
	srv, filters := fakeTalaan(t, http.StatusOK)
	users, err := client(t, srv).AllUsers(context.Background())
	if err != nil || len(users) != 1 || users[0].Username != "bob" {
		t.Fatalf("all users: %+v %v", users, err)
	}
	if (*filters)[0] != "(objectClass=inetOrgPerson)" {
		t.Fatalf("all users filter: %q", (*filters)[0])
	}
}

// Transport failures map to the sync codes without keeping their text.
func TestSyncCodeClassifiesTransportFailures(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"timeout", &url.Error{Op: "Get", URL: "x", Err: context.DeadlineExceeded}, organization.SyncTimeout},
		{"tls", x509.UnknownAuthorityError{}, organization.SyncTLSFailed},
		{"refused", io.ErrUnexpectedEOF, organization.SyncUnreachable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := syncCode(c.err); got != c.want {
				t.Fatalf("want %s, got %s", c.want, got)
			}
		})
	}
}
