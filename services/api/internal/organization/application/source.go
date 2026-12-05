package application

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/authz"
	"github.com/aice09/plm-platform/services/api/internal/identity"
	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/organization"
)

// The directory source modes (ADR-0021).
const (
	ModeLDAP  = "ldap"
	ModeLocal = "local"
)

// SourceRecord is the stored directory source. The password is kept as ciphertext only.
type SourceRecord struct {
	Mode               string
	URL                string
	BindDN             string
	BaseDN             string
	CAPEM              string
	PasswordCiphertext []byte // nil when no bind password is stored
	PasswordKeyID      string
	UpdatedAt          time.Time
	UpdatedBy          kernel.Actor
}

// SourceStore is the port to the directory_source row.
type SourceStore interface {
	// Read returns the stored source, or nil when none is configured. With lock, it first takes the transaction
	// lock that serializes source changes, and must run inside a transaction.
	Read(ctx context.Context, lock bool) (*SourceRecord, error)
	// Write replaces the stored source.
	Write(ctx context.Context, next SourceRecord) error
}

// Sealer encrypts the stored bind password (platform/secrets). Enabled is false when no key is configured.
type Sealer interface {
	Enabled() bool
	KeyID() string
	Seal(plain []byte) (blob []byte, keyID string, err error)
	Open(blob []byte) ([]byte, error)
}

// LDAPSettings is what the LDAP client needs. The password is only ever passed to the client, never stored here.
type LDAPSettings struct {
	URL, BindDN, BaseDN, CAPEM, BindPassword string
}

// StoredSource is the SourceProvider of the worker: the LDAP client built from the stored source, nothing in
// local mode, and the deploy-time adapter when no source is stored (ADR-0021).
type StoredSource struct {
	Store   SourceStore
	Env     SyncSource
	Secrets interface {
		Open(blob []byte) ([]byte, error)
	}
	// NewLDAP builds the LDAP client. Bootstrap passes the adapter; the application layer does not import it.
	NewLDAP func(LDAPSettings) (SyncSource, error)
}

var _ SourceProvider = (*StoredSource)(nil)

// LocalMode reports whether the stored source is PLM-managed.
func (p *StoredSource) LocalMode(ctx context.Context) (bool, error) {
	r, err := p.Store.Read(ctx, false)
	if err != nil {
		return false, err
	}
	return r != nil && r.Mode == ModeLocal, nil
}

// Select returns the source for one run. A stored secret that cannot be opened is an internal failure of the run.
func (p *StoredSource) Select(ctx context.Context) (SyncSource, error) {
	r, err := p.Store.Read(ctx, false)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return p.Env, nil
	}
	if r.Mode == ModeLocal {
		return nil, ErrLocalMode
	}
	if len(r.PasswordCiphertext) == 0 {
		return nil, errors.New("the stored directory source has no bind password")
	}
	pw, err := p.Secrets.Open(r.PasswordCiphertext)
	if err != nil {
		return nil, fmt.Errorf("open the stored bind password: %w", err)
	}
	return p.NewLDAP(LDAPSettings{URL: r.URL, BindDN: r.BindDN, BaseDN: r.BaseDN, CAPEM: r.CAPEM, BindPassword: string(pw)})
}

