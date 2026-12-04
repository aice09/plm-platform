"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useId, useState, useTransition } from "react";
import { createProjectAction, listDepartmentsAction, type CreateProjectInput } from "@/app/(app)/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { UserPicker } from "@/components/user-picker";
import type { Classification, Department, Organization } from "@/lib/api/types";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";
import { cn } from "@/lib/utils";

const CLASSIFICATIONS: Classification[] = ["PUBLIC", "INTERNAL", "CONFIDENTIAL", "RESTRICTED"];
const selectClass =
  "h-9 w-full rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50";

function required(label: string) {
  return (
    <>
      {label} <span aria-hidden="true">*</span>
      <span className="sr-only">(required)</span>
    </>
  );
}

export function ProjectCreateForm({ organizations }: { organizations: Organization[] }) {
  const router = useRouter();
  const id = useId();
  const [orgId, setOrgId] = useState("");
  const [departments, setDepartments] = useState<Department[]>([]);
  const [deptError, setDeptError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();

  const onOrgChange = (value: string) => {
    setOrgId(value);
    setDepartments([]);
    setDeptError(null);
    if (!value) return;
    startTransition(async () => {
      const r = await listDepartmentsAction(value);
      if (r.ok) setDepartments(r.data);
      else setDeptError(`${r.error.message}${r.error.correlationId ? ` (correlation ID ${r.error.correlationId})` : ""}`);
    });
  };

  const submit = (form: HTMLFormElement) => {
    const d = new FormData(form);
    const text = (k: string) => String(d.get(k) ?? "").trim() || undefined;
    const minor = text("original_budget_minor");
    const input: CreateProjectInput = {
      code: text("code"),
      name: text("name") ?? "",
      description: text("description"),
      objective: text("objective"),
      justification: text("justification"),
      type: text("type"),
      classification: text("classification") ?? "",
      ownerOrganizationId: text("owner_organization_id") ?? "",
      primaryDepartmentId: text("primary_department_id") ?? "",
      sponsorId: text("sponsor_id") ?? "",
      managerId: text("manager_id"),
      technicalLeadId: text("technical_lead_id"),
      proposalRef: text("proposal_ref"),
      // Budget is entered in minor units (for example cents), matching the API field.
      originalBudgetMinor: minor ? Number(minor) : undefined,
      budgetCurrency: text("budget_currency")?.toUpperCase(),
    };
    setFormError(null);
    startTransition(async () => {
      const r = await createProjectAction(input);
      if (r.ok) {
        notifySuccess(`Project ${r.data.code} created as a draft.`);
        router.push(`/projects/${r.data.id}`);
      } else {
        setFormError(`${r.error.message}${r.error.correlationId ? ` (correlation ID ${r.error.correlationId})` : ""}`);
        notifyFailure(r.error);
      }
    });
  };

  return (
    <form
      noValidate
      className="grid gap-6"
      onSubmit={(e) => {
        e.preventDefault();
        submit(e.currentTarget);
      }}
    >
      <fieldset className="grid gap-4 rounded-lg border p-4 sm:p-6">
        <legend className="px-1 text-base font-semibold">Project</legend>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor={`${id}-code`}>Code (optional)</Label>
            <Input id={`${id}-code`} name="code" placeholder="PREFIX-2026-0001" aria-describedby={`${id}-code-hint`} />
            <p id={`${id}-code-hint`} className="text-xs text-muted-foreground">
              Leave empty to allocate the next code.
            </p>
          </div>
          <div className="grid gap-2">
            <Label htmlFor={`${id}-name`}>{required("Name")}</Label>
            <Input id={`${id}-name`} name="name" required aria-required="true" maxLength={200} />
          </div>
          <div className="grid gap-2">
            <Label htmlFor={`${id}-type`}>Type</Label>
            <Input id={`${id}-type`} name="type" placeholder="GENERAL" />
          </div>
          <div className="grid gap-2">
            <Label htmlFor={`${id}-classification`}>{required("Classification")}</Label>
            <select
              id={`${id}-classification`}
              name="classification"
              required
              aria-required="true"
              defaultValue="INTERNAL"
              className={selectClass}
            >
              {CLASSIFICATIONS.map((c) => (
                <option key={c} value={c}>
                  {c.charAt(0) + c.slice(1).toLowerCase()}
                </option>
              ))}
            </select>
          </div>
        </div>
        <div className="grid gap-2">
          <Label htmlFor={`${id}-description`}>Description</Label>
          <Textarea id={`${id}-description`} name="description" rows={3} />
        </div>
        <div className="grid gap-2">
          <Label htmlFor={`${id}-objective`}>Objective</Label>
          <Textarea id={`${id}-objective`} name="objective" rows={2} />
        </div>
        <div className="grid gap-2">
          <Label htmlFor={`${id}-justification`}>Justification</Label>
          <Textarea id={`${id}-justification`} name="justification" rows={2} />
        </div>
      </fieldset>

      <fieldset className="grid gap-4 rounded-lg border p-4 sm:p-6">
        <legend className="px-1 text-base font-semibold">Ownership</legend>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor={`${id}-org`}>{required("Owner organization")}</Label>
            <select
              id={`${id}-org`}
              name="owner_organization_id"
              required
              aria-required="true"
              value={orgId}
              onChange={(e) => onOrgChange(e.target.value)}
              className={selectClass}
            >
              <option value="">Select an organization</option>
              {organizations.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.name}
                  {o.active ? "" : " (inactive)"}
                </option>
              ))}
            </select>
          </div>
          <div className="grid gap-2">
            <Label htmlFor={`${id}-dept`}>{required("Primary department")}</Label>
            <select
              id={`${id}-dept`}
              name="primary_department_id"
              required
              aria-required="true"
              disabled={!orgId || departments.length === 0}
              defaultValue=""
              className={selectClass}
            >
              <option value="">
                {orgId ? (departments.length ? "Select a department" : "Loading departments...") : "Choose an organization first"}
              </option>
              {departments.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                  {d.active ? "" : " (inactive)"}
                </option>
              ))}
            </select>
            {deptError ? (
              <p role="alert" className="text-sm text-destructive">
                {deptError}
              </p>
            ) : null}
          </div>
          <UserPicker name="sponsor_id" label="Sponsor" required />
          <UserPicker name="manager_id" label="Manager" />
          <UserPicker name="technical_lead_id" label="Technical lead" />
        </div>
      </fieldset>

      <fieldset className="grid gap-4 rounded-lg border p-4 sm:p-6">
        <legend className="px-1 text-base font-semibold">Origin and budget</legend>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor={`${id}-proposal`}>Proposal reference</Label>
            <Input id={`${id}-proposal`} name="proposal_ref" />
          </div>
          <div className="grid gap-2">
            <Label htmlFor={`${id}-budget`}>Original budget (minor units, e.g. cents)</Label>
            <Input id={`${id}-budget`} name="original_budget_minor" type="number" min={0} step={1} inputMode="numeric" />
          </div>
          <div className="grid gap-2">
            <Label htmlFor={`${id}-currency`}>Budget currency (ISO 4217)</Label>
            <Input id={`${id}-currency`} name="budget_currency" maxLength={3} placeholder="EUR" />
          </div>
        </div>
      </fieldset>

      {formError ? (
        <Alert variant="destructive" role="alert">
          <AlertTitle>Project not created</AlertTitle>
          <AlertDescription>{formError}</AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-wrap justify-end gap-2">
        <Link href="/projects" className={cn(buttonVariants({ variant: "outline" }))}>
          Cancel
        </Link>
        <Button type="submit" disabled={pending}>
          {pending ? "Creating..." : "Create draft project"}
        </Button>
      </div>
    </form>
  );
}
