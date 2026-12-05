package ldap

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"

	goldap "github.com/go-ldap/ldap/v3"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// entry builds an LDAP entry from attribute pairs (name, value, name, value, ...).
func entry(dn string, pairs ...string) *goldap.Entry {
	e := &goldap.Entry{DN: dn}
	for i := 0; i+1 < len(pairs); i += 2 {
		e.Attributes = append(e.Attributes, &goldap.EntryAttribute{Name: pairs[i], Values: []string{pairs[i+1]}})
	}
	return e
}

// ADR-0005 mapping: the entry fields the sync stores.
func TestMapUser(t *testing.T) {
	cases := []struct {
		name    string
		entry   *goldap.Entry
		want    organization.User
		wantErr string
	}{
		{"internal with display name",
			entry("uid=ann,ou=people,dc=x", "entryUUID", "u-1", "uid", "ann", "displayName", "Ann", "employeeType", "internal", "departmentNumber", "d-1"),
			organization.User{ID: "u-1", Username: "ann", DisplayName: "Ann", Relationship: "INTERNAL", DepartmentID: "d-1", Active: true}, ""},
		{"name falls back to cn, researcher kept",
			entry("uid=bo,ou=people,dc=x", "entryUUID", "u-2", "uid", "bo", "cn", "Bo", "employeeType", "RESEARCHER"),
			organization.User{ID: "u-2", Username: "bo", DisplayName: "Bo", Relationship: "RESEARCHER", Active: true}, ""},
		{"missing employeeType is external",
			entry("uid=cy,ou=people,dc=x", "entryUUID", "u-3", "uid", "cy"),
			organization.User{ID: "u-3", Username: "cy", Relationship: "EXTERNAL", Active: true}, ""},
		{"unknown employeeType is external",
			entry("uid=di,ou=people,dc=x", "entryUUID", "u-4", "uid", "di", "employeeType", "CONTRACTOR"),
			organization.User{ID: "u-4", Username: "di", Relationship: "EXTERNAL", Active: true}, ""},
		{"locked account is inactive",
			entry("uid=ed,ou=people,dc=x", "entryUUID", "u-5", "uid", "ed", "pwdAccountLockedTime", "000001010000Z"),
			organization.User{ID: "u-5", Username: "ed", Relationship: "EXTERNAL", Active: false}, ""},
		{"attribute names match case-insensitively",
			entry("uid=fi,ou=people,dc=x", "entryuuid", "u-6", "UID", "fi"),
			organization.User{ID: "u-6", Username: "fi", Relationship: "EXTERNAL", Active: true}, ""},
		{"no entryUUID is a mapping failure", entry("uid=gu,ou=people,dc=x", "uid", "gu"), organization.User{}, "entryUUID"},
		{"no uid is a mapping failure", entry("cn=h,ou=people,dc=x", "entryUUID", "u-7"), organization.User{}, "uid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := mapUser(c.entry)
			if c.wantErr != "" {
				assertMappingErr(t, err, c.wantErr)
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("mapUser = %+v, %v; want %+v", got, err, c.want)
			}
		})
	}
}

func TestMapOrganizationAndDepartment(t *testing.T) {
	org, err := mapOrganization(entry("o=Alpha,ou=organizations,dc=x", "entryUUID", "org-1", "o", "Alpha"))
	if err != nil || org != (organization.Organization{ID: "org-1", Name: "Alpha", Active: true}) {
		t.Fatalf("organization = %+v, %v", org, err)
	}
	dept, err := mapDepartment(entry("ou=R&D,o=Alpha,ou=organizations,dc=x", "entryUUID", "dept-1", "ou", "R&D"), "org-1")
	if err != nil || dept != (organization.Department{ID: "dept-1", OrgID: "org-1", Name: "R&D", Active: true}) {
		t.Fatalf("department = %+v, %v", dept, err)
	}
	_, err = mapOrganization(entry("o=Beta,dc=x", "o", "Beta"))
	assertMappingErr(t, err, "entryUUID")
	_, err = mapDepartment(entry("ou=Ops,dc=x", "ou", "Ops"), "org-1")
	assertMappingErr(t, err, "entryUUID")
}

