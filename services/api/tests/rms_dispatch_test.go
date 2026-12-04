package tests

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aice09/plm-platform/services/api/internal/kernel"
	rmsapp "github.com/aice09/plm-platform/services/api/internal/rms/application"
	rmsdomain "github.com/aice09/plm-platform/services/api/internal/rms/domain"
)

// saveFailsOnce fails the first Save of one request with a database-style error,
// which rolls back that request's transaction only.
type saveFailsOnce struct {
	rmsapp.Repository
	id     kernel.ID
	failed bool
}

func (r *saveFailsOnce) Save(ctx context.Context, req *rmsdomain.Request, v int64) error {
	if req.ID == r.id && !r.failed {
		r.failed = true
		return errors.New("injected database failure")
	}
	return r.Repository.Save(ctx, req, v)
}

// failingResources fails the RMS read for one project, as an unreachable RMS would.
type failingResources struct {
	rmsapp.Port
	project kernel.ID
}

func (p failingResources) Resources(ctx context.Context, pid kernel.ID) ([]rmsdomain.Resource, error) {
	if pid == p.project {
		return nil, kernel.Errf(kernel.CodeDependency, "RMS timed out for this project")
	}
	return p.Port.Resources(ctx, pid)
}

// One request whose save fails must not stall the others in the same batch, and
// the failure is reported, not hidden.
func TestOneFailingRequestDoesNotStallDispatch(t *testing.T) {
	e, m := setupRMS(t)
	id := activeProject(t, e)
	grant(t, m, id, 10)
	carol := e.token("carol", nil)

	a := mustID(t, e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 202).body["id"].(string))
	b := mustID(t, e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 202).body["id"].(string))
	c := mustID(t, e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 202).body["id"].(string))

	svc := e.app.RMS
	svc.Repo = &saveFailsOnce{Repository: svc.Repo, id: a}
	n, err := svc.Dispatch(context.Background(), 10)
	if err == nil {
		t.Fatal("the injected failure must be reported")
	}
	if n != 2 {
		t.Fatalf("the other two requests must advance, got %d", n)
	}
	if st := status(t, e, carol, id, a.String()); st["status"] != "PENDING" {
		t.Fatalf("the failed request must roll back unchanged: %v", st)
	}
	if st := status(t, e, carol, id, b.String()); st["status"] != "RUNNING" {
		t.Fatalf("second request must progress: %v", st)
	}
	if st := status(t, e, carol, id, c.String()); st["status"] != "RUNNING" {
		t.Fatalf("third request must progress: %v", st)
	}

	// the failed request is retried on the next pass and nothing is submitted twice
	if _, err := svc.Dispatch(context.Background(), 10); err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if st := status(t, e, carol, id, a.String()); st["status"] != "RUNNING" {
		t.Fatalf("the failed request must progress on retry: %v", st)
	}
	if m.Operations() != 3 {
		t.Fatalf("want one RMS operation per request, got %d", m.Operations())
	}
}

