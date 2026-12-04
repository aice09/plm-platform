import type { Metadata } from "next";
import { ErrorState } from "@/components/error-state";
import { listOrganizations } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { ProjectCreateForm } from "./project-create-form";

export const metadata: Metadata = { title: "New project" };

export default async function NewProjectPage() {
  const orgs = await load(listOrganizations);
  return (
    <div className="grid gap-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">New project</h1>
        <p className="text-sm text-muted-foreground">
          Creates a draft. Submitting it for approval is a separate governed step. Fields marked required are needed by the API.
        </p>
      </div>
      {orgs.ok ? <ProjectCreateForm organizations={orgs.data} /> : <ErrorState error={orgs.error} />}
    </div>
  );
}