func assertMappingErr(t *testing.T, err error, what string) {
	t.Helper()
	var se *organization.SourceError
	if !errors.As(err, &se) || se.Code != organization.SyncMappingFailed {
		t.Fatalf("want mapping_failed for %s, got %v", what, err)
	}
	if kernel.CodeOf(err) != kernel.CodeValidation {
		t.Fatalf("mapping error kind: %v", kernel.CodeOf(err))
	}
}

// Transport and TLS failures are classified without a directory server.
func TestClassify(t *testing.T) {
	timeout := &net.OpError{Op: "dial", Err: timeoutErr{}}
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"unknown authority", x509.UnknownAuthorityError{}, organization.SyncTLSFailed},
		{"wrapped hostname mismatch", &goldap.Error{ResultCode: goldap.ErrorNetwork, Err: x509.HostnameError{}}, organization.SyncTLSFailed},
		{"deadline", context.DeadlineExceeded, organization.SyncTimeout},
		{"network timeout", timeout, organization.SyncTimeout},
		{"refused", errors.New("connection refused"), organization.SyncUnreachable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classify(c.err); got != c.want {
				t.Fatalf("classify = %s, want %s", got, c.want)
			}
		})
	}
}

// A directory answer to the bind is a bind failure; a transport failure during the bind is classified as transport.
func TestBindCode(t *testing.T) {
	if got := bindCode(&goldap.Error{ResultCode: goldap.LDAPResultInvalidCredentials}); got != organization.SyncBindFailed {
		t.Fatalf("invalid credentials: %s", got)
	}
	if got := bindCode(&goldap.Error{ResultCode: goldap.ErrorNetwork, Err: context.DeadlineExceeded}); got != organization.SyncTimeout {
		t.Fatalf("network timeout during bind: %s", got)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return false }

// newCA returns a self-signed certificate PEM, and the certificate for a server listening on localhost.
func newCA(t *testing.T) (certPEM []byte, serverCert tls.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return certPEM, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestNewRefusesBadConfig(t *testing.T) {
	pemCA, _ := newCA(t)
	cases := map[string]Config{
		"plain ldap": {URL: "ldap://127.0.0.1:389", CAPEM: string(pemCA)},
		"no ca":      {URL: "ldaps://127.0.0.1:636", CAPEM: "not pem"},
		"no url":     {CAPEM: string(pemCA)},
	}
	for name, cfg := range cases {
		if _, err := New(cfg); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	if _, err := New(Config{URL: "ldaps://127.0.0.1:636", CAPEM: string(pemCA)}); err != nil {
		t.Fatalf("valid config refused: %v", err)
	}
}

// A closed port is unreachable; a server whose certificate the CA bundle does not trust fails TLS.
func TestSessionFailureCodes(t *testing.T) {
	ctx := context.Background()
	pemCA, _ := newCA(t)
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := closed.Addr().String()
	_ = closed.Close()
	c, _ := New(Config{URL: "ldaps://" + addr, CAPEM: string(pemCA), BaseDN: "dc=x", Timeout: 2 * time.Second})
	if _, err := c.Organizations(ctx); codeOf(err) != organization.SyncUnreachable {
		t.Fatalf("closed port: %v", err)
	}

	otherCA, _ := newCA(t) // trusts a different certificate than the server presents
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{serverCertFor(t)}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = conn.(*tls.Conn).Handshake(); _ = conn.Close() }()
		}
	}()
	c, _ = New(Config{URL: "ldaps://" + ln.Addr().String(), CAPEM: string(otherCA), BaseDN: "dc=x", Timeout: 2 * time.Second})
	if _, err := c.AllUsers(ctx); codeOf(err) != organization.SyncTLSFailed {
		t.Fatalf("untrusted certificate: %v", err)
	}
}

// codeOf returns the sync code of a SourceError, or "" for other errors.
func codeOf(err error) string {
	var se *organization.SourceError
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

// serverCertFor makes a server certificate for localhost, signed by a CA the tests do not trust.
func serverCertFor(t *testing.T) tls.Certificate {
	_, cert := newCA(t)
	return cert
}