// RMS reports a resource that another project already owns: the projection stays
// with its owner, and the conflict is recorded as drift.
func TestProjectionIsNeverMovedToAnotherProject(t *testing.T) {
	e, m := setupRMS(t)
	owner := activeProject(t, e)
	other := newProject(e, e.token("alice", nil))
	grant(t, m, owner, 10)
	carol := e.token("carol", nil)

	reqID := e.must(e.do(carol, "POST", requestPath(owner), gpuRequest()), 202).body["id"].(string)
	dispatch(t, e)
	dispatch(t, e)
	e.clock.Advance(rmsdomain.PollInterval)
	dispatch(t, e)
	rmsID := e.must(e.do(carol, "GET", "/v1/projects/"+owner+"/resources", nil), 200).body["items"].([]any)[0].(map[string]any)["rms_resource_id"].(string)
	_ = reqID

	ctx := context.Background()
	conflicts, err := e.app.RMS.Repo.UpsertResources(ctx, []rmsdomain.Resource{{RMSResourceID: rmsID,
		ProjectID: mustID(t, other), ResourceType: "gpu_node", Quantity: 1, Status: "ALLOCATED", SyncedAt: e.clock.Now()}})
	if err != nil || len(conflicts) != 1 || conflicts[0].Kind != rmsdomain.DriftProjectConflict {
		t.Fatalf("want one project_conflict, got %v %v", conflicts, err)
	}
	if _, err := e.app.RMS.Repo.OpenDrift(ctx, conflicts, kernel.Meta{Actor: kernel.Actor{Service: "test"}, Now: e.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	if rs := e.must(e.do(carol, "GET", "/v1/projects/"+owner+"/resources", nil), 200).body["items"].([]any); len(rs) != 1 {
		t.Fatalf("owner must keep its projection: %v", rs)
	}
	if rs := e.must(e.do(carol, "GET", "/v1/projects/"+other+"/resources", nil), 200).body["items"].([]any); len(rs) != 0 {
		t.Fatalf("the other project must not gain the projection: %v", rs)
	}
	if n := count(t, e, `SELECT count(*) FROM rms_drift WHERE kind='project_conflict' AND project_id=$1 AND resolved_at IS NULL`, other); n != 1 {
		t.Fatalf("conflict must be recorded as open drift, got %d", n)
	}
}

// An RMS error for one project must not abort the reconcile pass: the other
// project is still checked, and the failing project keeps its open findings.
func TestReconcileContinuesPastAFailingProject(t *testing.T) {
	e, m := setupRMS(t)
	ctx := context.Background()
	a := activeProject(t, e)
	b := activeProject(t, e)
	grant(t, m, a, 10)
	grant(t, m, b, 10)
	carol := e.token("carol", nil)
	for _, p := range []string{a, b} {
		e.must(e.do(carol, "POST", requestPath(p), gpuRequest()), 202)
	}
	for i := 0; i < 3; i++ {
		dispatch(t, e)
		e.clock.Advance(rmsdomain.PollInterval)
	}
	rmsA := e.must(e.do(carol, "GET", "/v1/projects/"+a+"/resources", nil), 200).body["items"].([]any)[0].(map[string]any)["rms_resource_id"].(string)

	// a missing resource in A is recorded by a clean pass
	m.RemoveResource(rmsA)
	if r, err := e.app.RMS.Reconcile(ctx); err != nil || r.Drift != 1 {
		t.Fatalf("clean pass: %+v %v", r, err)
	}
	if open := count(t, e, `SELECT count(*) FROM rms_drift WHERE resolved_at IS NULL AND project_id=$1`, a); open != 1 {
		t.Fatalf("setup: want one open finding for A, got %d", open)
	}

	// B changes in RMS while A's RMS read fails
	var rmsB string
	for _, it := range e.must(e.do(carol, "GET", "/v1/projects/"+b+"/resources", nil), 200).body["items"].([]any) {
		rmsB = it.(map[string]any)["rms_resource_id"].(string)
	}
	m.SetResourceStatus(rmsB, "SUSPENDED")
	svc := e.app.RMS
	svc.Port = failingResources{Port: m, project: mustID(t, a)}
	res, err := svc.Reconcile(ctx)
	if err == nil {
		t.Fatal("the failing project must be reported")
	}
	if res.Drift != 1 {
		t.Fatalf("the healthy project must still be reconciled, got %+v", res)
	}
	if open := count(t, e, `SELECT count(*) FROM rms_drift WHERE resolved_at IS NULL AND project_id=$1`, a); open != 1 {
		t.Fatalf("a failed project must keep its open findings, got %d", open)
	}
	if n := count(t, e, `SELECT count(*) FROM rms_resources WHERE project_id=$1 AND status='SUSPENDED'`, b); n != 1 {
		t.Fatalf("B's projection must take the RMS state")
	}
}

// Operations that stay RUNNING are visible: the stale measure counts those
// accepted more than 24 hours ago.
func TestStaleRunningOperationsAreMeasured(t *testing.T) {
	e, m := setupRMS(t)
	id := activeProject(t, e)
	grant(t, m, id, 10)
	carol := e.token("carol", nil)
	e.must(e.do(carol, "POST", requestPath(id), gpuRequest()), 202)
	dispatch(t, e) // accepted by RMS; stays RUNNING because the mock is never driven further

	ctx := context.Background()
	if n, err := e.app.RMS.MeasureStale(ctx); err != nil || n != 0 {
		t.Fatalf("fresh operation is not stale: %d %v", n, err)
	}
	e.clock.Advance(rmsdomain.StaleRunningAfter + time.Hour)
	if n, err := e.app.RMS.MeasureStale(ctx); err != nil || n != 1 {
		t.Fatalf("want one stale operation, got %d %v", n, err)
	}
}

// A project_conflict opened by a poll must survive a reconcile of the claiming
// project: only an explicit resolution closes it.
func TestConflictStaysOpenAcrossReconcile(t *testing.T) {
	e, m := setupRMS(t)
	ctx := context.Background()
	owner := activeProject(t, e)
	other := activeProject(t, e)
	grant(t, m, owner, 10)
	grant(t, m, other, 10)
	carol := e.token("carol", nil)
	for _, p := range []string{owner, other} {
		e.must(e.do(carol, "POST", requestPath(p), gpuRequest()), 202)
	}
	for i := 0; i < 3; i++ {
		dispatch(t, e)
		e.clock.Advance(rmsdomain.PollInterval)
	}
	rmsID := e.must(e.do(carol, "GET", "/v1/projects/"+owner+"/resources", nil), 200).body["items"].([]any)[0].(map[string]any)["rms_resource_id"].(string)

	// other's poll reports the owner's resource: recorded as a conflict
	conflicts, err := e.app.RMS.Repo.UpsertResources(ctx, []rmsdomain.Resource{{RMSResourceID: rmsID,
		ProjectID: mustID(t, other), ResourceType: "gpu_node", Quantity: 1, Status: "ALLOCATED", SyncedAt: e.clock.Now()}})
	if err != nil || len(conflicts) != 1 {
		t.Fatalf("want one conflict, got %v %v", conflicts, err)
	}
	if _, err := e.app.RMS.Repo.OpenDrift(ctx, conflicts, kernel.Meta{Actor: kernel.Actor{Service: "test"}, Now: e.clock.Now()}); err != nil {
		t.Fatal(err)
	}

	// reconcile runs for other (it has its own projection) and must not close the conflict
	if _, err := e.app.RMS.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if n := count(t, e, `SELECT count(*) FROM rms_drift WHERE kind='project_conflict' AND project_id=$1 AND resolved_at IS NULL`, other); n != 1 {
		t.Fatalf("conflict must stay open after reconcile, got %d open", n)
	}
}

// RMS-3: a project_conflict is closed by a platform administrator with a reason, the closing is journalled with that
// reason, and the same conflict cannot be closed twice. Without RMS the route answers 503.
func TestAdministratorResolvesProjectConflict(t *testing.T) {
	e, m := setupRMS(t)
	owner := activeProject(t, e)
	other := newProject(e, e.token("alice", nil))
	grant(t, m, owner, 10)
	carol := e.token("carol", nil) // manager of other: it may read the project, but may not resolve conflicts
	e.must(e.do(carol, "POST", requestPath(owner), gpuRequest()), 202)
	dispatch(t, e)
	dispatch(t, e)
	e.clock.Advance(rmsdomain.PollInterval)
	dispatch(t, e)
	rmsID := e.must(e.do(carol, "GET", "/v1/projects/"+owner+"/resources", nil), 200).body["items"].([]any)[0].(map[string]any)["rms_resource_id"].(string)

	ctx := context.Background()
	conflicts, err := e.app.RMS.Repo.UpsertResources(ctx, []rmsdomain.Resource{{RMSResourceID: rmsID,
		ProjectID: mustID(t, other), ResourceType: "gpu_node", Quantity: 1, Status: "ALLOCATED", SyncedAt: e.clock.Now()}})
	if err != nil || len(conflicts) != 1 {
		t.Fatalf("want one project_conflict, got %v %v", conflicts, err)
	}
	if _, err := e.app.RMS.Repo.OpenDrift(ctx, conflicts, kernel.Meta{Actor: kernel.Actor{Service: "test"}, Now: e.clock.Now()}); err != nil {
		t.Fatal(err)
	}

	path := "/v1/projects/" + other + "/resource-conflicts/" + rmsID + "/resolve"
	body := map[string]any{"reason": "owner confirmed the allocation"}
	admin := e.token("bob", []string{"plm-admin"})
	e.must(e.do(carol, "POST", path, body), 403)
	e.must(e.do(admin, "POST", path, map[string]any{"reason": " "}), 422)
	e.must(e.do(admin, "POST", path, body), 200)
	if n := count(t, e, `SELECT count(*) FROM rms_drift WHERE kind='project_conflict' AND project_id=$1 AND resolved_at IS NULL`, other); n != 0 {
		t.Fatalf("the resolved conflict must be closed, got %d open", n)
	}
	if n := count(t, e, `SELECT count(*) FROM project_events WHERE project_id=$1 AND type='resource_drift_resolved' AND reason=$2`,
		other, body["reason"]); n != 1 {
		t.Fatalf("the resolution must be journalled once with its reason, got %d", n)
	}
	e.must(e.do(admin, "POST", path, body), 404)

	// Without RMS the route fails closed, as the other resource routes do.
	e2 := setup(t)
	e2.must(e2.do(e2.token("bob", []string{"plm-admin"}), "POST", path, body), 503)
}
