// Package domain holds the Project Identity and Lifecycle bounded context:
// the Project aggregate, its immutable provenance (Origin) and its invariants.
package domain

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
)

const AggregateType = "project"

// Event types (published as plm.project.<type>.v1).
const (
	EvCreated                  = "created"
	EvDetailsUpdated           = "details_updated"
	EvStatusChanged            = "status_changed"
	EvResponsibilityChanged    = "responsibility_changed"
	EvPrimaryDepartmentChanged = "primary_department_changed"
	EvOwnerChanged             = "owner_changed"
	EvClassificationChanged    = "classification_changed"
	EvGovernanceFrozen         = "governance_frozen"
	EvGovernanceUnfrozen       = "governance_unfrozen"
)

// Classification is the data/security classification of a project.
type Classification string

var classificationKeyRE = regexp.MustCompile(`^[A-Z][A-Z_]{1,30}$`)

// ParseClassification checks the shape of a classification key. Which keys exist is
// the classification catalog's decision (application layer, GOV-3).
func ParseClassification(s string) (Classification, error) {
	c := strings.ToUpper(s)
	if !classificationKeyRE.MatchString(c) {
		return "", kernel.Errf(kernel.CodeValidation, "classification must be a key like INTERNAL")
	}
	return Classification(c), nil
}

// Responsibility roles held directly on the project record.
type Responsibility string

const (
	RespSponsor  Responsibility = "sponsor"
	RespManager  Responsibility = "manager"
	RespTechLead Responsibility = "technical_lead"
)

var codePattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}-[0-9]{4}-[0-9]{4,}$`)

// ValidCode reports whether a project code has the format PREFIX-YYYY-NNNN.
func ValidCode(c string) bool { return codePattern.MatchString(c) }

// Origin is the immutable provenance captured at initiation (spec §5.4).
// It is never updated after creation, even when people or departments change.
type Origin struct {
	InitiatorID           kernel.ExternalRef `json:"initiator_id"`
	InitiatorOrgID        kernel.ExternalRef `json:"initiator_org_id"`
	InitiatorDeptID       kernel.ExternalRef `json:"initiator_department_id"`
	SponsorID             kernel.ExternalRef `json:"sponsor_id"`
	OriginalOwnerOrgID    kernel.ExternalRef `json:"original_owner_org_id"`
	OriginalPrimaryDept   kernel.ExternalRef `json:"original_primary_department_id"`
	OriginalManagerID     kernel.ExternalRef `json:"original_manager_id,omitempty"`
	ProposalRef           string             `json:"proposal_ref,omitempty"`
	Objective             string             `json:"objective"`
	Justification         string             `json:"justification"`
	InitialClassification Classification     `json:"initial_classification"`
	OriginalBudgetMinor   *int64             `json:"original_budget_minor,omitempty"` // minor units (cents)
	BudgetCurrency        string             `json:"budget_currency,omitempty"`
	SourceSystem          string             `json:"source_system,omitempty"`
	SourceRequestID       string             `json:"source_request_id,omitempty"`
	InitiatedAt           time.Time          `json:"initiated_at"`
	ApprovedAt            *time.Time         `json:"approved_at,omitempty"`
	ApprovalRef           string             `json:"approval_ref,omitempty"`
}

// State is the full persisted state of a project (also the history snapshot).
type State struct {
	ID               kernel.ID          `json:"id"`
	Code             string             `json:"code"`
	Name             string             `json:"name"`
	Description      string             `json:"description"`
	Objective        string             `json:"objective"`
	Type             string             `json:"type"`
	Classification   Classification     `json:"classification"`
	Status           Status             `json:"status"`
	OwnerOrgID       kernel.ExternalRef `json:"owner_organization_id"`
	PrimaryDeptID    kernel.ExternalRef `json:"primary_department_id"`
	SponsorID        kernel.ExternalRef `json:"sponsor_id"`
	ManagerID        kernel.ExternalRef `json:"manager_id,omitempty"`
	TechLeadID       kernel.ExternalRef `json:"technical_lead_id,omitempty"`
	GovernanceFrozen bool               `json:"governance_frozen"`
	FreezeReason     string             `json:"freeze_reason,omitempty"`
	Origin           Origin             `json:"origin"`
	Version          int64              `json:"version"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
	ActivatedAt      *time.Time         `json:"activated_at,omitempty"`
	ClosedAt         *time.Time         `json:"closed_at,omitempty"`
}

// Project is the aggregate root. Mutations only happen through its methods,
// each of which validates invariants and records exactly one domain event.
type Project struct {
	s       State
	pending []kernel.Event
}

// Rehydrate rebuilds an aggregate from persisted state (no events).
func Rehydrate(s State) *Project { return &Project{s: s} }

