import type { Metadata } from "next";
import { DirectorySourceCard } from "@/components/directory-source";
import { DirectorySyncRunsTable, SyncNowButton } from "@/components/directory-sync";
import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getDirectorySource, listDirectorySyncRuns } from "@/lib/api/endpoints";
import { ApiError } from "@/lib/api/client";
import { load } from "@/lib/api/load";

export const metadata: Metadata = { title: "Directory" };

// GET /v1/admin/directory/source and GET /v1/admin/directory/sync-runs (codes only). The administration group layout
// already limits this page to plm-admin; the API checks again on every request.
export default async function DirectoryPage() {
  const [source, runs] = await Promise.all([load(getDirectorySource), load(listDirectorySyncRuns)]);
  // 404 means no source is stored yet: the page offers to set one up rather than failing.
  const notStored = !source.ok && source.error instanceof ApiError && source.error.status === 404;
  if (!source.ok && !notStored) return <ErrorState error={source.error} />;
  if (!runs.ok) return <ErrorState error={runs.error} />;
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
          <DirectorySourceCard source={source.ok ? source.data : null} />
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
