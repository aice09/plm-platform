// Package ldap implements the directory sync's read side (application.SyncSource) against an LDAP directory
// over LDAPS (ADR-0021). The mapping is ADR-0005's, the same as the Talaan HTTP adapter:
//
//   - users:         inetOrgPerson under ou=people,<base>; id = entryUUID; uid; employeeType ∈ INTERNAL|EXTERNAL|
//     RESEARCHER (missing = EXTERNAL, fail-safe); departmentNumber = the department's entryUUID; inactive when
//     pwdAccountLockedTime is set.
//   - organizations: objectClass=organization directly under ou=organizations,<base>; name = o.
//   - departments:   objectClass=organizationalUnit directly under an organization; name = ou.
//
// Every call opens its own connection, binds, reads and closes. Only ldaps:// is accepted, and TLS trusts the
// configured CA bundle alone. Failures are returned as organization.SourceError with a sync code; neither the
// bind DN, the password nor raw LDAP text is ever in a code or in the error message.
package ldap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	goldap "github.com/go-ldap/ldap/v3"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
	"github.com/aice09/plm-platform/services/api/internal/organization/application"
)

// Config is the connection to the directory. BindPassword is used for the bind only.
type Config struct {
	URL          string // ldaps:// only
	BindDN       string
	BindPassword string
	BaseDN       string
	CAPEM        string // PEM bundle that verifies the server certificate; the only roots trusted
	Timeout      time.Duration
}

// DefaultTimeout bounds dialing, the bind and each search when Config.Timeout is 0.
const DefaultTimeout = 15 * time.Second

// pageSize is the paged-search size for users.
const pageSize = 500

// Attributes read per entry type.
var (
	orgAttrs  = []string{"entryUUID", "o"}
	deptAttrs = []string{"entryUUID", "ou"}
	userAttrs = []string{"entryUUID", "uid", "cn", "displayName", "employeeType", "departmentNumber", "pwdAccountLockedTime"}
)

// Client reads the directory. It holds no connection: each call dials.
type Client struct {
	cfg   Config
	roots *x509.CertPool
}

// New checks the configuration and the CA bundle. It does not dial.
func New(cfg Config) (*Client, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Scheme != "ldaps" || u.Host == "" {
		return nil, errors.New("the directory URL must be ldaps://")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(cfg.CAPEM)) {
		return nil, errors.New("the directory CA bundle holds no certificate")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultTimeout
	}
	return &Client{cfg: cfg, roots: pool}, nil
}

var _ application.SyncSource = (*Client)(nil)

