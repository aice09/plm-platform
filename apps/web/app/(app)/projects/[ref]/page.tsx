import type { Metadata } from "next";
import { LifecycleActions } from "@/components/lifecycle-actions";
import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { explainUnavailable } from "@/lib/domain/availability";
import { getProject, listDepartments, listOrganizations } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { orEmpty, type ProjectView } from "@/lib/api/types";
import { formatDate, formatDateTime, orDash } from "@/lib/format";

export const metadata: Metadata = { title: "Project overview" };

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-1">
      <dt className="text-xs font-medium text-muted-foreground">{label}</dt>
      <dd className="break-words text-sm">{children}</dd>
    </div>
  );
}

export default async function ProjectOverviewPage({ params }: { params: Promise<{ ref: string }> }) {
  const { ref } = await params;
  const view = await load(() => getProject(ref));
  if (!view.ok) return <ErrorState error={view.error} />;
  const p: ProjectView = view.data;

  const [orgs, depts] = await Promise.all([
    load(listOrganizations),
    load(() => listDepartments(p.owner_organization_id)),
  ]);
  const orgName = (id: string) => (orgs.ok ? orgs.data.find((o) => o.id === id)?.name : undefined) ?? id;
  const deptName = (id: string) =>
    (depts.ok ? depts.data.find((d) => d.id === id)?.name : undefined) ?? id;
  const origin = p.origin;
  const unavailable = explainUnavailable(p);
  const canSeeLifecycle = orEmpty(p.permissions).includes("project.lifecycle");

  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <div className="grid gap-6 lg:col-span-2">
        <Card>
          <CardHeader>
            <CardTitle>Details</CardTitle>
            <CardDescription>Current state. Version {p.version}; last updated {formatDateTime(p.updated_at)}.</CardDescription>
          </CardHeader>
          <CardContent>
            <dl className="grid gap-4 sm:grid-cols-2">
              <Field label="Description">{orDash(p.description)}</Field>
              <Field label="Objective">{orDash(p.objective)}</Field>
              <Field label="Type">{orDash(p.type)}</Field>
              <Field label="Classification">{p.classification}</Field>
              <Field label="Created">{formatDateTime(p.created_at)}</Field>
              <Field label="Activated">{formatDateTime(p.activated_at)}</Field>
              <Field label="Closed">{formatDateTime(p.closed_at)}</Field>
              <Field label="Governance">{p.governance_frozen ? `Frozen: ${orDash(p.freeze_reason)}` : "Open"}</Field>
            </dl>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Ownership and responsibilities</CardTitle>
            <CardDescription>
              Names come from the directory when available. Other people are shown by directory ID.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <dl className="grid gap-4 sm:grid-cols-2">
              <Field label="Owner organization">{orgName(p.owner_organization_id)}</Field>
              <Field label="Primary department">{deptName(p.primary_department_id)}</Field>
              <Field label="Sponsor">{orDash(p.sponsor_id)}</Field>
              <Field label="Manager">{orDash(p.manager_id)}</Field>
              <Field label="Technical lead">{orDash(p.technical_lead_id)}</Field>
            </dl>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Origin</CardTitle>
            <CardDescription>
              Provenance captured when the project was initiated. It never changes, even when people or departments do.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <dl className="grid gap-4 sm:grid-cols-2">
              <Field label="Initiated by">{origin.initiator_id}</Field>
              <Field label="Initiated at">{formatDateTime(origin.initiated_at)}</Field>
              <Field label="Initiator organization">{orgName(origin.initiator_org_id)}</Field>
              <Field label="Initiator department">{deptName(origin.initiator_department_id)}</Field>
              <Field label="Original owner organization">{orgName(origin.original_owner_org_id)}</Field>
              <Field label="Original primary department">{deptName(origin.original_primary_department_id)}</Field>
              <Field label="Original manager">{orDash(origin.original_manager_id)}</Field>
              <Field label="Sponsor at initiation">{origin.sponsor_id}</Field>
              <Field label="Initial classification">{origin.initial_classification}</Field>
              <Field label="Approved">{origin.approved_at ? formatDate(origin.approved_at) : "Not yet"}</Field>
              <Field label="Proposal reference">{orDash(origin.proposal_ref)}</Field>
              <Field label="Approval reference">{orDash(origin.approval_ref)}</Field>
              <Field label="Original budget">
                {origin.original_budget_minor !== undefined
                  ? `${origin.original_budget_minor} minor units ${orDash(origin.budget_currency)}`
                  : "-"}
              </Field>
              <Field label="Source">
                {origin.source_system ? `${origin.source_system} ${orDash(origin.source_request_id)}` : "-"}
              </Field>
              <Field label="Justification">{orDash(origin.justification)}</Field>
            </dl>
          </CardContent>
        </Card>
      </div>

      <Card className="h-fit">
        <CardHeader>
          <CardTitle>Lifecycle</CardTitle>
          <CardDescription>
            {canSeeLifecycle
              ? "Actions the API allows from the current status."
              : "Your role on this project does not include lifecycle changes."}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <LifecycleActions
            projectRef={ref}
            version={p.version}
            allowedActions={orEmpty(p.allowed_actions)}
            unavailable={unavailable}
          />
        </CardContent>
      </Card>
    </div>
  );
}
