import type { Metadata } from "next";
import { DirectorySyncRunsTable, SyncNowButton } from "@/components/directory-sync";
import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { listDirectorySyncRuns } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";

export const metadata: Metadata = { title: "Directory sync" };

// GET /v1/admin/directory/sync-runs (codes only). The administration group layout already limits this page
// to plm-admin; the API checks again on every request.
export default async function DirectorySyncPage() {
  const runs = await load(listDirectorySyncRuns);
  if (!runs.ok) return <ErrorState error={runs.error} />;
  return (
    <div className="grid gap-6">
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