// Organizations lists the organizations under ou=organizations.
func (c *Client) Organizations(ctx context.Context) ([]organization.Organization, error) {
	conn, done, err := c.session(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	entries, err := c.search(ctx, conn, "ou=organizations,"+c.cfg.BaseDN, goldap.ScopeSingleLevel,
		"(objectClass=organization)", orgAttrs, false)
	if err != nil {
		return nil, err
	}
	out := make([]organization.Organization, 0, len(entries))
	for _, e := range entries {
		o, err := mapOrganization(e)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// Departments lists the departments directly under one organization.
func (c *Client) Departments(ctx context.Context, orgID kernel.ExternalRef) ([]organization.Department, error) {
	conn, done, err := c.session(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	orgs, err := c.search(ctx, conn, "ou=organizations,"+c.cfg.BaseDN, goldap.ScopeSingleLevel,
		"(&(objectClass=organization)(entryUUID="+goldap.EscapeFilter(string(orgID))+"))", []string{"entryUUID"}, false)
	if err != nil {
		return nil, err
	}
	if len(orgs) != 1 {
		return []organization.Department{}, nil
	}
	entries, err := c.search(ctx, conn, orgs[0].DN, goldap.ScopeSingleLevel, "(objectClass=organizationalUnit)", deptAttrs, false)
	if err != nil {
		return nil, err
	}
	out := make([]organization.Department, 0, len(entries))
	for _, e := range entries {
		d, err := mapDepartment(e, orgID)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// AllUsers lists every inetOrgPerson under ou=people, in pages.
func (c *Client) AllUsers(ctx context.Context) ([]organization.User, error) {
	conn, done, err := c.session(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	entries, err := c.search(ctx, conn, "ou=people,"+c.cfg.BaseDN, goldap.ScopeWholeSubtree,
		"(objectClass=inetOrgPerson)", userAttrs, true)
	if err != nil {
		return nil, err
	}
	out := make([]organization.User, 0, len(entries))
	for _, e := range entries {
		u, err := mapUser(e)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// session dials, binds and returns the connection with a function that ends it. A cancelled context closes the
// connection, which ends a blocked read.
func (c *Client) session(ctx context.Context) (*goldap.Conn, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, ctxErr(err)
	}
	conn, err := goldap.DialURL(c.cfg.URL,
		goldap.DialWithDialer(&net.Dialer{Timeout: c.cfg.Timeout}),
		goldap.DialWithTLSConfig(&tls.Config{RootCAs: c.roots, MinVersion: tls.VersionTLS12}))
	if err != nil {
		return nil, nil, sourceErr(classify(err), "directory unreachable")
	}
	conn.SetTimeout(c.cfg.Timeout)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	done := func() {
		stop()
		_ = conn.Close()
	}
	if err := conn.Bind(c.cfg.BindDN, c.cfg.BindPassword); err != nil {
		done()
		if ctx.Err() != nil {
			return nil, nil, ctxErr(ctx.Err())
		}
		return nil, nil, sourceErr(bindCode(err), "directory bind failed")
	}
	return conn, done, nil
}

// search runs one search. A missing base entry (noSuchObject) reads as no entries, as the Talaan adapter's 404
// does; the sync refuses an empty snapshot anyway.
func (c *Client) search(ctx context.Context, conn *goldap.Conn, base string, scope int, filter string, attrs []string, paged bool) ([]*goldap.Entry, error) {
	req := goldap.NewSearchRequest(base, scope, goldap.NeverDerefAliases, 0, 0, false, filter, attrs, nil)
	var res *goldap.SearchResult
	var err error
	if paged {
		res, err = conn.SearchWithPaging(req, pageSize)
	} else {
		res, err = conn.Search(req)
	}
	if goldap.IsErrorWithCode(err, goldap.LDAPResultNoSuchObject) {
		return nil, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctxErr(ctx.Err())
		}
		if goldap.IsErrorWithCode(err, goldap.LDAPResultInsufficientAccessRights) {
			return nil, sourceErr(organization.SyncBindFailed, "directory search refused")
		}
		return nil, sourceErr(classify(err), "directory search failed")
	}
	return res.Entries, nil
}

// classify maps a transport or TLS failure to a sync code. It looks through go-ldap's wrapping.
func classify(err error) string {
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var verify *tls.CertificateVerificationError
	var netErr net.Error
	switch {
	case errors.As(err, &unknown), errors.As(err, &hostname), errors.As(err, &verify):
		return organization.SyncTLSFailed
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return organization.SyncTimeout
	}
	return organization.SyncUnreachable
}

// bindCode maps a bind failure: a directory answer is a bind failure, a transport failure is classified.
func bindCode(err error) string {
	var le *goldap.Error
	if errors.As(err, &le) && le.ResultCode != goldap.ErrorNetwork {
		return organization.SyncBindFailed
	}
	return classify(err)
}

// ctxErr classifies a cancelled or expired context.
func ctxErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return sourceErr(organization.SyncTimeout, "directory timed out")
	}
	return sourceErr(organization.SyncUnreachable, "directory request cancelled")
}

// sourceErr is a failed read with its sync code. The message is generic: it never carries LDAP text.
func sourceErr(code, msg string) error {
	return &organization.SourceError{Code: code, Err: kernel.Errf(kernel.CodeDependency, "%s", msg)}
}

// mappingErr marks an entry the mapping cannot store. The run fails with mapping_failed.
func mappingErr(what string) error {
	return &organization.SourceError{Code: organization.SyncMappingFailed,
		Err: kernel.Errf(kernel.CodeValidation, "directory entry has no %s", what)}
}

// attr returns the first value of an attribute, matching the name case-insensitively.
func attr(e *goldap.Entry, name string) string {
	for _, a := range e.Attributes {
		if strings.EqualFold(a.Name, name) && len(a.Values) > 0 {
			return a.Values[0]
		}
	}
	return ""
}

func mapOrganization(e *goldap.Entry) (organization.Organization, error) {
	id := attr(e, "entryUUID")
	if id == "" {
		return organization.Organization{}, mappingErr("entryUUID")
	}
	return organization.Organization{ID: kernel.ExternalRef(id), Name: attr(e, "o"), Active: true}, nil
}

func mapDepartment(e *goldap.Entry, orgID kernel.ExternalRef) (organization.Department, error) {
	id := attr(e, "entryUUID")
	if id == "" {
		return organization.Department{}, mappingErr("entryUUID")
	}
	return organization.Department{ID: kernel.ExternalRef(id), OrgID: orgID, Name: attr(e, "ou"), Active: true}, nil
}

// mapUser follows ADR-0005. The organization is set later from the department (checkSnapshot).
func mapUser(e *goldap.Entry) (organization.User, error) {
	id, uid := attr(e, "entryUUID"), attr(e, "uid")
	if id == "" {
		return organization.User{}, mappingErr("entryUUID")
	}
	if uid == "" {
		return organization.User{}, mappingErr("uid")
	}
	rel := strings.ToUpper(attr(e, "employeeType"))
	if rel != "INTERNAL" && rel != "RESEARCHER" {
		rel = "EXTERNAL"
	}
	name := attr(e, "displayName")
	if name == "" {
		name = attr(e, "cn")
	}
	return organization.User{ID: kernel.ExternalRef(id), Username: uid, DisplayName: name, Relationship: rel,
		DepartmentID: kernel.ExternalRef(attr(e, "departmentNumber")), Active: attr(e, "pwdAccountLockedTime") == ""}, nil
}
