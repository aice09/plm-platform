"use client";

import { useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { requestDirectorySyncAction } from "@/app/(app)/admin/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { DirectorySyncRun } from "@/lib/api/types";
import { formatDateTime, statusLabel } from "@/lib/format";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";

/** The latest sync runs. Only codes are shown: the API never sends error text or a DN. */
export function DirectorySyncRunsTable({ runs }: { runs: DirectorySyncRun[] }) {
  if (runs.length === 0) {
    return <p className="text-sm text-muted-foreground">No directory sync has run yet.</p>;
  }
  return (
    <Table>
      <TableCaption>Latest directory sync runs, newest first</TableCaption>
      <TableHeader>
        <TableRow>
          <TableHead scope="col">Started</TableHead>
          <TableHead scope="col">Finished</TableHead>
          <TableHead scope="col">Status</TableHead>
          <TableHead scope="col">Error code</TableHead>
          <TableHead scope="col" className="text-right">Added</TableHead>
          <TableHead scope="col" className="text-right">Updated</TableHead>
          <TableHead scope="col" className="text-right">Deactivated</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {runs.map((r) => (
          <TableRow key={r.id}>
            <TableCell className="text-xs">{formatDateTime(r.started_at)}</TableCell>
            <TableCell className="text-xs">{formatDateTime(r.finished_at)}</TableCell>
            <TableCell>{statusLabel(r.status)}</TableCell>
            <TableCell className="font-mono text-xs">{r.error_code || "-"}</TableCell>
            <TableCell className="text-right tabular-nums">{r.added}</TableCell>
            <TableCell className="text-right tabular-nums">{r.updated}</TableCell>
            <TableCell className="text-right tabular-nums">{r.deactivated}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** Asks the worker to sync the directory now. The run appears in the table once the worker has picked it up. */
export function SyncNowButton() {
  const [pending, startTransition] = useTransition();
  const [error, setError] = useState<string | null>(null);
  const router = useRouter();

  const syncNow = () => {
    setError(null);
    startTransition(async () => {
      const result = await requestDirectorySyncAction();
      if (result.ok) {
        notifySuccess("Directory sync requested. The worker starts it within about 15 seconds.");
        router.refresh();
      } else {
        const suffix = result.error.correlationId ? ` (correlation ID ${result.error.correlationId})` : "";
        setError(`${result.error.message}${suffix}`);
        notifyFailure(result.error);
      }
    });
  };

  return (
    <div className="grid gap-3">
      <div>
        <Button type="button" onClick={syncNow} disabled={pending}>
          {pending ? "Requesting..." : "Sync now"}
        </Button>
      </div>
      {error ? (
        <Alert variant="destructive" role="alert">
          <AlertTitle>Sync not requested</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  );
}