// SourceView is the directory source as the API shows it. It never carries the password or its ciphertext.
type SourceView struct {
	Mode        string    `json:"mode"`
	URL         string    `json:"url"`
	BindDN      string    `json:"bind_dn"`
	BaseDN      string    `json:"base_dn"`
	CAPEM       string    `json:"ca_pem"`
	PasswordSet bool      `json:"password_set"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// SourceInput is a PUT of the directory source. BindPassword nil keeps the stored password; "" is refused.
type SourceInput struct {
	Mode         string
	URL          string
	BindDN       string
	BaseDN       string
	CAPEM        string
	BindPassword *string
}

// sourceAudit is the redacted view written to admin_audit: the password is "set" or "unchanged", or absent.
type sourceAudit struct {
	Mode         string    `json:"mode,omitempty"`
	URL          string    `json:"url,omitempty"`
	BindDN       string    `json:"bind_dn,omitempty"`
	BaseDN       string    `json:"base_dn,omitempty"`
	CAPEM        string    `json:"ca_pem,omitempty"`
	BindPassword string    `json:"bind_password,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// SourceService administers the directory source (ADR-0021). Every change is audited in the same transaction.
type SourceService struct {
	UoW    kernel.UnitOfWork
	Store  SourceStore
	Sealer Sealer
	Audit  kernel.Auditor
	Clock  kernel.Clock
	// Tables reads the directory tables. A switch to local needs the acting administrator to be an active row there:
	// once local, the tables answer every lookup, so an administrator they do not hold would be refused at sign-in.
	Tables interface {
		User(ctx context.Context, id kernel.ExternalRef) (organization.User, error)
	}
}

// Get returns the stored directory source, for administrators and auditors. With no stored row it is
// kernel.CodeNotFound: the deploy-time adapter is the source, as for organization owners.
func (s *SourceService) Get(ctx context.Context, sub identity.Subject) (SourceView, error) {
	if err := authz.CanViewOperations(sub); err != nil {
		return SourceView{}, err
	}
	r, err := s.Store.Read(ctx, false)
	if err != nil {
		return SourceView{}, err
	}
	if r == nil {
		return SourceView{}, kernel.Errf(kernel.CodeNotFound, "no directory source is configured")
	}
	return viewOf(*r), nil
}

// Set replaces the directory source. Administrators only; a reason is required; audited with the password redacted.
func (s *SourceService) Set(ctx context.Context, sub identity.Subject, in SourceInput, reason string) (SourceView, error) {
	if err := authz.CanAdminister(sub); err != nil {
		return SourceView{}, err
	}
	if reason == "" {
		return SourceView{}, kernel.Errf(kernel.CodeValidation, "a directory source change needs a reason")
	}
	if err := validateSource(in); err != nil {
		return SourceView{}, err
	}
	now := s.Clock.Now()
	var out SourceView
	err := s.UoW.Do(ctx, func(ctx context.Context) error {
		before, err := s.Store.Read(ctx, true)
		if err != nil {
			return err
		}
		if in.Mode == ModeLocal && (before == nil || before.Mode != ModeLocal) {
			if err := s.requireOwnRow(ctx, sub); err != nil {
				return err
			}
		}
		next, err := s.compose(in, before, now, sub.Actor())
		if err != nil {
			return err
		}
		if err := s.Store.Write(ctx, next); err != nil {
			return err
		}
		out = viewOf(next)
		var beforeAudit *sourceAudit
		if before != nil {
			beforeAudit = auditOf(*before, "")
		}
		after := auditOf(next, passwordChange(in, before))
		return s.Audit.Audit(ctx, kernel.AuditEntry{OccurredAt: now, Actor: sub.Actor(), Action: "directory_source.set",
			Target: "directory_source", Reason: reason, Before: beforeAudit, After: after, CorrelationID: kernel.CorrelationID(ctx)})
	})
	return out, err
}

// requireOwnRow refuses a switch to local when the acting administrator is not an active row of the tables. An
// empty or never-synced table would refuse every sign-in once local, the switch's own administrator included, and
// nothing could then undo it. Run a sync first, so the tables hold the administrator.
func (s *SourceService) requireOwnRow(ctx context.Context, sub identity.Subject) error {
	u, err := s.Tables.User(ctx, sub.UserID)
	if kernel.CodeOf(err) == kernel.CodeNotFound || (err == nil && !u.Active) {
		return kernel.Errf(kernel.CodeConflict, "your account is not an active row of the directory tables: sync the directory before switching to local, or every sign-in would be refused")
	}
	return err
}

// compose builds the row to store: the input, with the password sealed, kept, or re-sealed under the current key.
func (s *SourceService) compose(in SourceInput, before *SourceRecord, now time.Time, actor kernel.Actor) (SourceRecord, error) {
	// ldap needs a key before anything else: without one it cannot run, whatever the password says (409).
	if in.Mode == ModeLDAP && !s.Sealer.Enabled() {
		return SourceRecord{}, kernel.Errf(kernel.CodeConflict, "PLM_SECRETS_KEY is not configured: ldap mode cannot run")
	}
	next := SourceRecord{Mode: in.Mode, URL: in.URL, BindDN: in.BindDN, BaseDN: in.BaseDN, CAPEM: in.CAPEM,
		UpdatedAt: now, UpdatedBy: actor}
	switch {
	case in.BindPassword != nil:
		if !s.Sealer.Enabled() {
			return SourceRecord{}, kernel.Errf(kernel.CodeConflict, "PLM_SECRETS_KEY is not configured: a bind password cannot be stored")
		}
		blob, kid, err := s.Sealer.Seal([]byte(*in.BindPassword))
		if err != nil {
			return SourceRecord{}, err
		}
		next.PasswordCiphertext, next.PasswordKeyID = blob, kid
	case before != nil && len(before.PasswordCiphertext) > 0:
		blob, kid := before.PasswordCiphertext, before.PasswordKeyID
		// Rotation: the next update re-seals a password under the current key (ADR-0021).
		if s.Sealer.Enabled() && kid != s.Sealer.KeyID() {
			plain, err := s.Sealer.Open(blob)
			if err != nil {
				return SourceRecord{}, kernel.Errf(kernel.CodeValidation, "the stored bind password cannot be decrypted; send bind_password again")
			}
			if blob, kid, err = s.Sealer.Seal(plain); err != nil {
				return SourceRecord{}, err
			}
		}
		next.PasswordCiphertext, next.PasswordKeyID = blob, kid
	}
	if in.Mode == ModeLDAP && len(next.PasswordCiphertext) == 0 {
		return SourceRecord{}, kernel.Errf(kernel.CodeValidation, "bind_password is required: no password is stored")
	}
	return next, nil
}

// validateSource checks the fields without the stored state. Connection fields are required in ldap mode, and
// checked whenever they are given, so a local-mode row keeps only valid values for a later switch back.
func validateSource(in SourceInput) error {
	if in.Mode != ModeLDAP && in.Mode != ModeLocal {
		return kernel.Errf(kernel.CodeValidation, "mode must be ldap or local")
	}
	if in.BindPassword != nil && *in.BindPassword == "" {
		return kernel.Errf(kernel.CodeValidation, "bind_password must not be empty; leave it out to keep the stored one")
	}
	if in.Mode == ModeLDAP && (in.URL == "" || in.BindDN == "" || in.BaseDN == "" || in.CAPEM == "") {
		return kernel.Errf(kernel.CodeValidation, "url, bind_dn, base_dn and ca_pem are required in ldap mode")
	}
	if in.URL != "" {
		u, err := url.Parse(in.URL)
		if err != nil || u.Scheme != "ldaps" || u.Host == "" {
			return kernel.Errf(kernel.CodeValidation, "url must be an ldaps:// URL")
		}
	}
	if in.CAPEM != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(in.CAPEM)) {
		return kernel.Errf(kernel.CodeValidation, "ca_pem must hold at least one PEM certificate")
	}
	return nil
}

// viewOf is the API view of a stored source.
func viewOf(r SourceRecord) SourceView {
	return SourceView{Mode: r.Mode, URL: r.URL, BindDN: r.BindDN, BaseDN: r.BaseDN, CAPEM: r.CAPEM,
		PasswordSet: len(r.PasswordCiphertext) > 0, UpdatedAt: r.UpdatedAt}
}

// passwordChange names what a PUT did to the password: "set" when replaced, "unchanged" when kept.
func passwordChange(in SourceInput, before *SourceRecord) string {
	switch {
	case in.BindPassword != nil:
		return "set"
	case before != nil && len(before.PasswordCiphertext) > 0:
		return "unchanged"
	}
	return ""
}

// auditOf is the redacted view of a stored source. pw is the password state for it: "set", "unchanged" or "".
func auditOf(r SourceRecord, pw string) *sourceAudit {
	if pw == "" && len(r.PasswordCiphertext) > 0 {
		pw = "set"
	}
	return &sourceAudit{Mode: r.Mode, URL: r.URL, BindDN: r.BindDN, BaseDN: r.BaseDN, CAPEM: r.CAPEM,
		BindPassword: pw, UpdatedAt: r.UpdatedAt}
}
