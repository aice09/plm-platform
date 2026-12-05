// Package talaan implements organization.Directory against the Talaan HTTP API
// (GET /api/v1/search). Directory contract (ADR-0005):
//
//   - users:         inetOrgPerson under ou=people,<base>; id = entryUUID; uid;
//     employeeType ∈ INTERNAL|EXTERNAL|RESEARCHER (missing = EXTERNAL, fail-safe);
//     departmentNumber = the department's entryUUID; disabled = pwdAccountLockedTime set.
//   - organizations: objectClass=organization under ou=organizations,<base>.
//   - departments:   objectClass=organizationalUnit directly under an organization.
package talaan

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

type Config struct {
	URL      string // https only (config refuses http outside mock mode), e.g. https://talaan.example.internal
	Username string // read-only service account (uid or DN)
	Password string
	BaseDN   string // e.g. dc=phlopentech,dc=org
	CAFile   string
	CacheTTL time.Duration
}

type Client struct {
	cfg  Config
	http *http.Client

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	v  any
	at time.Time
}

func New(cfg Config) (*Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("talaan CA file has no certificates")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = time.Minute
	}
	return &Client{cfg: cfg, http: &http.Client{Transport: tr, Timeout: 5 * time.Second}, cache: map[string]cached{}}, nil
}

type entry struct {
	DN    string              `json:"dn"`
	Attrs map[string][]string `json:"attributes"`
}

