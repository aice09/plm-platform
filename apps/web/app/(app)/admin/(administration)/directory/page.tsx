import type { Metadata } from "next";
import { DirectoryAdminTablesSection } from "@/components/directory-admin-tables";
import { DirectorySourceCard } from "@/components/directory-source";
import { DirectorySyncRunsTable, SyncNowButton } from "@/components/directory-sync";
import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  getDirectorySource,
  listDirectorySyncRuns,
  listLocalDepartments,
  listLocalOrganizations,
  listLocalUsers,
} from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";

export const metadata: Metadata = { title: "Directory" };

// GET /v1/admin/directory/source (null when none is stored), GET /v1/admin/directory/sync-runs (codes only), and the
// organizations, departments and users (ORG-5). The administration group layout already limits this page to
// plm-admin; the API checks again on every request. The tables are editable only in local mode.
export default async function DirectoryPage() {
  const [source, runs, orgs, depts, users] = await Promise.all([
    load(getDirectorySource),
    load(listDirectorySyncRuns),
    load(listLocalOrganizations),
    load(listLocalDepartments),
    load(listLocalUsers),
  ]);
  if (!source.ok) return <ErrorState error={source.error} />;
  if (!runs.ok) return <ErrorState error={runs.error} />;
  if (!orgs.ok) return <ErrorState error={orgs.error} />;
  if (!depts.ok) return <ErrorState error={depts.error} />;
  if (!users.ok) return <ErrorState error={users.error} />;
  return (
    <div className="grid gap-6">
      <Card>
        <CardHeader>
          <CardTitle>Directory source</CardTitle>
          <CardDescription>
            Where PLM reads the organizations, departments and users from. The bind password is write-only.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <DirectorySourceCard source={source.data} />
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Organizations, departments and users</CardTitle>
          <CardDescription>
            {source.data?.mode === "local"
              ? "Managed in PLM. Each change needs a reason and is audited. Entries are deactivated, never deleted."
              : source.data
                ? "The directory is synced from LDAP, so these tables are read-only. Change the source above, or the directory itself."
                : "No directory source is stored, so these tables are read-only. Save the source in local mode above to manage the directory here."}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <DirectoryAdminTablesSection
            editable={source.data?.mode === "local"}
            organizations={orgs.data}
            departments={depts.data}
            users={users.data}
          />
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Directory sync</CardTitle>
          <CardDescription>
            PLM copies the directory into its own tables on a schedule. Sync now asks the worker to run one.
            Only error codes are shown.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-6">
          <SyncNowButton />
          <DirectorySyncRunsTable runs={runs.data} />
        </CardContent>
      </Card>
    </div>
  );
}