func (p *Project) State() State                  { return p.s }
func (p *Project) ID() kernel.ID                 { return p.s.ID }
func (p *Project) Status() Status                { return p.s.Status }
func (p *Project) Version() int64                { return p.s.Version }
func (p *Project) PendingEvents() []kernel.Event { return p.pending }
func (p *Project) ClearEvents()                  { p.pending = nil }

// InitiateInput are the facts supplied when a project is initiated.
type InitiateInput struct {
	Code                string
	Name, Description   string
	Objective           string
	Justification       string
	Type                string
	Classification      string
	OwnerOrgID          kernel.ExternalRef
	PrimaryDeptID       kernel.ExternalRef
	SponsorID           kernel.ExternalRef
	ManagerID           kernel.ExternalRef
	TechLeadID          kernel.ExternalRef
	ProposalRef         string
	OriginalBudgetMinor *int64
	BudgetCurrency      string
	SourceSystem        string
	SourceRequestID     string
}

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Initiate creates a project in DRAFT and freezes its provenance.
// deptOrg is the organization that owns the primary department (resolved from Talaan).
func Initiate(in InitiateInput, deptOrg kernel.ExternalRef, m kernel.Meta) (*Project, error) {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case !ValidCode(in.Code):
		return nil, kernel.Errf(kernel.CodeValidation, "project code %q must match PREFIX-YYYY-NNNN", in.Code)
	case in.Name == "" || len(in.Name) > 200:
		return nil, kernel.Errf(kernel.CodeValidation, "name is required (max 200 characters)")
	case strings.TrimSpace(in.Objective) == "":
		return nil, kernel.Errf(kernel.CodeValidation, "objective is required")
	case strings.TrimSpace(in.Justification) == "":
		return nil, kernel.Errf(kernel.CodeValidation, "business justification is required")
	case in.OwnerOrgID == "" || in.PrimaryDeptID == "" || in.SponsorID == "":
		return nil, kernel.Errf(kernel.CodeValidation, "owner organization, primary department and sponsor are required")
	case deptOrg != in.OwnerOrgID:
		// spec §5.2: exceptions must be explicit and approved, which initiation cannot provide.
		return nil, kernel.Errf(kernel.CodeValidation, "primary department must belong to the owning organization")
	case !m.Actor.Valid() || m.Actor.UserID == "":
		return nil, kernel.Errf(kernel.CodeValidation, "a human initiator is required")
	case in.OriginalBudgetMinor != nil && (*in.OriginalBudgetMinor < 0 || !currencyPattern.MatchString(in.BudgetCurrency)):
		return nil, kernel.Errf(kernel.CodeValidation, "budget must be non-negative with an ISO 4217 currency")
	}
	cls, err := ParseClassification(in.Classification)
	if err != nil {
		return nil, err
	}
	if in.Type == "" {
		in.Type = "GENERAL"
	}
	id := kernel.NewID()
	p := &Project{s: State{
		ID: id, Code: in.Code, Name: in.Name, Description: in.Description, Objective: in.Objective,
		Type: strings.ToUpper(in.Type), Classification: cls, Status: Draft,
		OwnerOrgID: in.OwnerOrgID, PrimaryDeptID: in.PrimaryDeptID, SponsorID: in.SponsorID,
		ManagerID: in.ManagerID, TechLeadID: in.TechLeadID, Version: 1, CreatedAt: m.Now, UpdatedAt: m.Now,
		Origin: Origin{
			InitiatorID: m.Actor.UserID, InitiatorOrgID: m.Actor.OrgID, InitiatorDeptID: m.Actor.DepartmentID,
			SponsorID: in.SponsorID, OriginalOwnerOrgID: in.OwnerOrgID, OriginalPrimaryDept: in.PrimaryDeptID,
			OriginalManagerID: in.ManagerID, ProposalRef: in.ProposalRef, Objective: in.Objective,
			Justification: in.Justification, InitialClassification: cls,
			OriginalBudgetMinor: in.OriginalBudgetMinor, BudgetCurrency: in.BudgetCurrency,
			SourceSystem: in.SourceSystem, SourceRequestID: in.SourceRequestID, InitiatedAt: m.Now,
		},
	}}
	p.record(m, EvCreated, map[string]any{"after": p.s})
	return p, nil
}

func (p *Project) record(m kernel.Meta, typ string, payload any) {
	p.pending = append(p.pending, m.NewEvent(AggregateType, p.s.ID, p.s.ID, typ, payload))
}

func (p *Project) touch(m kernel.Meta) {
	p.s.Version++
	p.s.UpdatedAt = m.Now
}

func (p *Project) guardMutable(sensitive bool) error {
	if p.s.Status.Terminal() {
		return kernel.Errf(kernel.CodeInvalidTransition, "project is %s; it can no longer be changed", p.s.Status)
	}
	if sensitive && p.s.GovernanceFrozen {
		return kernel.Errf(kernel.CodeGovernanceFrozen, "project is under a governance freeze: %s", p.s.FreezeReason)
	}
	return nil
}