func (e entry) get(name string) string {
	for k, v := range e.Attrs { // attribute names are case-insensitive
		if strings.EqualFold(k, name) && len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

// escape implements RFC 4515 filter value escaping.
func escape(s string) string {
	r := strings.NewReplacer(`\`, `\5c`, `*`, `\2a`, `(`, `\28`, `)`, `\29`, "\x00", `\00`)
	return r.Replace(s)
}

func (c *Client) search(ctx context.Context, base, scope, filter, attrs string) ([]entry, error) {
	key := base + "|" + scope + "|" + filter + "|" + attrs
	c.mu.Lock()
	if v, ok := c.cache[key]; ok && time.Since(v.at) < c.cfg.CacheTTL {
		c.mu.Unlock()
		return v.v.([]entry), nil
	}
	c.mu.Unlock()
	q := url.Values{"base": {base}, "scope": {scope}, "filter": {filter}, "attrs": {attrs}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.cfg.URL, "/")+"/api/v1/search?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.cfg.Username, c.cfg.Password)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, sourceErr(syncCode(err), kernel.Errf(kernel.CodeDependency, "directory unavailable: %v", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound { // base entry does not exist
		return nil, nil
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, sourceErr(organization.SyncBindFailed, kernel.Errf(kernel.CodeDependency, "directory returned %s", resp.Status))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, sourceErr(organization.SyncUnreachable, kernel.Errf(kernel.CodeDependency, "directory returned %s", resp.Status))
	}
	var out []entry
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, sourceErr(organization.SyncMappingFailed, kernel.Errf(kernel.CodeDependency, "directory response: %v", err))
	}
	c.mu.Lock()
	if len(c.cache) > 10_000 {
		c.cache = map[string]cached{}
	}
	c.cache[key] = cached{v: out, at: time.Now()}
	c.mu.Unlock()
	return out, nil
}

// sourceErr classifies a failed directory read for the sync record (organization.SourceError).
func sourceErr(code string, err error) error { return &organization.SourceError{Code: code, Err: err} }

// syncCode maps a transport failure to a sync code. The raw error text is never stored.
func syncCode(err error) string {
	var ue x509.UnknownAuthorityError
	var he x509.HostnameError
	var ce *tls.CertificateVerificationError
	var ne interface{ Timeout() bool }
	switch {
	case errors.As(err, &ue), errors.As(err, &he), errors.As(err, &ce):
		return organization.SyncTLSFailed
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return organization.SyncTimeout
	}
	return organization.SyncUnreachable
}

// mail is not requested: no caller needs it, and the directory search does not match on it (SEC-18).
const userAttrs = "entryUUID,uid,cn,displayName,employeeType,departmentNumber,pwdAccountLockedTime"

func (c *Client) people() string { return "ou=people," + c.cfg.BaseDN }
func (c *Client) orgs() string   { return "ou=organizations," + c.cfg.BaseDN }

func (c *Client) toUser(ctx context.Context, e entry) organization.User {
	rel := strings.ToUpper(e.get("employeeType"))
	if rel != "INTERNAL" && rel != "RESEARCHER" {
		rel = "EXTERNAL"
	}
	u := organization.User{ID: kernel.ExternalRef(e.get("entryUUID")), Username: e.get("uid"),
		DisplayName: e.get("displayName"), Relationship: rel, Active: e.get("pwdAccountLockedTime") == ""}
	if u.DisplayName == "" {
		u.DisplayName = e.get("cn")
	}
	if d := e.get("departmentNumber"); d != "" {
		u.DepartmentID = kernel.ExternalRef(d)
		if dept, err := c.Department(ctx, u.DepartmentID); err == nil {
			u.OrgID = dept.OrgID
		}
	}
	return u
}

func (c *Client) one(ctx context.Context, base, filter, attrs, what string) (entry, error) {
	es, err := c.search(ctx, base, "sub", filter, attrs)
	if err != nil {
		return entry{}, err
	}
	if len(es) != 1 {
		return entry{}, kernel.Errf(kernel.CodeNotFound, "%s not found in the directory", what)
	}
	return es[0], nil
}

func (c *Client) User(ctx context.Context, id kernel.ExternalRef) (organization.User, error) {
	e, err := c.one(ctx, c.people(), "(&(objectClass=inetOrgPerson)(entryUUID="+escape(string(id))+"))", userAttrs, "user")
	if err != nil {
		return organization.User{}, err
	}
	return c.toUser(ctx, e), nil
}

func (c *Client) UserByUsername(ctx context.Context, username string) (organization.User, error) {
	e, err := c.one(ctx, c.people(), "(&(objectClass=inetOrgPerson)(uid="+escape(username)+"))", userAttrs, "user")
	if err != nil {
		return organization.User{}, err
	}
	return c.toUser(ctx, e), nil
}

// AllUsers lists every inetOrgPerson under ou=people (the directory sync, ADR-0021).
func (c *Client) AllUsers(ctx context.Context) ([]organization.User, error) {
	es, err := c.search(ctx, c.people(), "sub", "(objectClass=inetOrgPerson)", userAttrs)
	if err != nil {
		return nil, err
	}
	out := make([]organization.User, 0, len(es))
	for _, e := range es {
		out = append(out, c.toUser(ctx, e))
	}
	return out, nil
}

// SearchUsers filters by organization in the LDAP query itself: the matching departmentNumber values are the
// organization's departments, so a member is found even when more than limit others match.
func (c *Client) SearchUsers(ctx context.Context, query string, orgID kernel.ExternalRef, limit int) ([]organization.User, error) {
	q := escape(query)
	filter := "(&(objectClass=inetOrgPerson)(|(uid=*" + q + "*)(cn=*" + q + "*)))"
	if orgID != "" {
		depts, err := c.Departments(ctx, orgID)
		if err != nil {
			return nil, err
		}
		if len(depts) == 0 {
			return []organization.User{}, nil
		}
		var deptClause strings.Builder
		deptClause.WriteString("(|")
		for _, d := range depts {
			deptClause.WriteString("(departmentNumber=" + escape(string(d.ID)) + ")")
		}
		deptClause.WriteString(")")
		filter = "(&(objectClass=inetOrgPerson)(|(uid=*" + q + "*)(cn=*" + q + "*))" + deptClause.String() + ")"
	}
	es, err := c.search(ctx, c.people(), "sub", filter, userAttrs)
	if err != nil {
		return nil, err
	}
	out := []organization.User{}
	for i, e := range es {
		if i == limit {
			break
		}
		out = append(out, c.toUser(ctx, e))
	}
	return out, nil
}

func (c *Client) Organization(ctx context.Context, id kernel.ExternalRef) (organization.Organization, error) {
	e, err := c.one(ctx, c.orgs(), "(&(objectClass=organization)(entryUUID="+escape(string(id))+"))", "entryUUID,o", "organization")
	if err != nil {
		return organization.Organization{}, err
	}
	return organization.Organization{ID: id, Name: e.get("o"), Active: true}, nil
}

func (c *Client) Organizations(ctx context.Context) ([]organization.Organization, error) {
	es, err := c.search(ctx, c.orgs(), "one", "(objectClass=organization)", "entryUUID,o")
	if err != nil {
		return nil, err
	}
	out := []organization.Organization{}
	for _, e := range es {
		out = append(out, organization.Organization{ID: kernel.ExternalRef(e.get("entryUUID")), Name: e.get("o"), Active: true})
	}
	return out, nil
}

// orgOf resolves the organization owning a department from its parent DN.
func (c *Client) orgOf(ctx context.Context, deptDN string) (kernel.ExternalRef, error) {
	_, parent, ok := strings.Cut(deptDN, ",")
	if !ok {
		return "", kernel.Errf(kernel.CodeNotFound, "department has no parent organization")
	}
	es, err := c.search(ctx, parent, "base", "(objectClass=organization)", "entryUUID")
	if err != nil {
		return "", err
	}
	if len(es) != 1 {
		return "", kernel.Errf(kernel.CodeNotFound, "department is not directly under an organization")
	}
	return kernel.ExternalRef(es[0].get("entryUUID")), nil
}

func (c *Client) Department(ctx context.Context, id kernel.ExternalRef) (organization.Department, error) {
	e, err := c.one(ctx, c.orgs(), "(&(objectClass=organizationalUnit)(entryUUID="+escape(string(id))+"))", "entryUUID,ou", "department")
	if err != nil {
		return organization.Department{}, err
	}
	org, err := c.orgOf(ctx, e.DN)
	if err != nil {
		return organization.Department{}, err
	}
	return organization.Department{ID: id, OrgID: org, Name: e.get("ou"), Active: true}, nil
}

func (c *Client) Departments(ctx context.Context, orgID kernel.ExternalRef) ([]organization.Department, error) {
	o, err := c.one(ctx, c.orgs(), "(&(objectClass=organization)(entryUUID="+escape(string(orgID))+"))", "entryUUID", "organization")
	if err != nil {
		return nil, err
	}
	es, err := c.search(ctx, o.DN, "one", "(objectClass=organizationalUnit)", "entryUUID,ou")
	if err != nil {
		return nil, err
	}
	out := []organization.Department{}
	for _, e := range es {
		out = append(out, organization.Department{ID: kernel.ExternalRef(e.get("entryUUID")), OrgID: orgID, Name: e.get("ou"), Active: true})
	}
	return out, nil
}

// Changes lists organizations and departments modified since `after` (unix
// seconds). Deletions are not visible to a read-only account: the reconciler
// detects them by full comparison (ADR-0005).
func (c *Client) Changes(ctx context.Context, after uint64, limit int) ([]organization.Change, uint64, error) {
	since := time.Unix(int64(after), 0).UTC().Format("20060102150405Z")
	es, err := c.search(ctx, c.orgs(), "sub", "(&(|(objectClass=organization)(objectClass=organizationalUnit))(modifyTimestamp>="+since+"))",
		"entryUUID,objectClass,modifyTimestamp")
	if err != nil {
		return nil, after, err
	}
	next := after
	var out []organization.Change
	for _, e := range es {
		ts, _ := time.Parse("20060102150405Z", e.get("modifyTimestamp"))
		kind := "department"
		for k, v := range e.Attrs {
			if strings.EqualFold(k, "objectClass") {
				for _, oc := range v {
					if strings.EqualFold(oc, "organization") {
						kind = "organization"
					}
				}
			}
		}
		out = append(out, organization.Change{Kind: kind, ID: kernel.ExternalRef(e.get("entryUUID")), Op: "modify", OccurredAt: ts})
		if u := uint64(ts.Unix()); u > next {
			next = u
		}
		if len(out) == limit {
			break
		}
	}
	return out, next, nil
}

var _ organization.Directory = (*Client)(nil)
