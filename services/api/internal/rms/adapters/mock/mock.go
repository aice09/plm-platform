// Package mock is an in-memory RMS port for tests and local runs (ADR-0010). It
// keeps the port's contract: submissions are idempotent by request id, quota
// and capacity are checked, and operations progress PENDING, RUNNING, then a
// final state. Tests inject failures and drift through its methods. The state
// lives in one process, so the mock is only meaningful when the API and the
// worker share it (tests); the server refuses it unless PLM_ALLOW_MOCKS=true.
package mock

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	"github.com/aice09/plm-platform/services/api/internal/rms/application"
	"github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

type quotaKey struct {
	project      kernel.ID
	resourceType string
}

type operation struct {
	id        string
	requestID string
	project   kernel.ID
	resType   string
	quantity  int64
	region    string
	state     domain.Status
	reason    string
	resource  *domain.Resource
}

// Port is the in-memory RMS. It is safe for concurrent use.
type Port struct {
	mu        sync.Mutex
	capacity  map[string]int64
	quotas    map[quotaKey]int64
	ops       map[string]*operation
	byRequest map[string]string
	resources map[string]domain.Resource

	submitCalls         int
	failSubmits         int
	loseSubmitResponses int
	failOperations      bool
}

var _ application.Port = (*Port)(nil)

func New() *Port {
	return &Port{capacity: map[string]int64{}, quotas: map[quotaKey]int64{}, ops: map[string]*operation{},
		byRequest: map[string]string{}, resources: map[string]domain.Resource{}}
}

// SetCapacity publishes the units RMS can allocate for a resource type.
func (p *Port) SetCapacity(resourceType string, units int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.capacity[resourceType] = units
}

// SetQuota grants a project a number of units of a resource type.
func (p *Port) SetQuota(project kernel.ID, resourceType string, units int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.quotas[quotaKey{project, resourceType}] = units
}

// FailNextSubmits makes the next n submissions fail transiently before RMS accepts them.
func (p *Port) FailNextSubmits(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failSubmits = n
}

// LoseNextSubmitResponses makes the next n submissions be accepted but answered
// with a transient error, as when the response is lost on the way back.
func (p *Port) LoseNextSubmitResponses(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loseSubmitResponses = n
}

// FailOperations makes operations that finish from now on end FAILED.
func (p *Port) FailOperations(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failOperations = on
}

// SubmitCalls counts every Submit call, including retries.
func (p *Port) SubmitCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.submitCalls
}

// Operations counts the distinct operations RMS has accepted.
func (p *Port) Operations() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.ops)
}

// SetResourceStatus changes a resource out of band, as an operator might in RMS.
func (p *Port) SetResourceStatus(rmsResourceID, status string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, ok := p.resources[rmsResourceID]
	if ok {
		r.Status = status
		p.resources[rmsResourceID] = r
	}
	return ok
}

// RemoveResource deletes a resource from RMS, as if it were released out of band.
func (p *Port) RemoveResource(rmsResourceID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.resources, rmsResourceID)
}

// AddResource makes RMS report a resource PLM has no projection for.
func (p *Port) AddResource(r domain.Resource) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.resources[r.RMSResourceID] = r
}

// used sums the units of operations that still hold capacity (not FAILED).
func (p *Port) used(match func(*operation) bool) int64 {
	var sum int64
	for _, o := range p.ops {
		if o.state != domain.Failed && match(o) {
			sum += o.quantity
		}
	}
	return sum
}

func (p *Port) decide(r domain.Request) domain.Decision {
	capacity, ok := p.capacity[r.ResourceType]
	if !ok {
		return domain.Decision{Reason: fmt.Sprintf("no capacity is published for %s", r.ResourceType)}
	}
	if left := capacity - p.used(func(o *operation) bool { return o.resType == r.ResourceType }); r.Quantity > left {
		return domain.Decision{Reason: fmt.Sprintf("capacity for %s is short: %d units left", r.ResourceType, left)}
	}
	quota, ok := p.quotas[quotaKey{r.ProjectID, r.ResourceType}]
	if !ok {
		return domain.Decision{Reason: fmt.Sprintf("no %s quota is granted to this project", r.ResourceType)}
	}
	if left := quota - p.used(func(o *operation) bool { return o.project == r.ProjectID && o.resType == r.ResourceType }); r.Quantity > left {
		return domain.Decision{Reason: fmt.Sprintf("project quota for %s is exceeded: %d units left", r.ResourceType, left)}
	}
	return domain.Decision{Allowed: true}
}

func (p *Port) Check(_ context.Context, r domain.Request) (domain.Decision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.decide(r), nil
}

func (p *Port) Submit(_ context.Context, r domain.Request) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.submitCalls++
	if p.failSubmits > 0 {
		p.failSubmits--
		return "", kernel.Errf(kernel.CodeDependency, "RMS is unavailable")
	}
	key := r.ID.String()
	if id, ok := p.byRequest[key]; ok { // same idempotency key: the same operation
		return id, nil
	}
	if d := p.decide(r); !d.Allowed {
		return "", kernel.Errf(kernel.CodeValidation, "%s", d.Reason)
	}
	o := &operation{id: "op-" + kernel.NewID().String(), requestID: key, project: r.ProjectID, resType: r.ResourceType,
		quantity: r.Quantity, region: r.Region, state: domain.Pending}
	p.ops[o.id] = o
	p.byRequest[key] = o.id
	if p.loseSubmitResponses > 0 {
		p.loseSubmitResponses--
		return "", kernel.Errf(kernel.CodeDependency, "RMS accepted the request but the response was lost")
	}
	return o.id, nil
}

// Operation advances the operation one step: PENDING becomes RUNNING, and the
// next poll finishes it (SUCCEEDED with one allocated resource, or FAILED).
func (p *Port) Operation(_ context.Context, id string) (domain.Operation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	o, ok := p.ops[id]
	if !ok {
		return domain.Operation{}, kernel.Errf(kernel.CodeNotFound, "operation %s not found", id)
	}
	switch o.state {
	case domain.Pending:
		o.state = domain.Running
	case domain.Running:
		if p.failOperations {
			o.state, o.reason = domain.Failed, "RMS could not place the resource (injected failure)"
		} else {
			o.state = domain.Succeeded
			o.resource = &domain.Resource{RMSResourceID: "rms-" + id, ProjectID: o.project, ResourceType: o.resType,
				Quantity: o.quantity, Region: o.region, Status: "ALLOCATED"}
			p.resources[o.resource.RMSResourceID] = *o.resource
		}
	}
	op := domain.Operation{ID: id, State: o.state, Reason: o.reason}
	if o.resource != nil && o.state == domain.Succeeded {
		op.Resources = []domain.Resource{*o.resource}
	}
	return op, nil
}

func (p *Port) Resources(_ context.Context, projectID kernel.ID) ([]domain.Resource, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []domain.Resource
	for _, r := range p.resources {
		if r.ProjectID == projectID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b domain.Resource) int {
		switch {
		case a.RMSResourceID < b.RMSResourceID:
			return -1
		case a.RMSResourceID > b.RMSResourceID:
			return 1
		}
		return 0
	})
	return out, nil
}