// DetailsInput carries editable descriptive fields; nil means unchanged.
type DetailsInput struct {
	Name, Description, Objective, Type *string
}

// UpdateDetails changes descriptive (non-governed) fields only.
func (p *Project) UpdateDetails(in DetailsInput, m kernel.Meta) error {
	if !p.s.Status.Editable() {
		return kernel.Errf(kernel.CodeInvalidTransition, "details cannot be edited while %s", p.s.Status)
	}
	before := map[string]any{}
	after := map[string]any{}
	set := func(field string, dst *string, v *string) {
		if v != nil && *v != *dst {
			before[field], after[field] = *dst, *v
			*dst = *v
		}
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 200 {
			return kernel.Errf(kernel.CodeValidation, "name is required (max 200 characters)")
		}
		in.Name = &n
	}
	if in.Objective != nil && strings.TrimSpace(*in.Objective) == "" {
		return kernel.Errf(kernel.CodeValidation, "objective cannot be empty")
	}
	set("name", &p.s.Name, in.Name)
	set("description", &p.s.Description, in.Description)
	set("objective", &p.s.Objective, in.Objective)
	if in.Type != nil {
		t := strings.ToUpper(*in.Type)
		set("type", &p.s.Type, &t)
	}
	if len(after) == 0 {
		return nil // idempotent no-op: nothing recorded
	}
	p.touch(m)
	p.record(m, EvDetailsUpdated, map[string]any{"before": before, "after": after})
	return nil
}

// Apply performs a lifecycle action, enforcing the state machine.
func (p *Project) Apply(a Action, m kernel.Meta) error {
	t, ok := transitions[a]
	if !ok {
		return kernel.Errf(kernel.CodeValidation, "unknown action %q", a)
	}
	if a == ActMarkSplit || a == ActMarkMerged {
		return kernel.Errf(kernel.CodeInvalidTransition, "%s is only performed by the lineage workflow", a)
	}
	return p.transition(a, t, m)
}

// MarkLineage is called by the lineage context when a split or merge is executed.
func (p *Project) MarkLineage(a Action, m kernel.Meta) error {
	if a != ActMarkSplit && a != ActMarkMerged {
		return kernel.Errf(kernel.CodeValidation, "not a lineage action: %s", a)
	}
	return p.transition(a, transitions[a], m)
}

func (p *Project) transition(a Action, t transition, m kernel.Meta) error {
	if !slices.Contains(t.from, p.s.Status) {
		return kernel.Errf(kernel.CodeInvalidTransition, "cannot %s a project that is %s (allowed: %v)", a, p.s.Status, AllowedActions(p.s.Status))
	}
	// A dispute freeze blocks sensitive changes; safe moves (hold, suspend) stay possible.
	if p.s.GovernanceFrozen && a != ActHold && a != ActSuspend {
		return kernel.Errf(kernel.CodeGovernanceFrozen, "project is under a governance freeze: %s", p.s.FreezeReason)
	}
	if t.requiresApproval && strings.TrimSpace(m.ApprovalRef) == "" {
		return kernel.Errf(kernel.CodeApprovalRequired, "%s requires an approval reference", a)
	}
	if t.requiresReason && strings.TrimSpace(m.Reason) == "" {
		return kernel.Errf(kernel.CodeValidation, "%s requires a reason", a)
	}
	from := p.s.Status
	p.s.Status = t.to
	switch t.to {
	case Approved:
		at := m.Now
		if p.s.Origin.ApprovedAt == nil { // provenance keeps the first approval only
			p.s.Origin.ApprovedAt, p.s.Origin.ApprovalRef = &at, m.ApprovalRef
		}
	case Active:
		if p.s.ActivatedAt == nil {
			at := m.Now
			p.s.ActivatedAt = &at
		}
		p.s.ClosedAt = nil
	case Closed:
		at := m.Now
		p.s.ClosedAt = &at
	}
	p.touch(m)
	p.record(m, EvStatusChanged, map[string]any{"action": a, "before": from, "after": t.to})
	return nil
}

// ChangeResponsibility hands a direct responsibility (sponsor, manager, technical
// lead) to another person. The original holder stays in Origin and in history.
func (p *Project) ChangeResponsibility(r Responsibility, to kernel.ExternalRef, m kernel.Meta) error {
	if err := p.guardMutable(true); err != nil {
		return err
	}
	var dst *kernel.ExternalRef
	switch r {
	case RespSponsor:
		dst = &p.s.SponsorID
		if to == "" {
			return kernel.Errf(kernel.CodeValidation, "a project always has a sponsor")
		}
	case RespManager:
		dst = &p.s.ManagerID
	case RespTechLead:
		dst = &p.s.TechLeadID
	default:
		return kernel.Errf(kernel.CodeValidation, "unknown responsibility %q", r)
	}
	if strings.TrimSpace(m.Reason) == "" {
		return kernel.Errf(kernel.CodeValidation, "a reason is required")
	}
	if *dst == to {
		return nil
	}
	before := *dst
	*dst = to
	p.touch(m)
	p.record(m, EvResponsibilityChanged, map[string]any{"responsibility": r, "before": before, "after": to})
	return nil
}

// ChangePrimaryDepartment moves the primary department within the owning
// organization. It needs an approval (current owner and receiving department).
func (p *Project) ChangePrimaryDepartment(dept, deptOrg kernel.ExternalRef, m kernel.Meta) error {
	if err := p.guardMutable(true); err != nil {
		return err
	}
	switch {
	case dept == "":
		return kernel.Errf(kernel.CodeValidation, "department is required")
	case deptOrg != p.s.OwnerOrgID:
		return kernel.Errf(kernel.CodeValidation, "primary department must belong to the owning organization; use a project transfer to change owner")
	case strings.TrimSpace(m.ApprovalRef) == "":
		return kernel.Errf(kernel.CodeApprovalRequired, "changing the primary department requires an approval reference")
	case dept == p.s.PrimaryDeptID:
		return nil
	}
	before := p.s.PrimaryDeptID
	p.s.PrimaryDeptID = dept
	p.touch(m)
	p.record(m, EvPrimaryDepartmentChanged, map[string]any{"before": before, "after": dept})
	return nil
}

// TransferOwnership is executed only by the Project Transfer workflow after all
// required approvals; transferRequestID links the change to its PTR.
func (p *Project) TransferOwnership(org, dept, deptOrg kernel.ExternalRef, transferRequestID kernel.ID, m kernel.Meta) error {
	if err := p.guardMutable(true); err != nil {
		return err
	}
	switch {
	case org == "" || dept == "":
		return kernel.Errf(kernel.CodeValidation, "receiving organization and department are required")
	case deptOrg != org:
		return kernel.Errf(kernel.CodeValidation, "primary department must belong to the receiving organization")
	case strings.TrimSpace(m.ApprovalRef) == "":
		return kernel.Errf(kernel.CodeApprovalRequired, "ownership transfer requires approval")
	case org == p.s.OwnerOrgID:
		return kernel.Errf(kernel.CodeConflict, "project is already owned by that organization")
	}
	before := map[string]any{"owner_organization_id": p.s.OwnerOrgID, "primary_department_id": p.s.PrimaryDeptID}
	p.s.OwnerOrgID, p.s.PrimaryDeptID = org, dept
	p.touch(m)
	p.record(m, EvOwnerChanged, map[string]any{"before": before,
		"after": map[string]any{"owner_organization_id": org, "primary_department_id": dept}, "transfer_request_id": transferRequestID})
	return nil
}

// Reclassify changes classification; it needs security/data-governance approval.
func (p *Project) Reclassify(c string, m kernel.Meta) error {
	if err := p.guardMutable(true); err != nil {
		return err
	}
	cls, err := ParseClassification(c)
	if err != nil {
		return err
	}
	if strings.TrimSpace(m.ApprovalRef) == "" {
		return kernel.Errf(kernel.CodeApprovalRequired, "classification changes require security/data governance approval")
	}
	if cls == p.s.Classification {
		return nil
	}
	before := p.s.Classification
	p.s.Classification = cls
	p.touch(m)
	p.record(m, EvClassificationChanged, map[string]any{"before": before, "after": cls})
	return nil
}

// Freeze places the project under a governance freeze (e.g. a dispute).
func (p *Project) Freeze(m kernel.Meta) error {
	if !p.s.Status.CanFreeze() {
		return kernel.Errf(kernel.CodeInvalidTransition, "project is %s", p.s.Status)
	}
	if strings.TrimSpace(m.Reason) == "" {
		return kernel.Errf(kernel.CodeValidation, "a freeze needs a reason")
	}
	if p.s.GovernanceFrozen {
		return nil
	}
	p.s.GovernanceFrozen, p.s.FreezeReason = true, m.Reason
	p.touch(m)
	p.record(m, EvGovernanceFrozen, map[string]any{"reason": m.Reason})
	return nil
}

// Unfreeze lifts a governance freeze; it needs an approval reference.
func (p *Project) Unfreeze(m kernel.Meta) error {
	if !p.s.GovernanceFrozen {
		return nil
	}
	if strings.TrimSpace(m.ApprovalRef) == "" {
		return kernel.Errf(kernel.CodeApprovalRequired, "lifting a governance freeze requires approval")
	}
	p.s.GovernanceFrozen, p.s.FreezeReason = false, ""
	p.touch(m)
	p.record(m, EvGovernanceUnfrozen, map[string]any{})
	return nil
}
