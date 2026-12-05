import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { OperationsSummary } from "@/lib/api/types";
import { formatDateTime } from "@/lib/format";

interface Measure {
  label: string;
  value: string;
}

function MeasureTable({ caption, rows }: { caption: string; rows: Measure[] }) {
  return (
    <Table>
      <TableCaption>{caption}</TableCaption>
      <TableHeader>
        <TableRow>
          <TableHead scope="col">Measure</TableHead>
          <TableHead scope="col">Value</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((r) => (
          <TableRow key={r.label}>
            <TableCell>{r.label}</TableCell>
            <TableCell className="tabular-nums">{r.value}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** The operations counts from GET /v1/admin/operations. Shows counts only; the API sends no rows or identities. */
export function OperationsSummaryView({ summary }: { summary: OperationsSummary }) {
  const build: Measure[] = [
    { label: "Version", value: summary.version },
    { label: "Commit", value: summary.commit },
    { label: "Generated", value: formatDateTime(summary.generated_at) },
  ];
  const backlog: Measure[] = [
    { label: "Outbox pending", value: String(summary.outbox.pending) },
    { label: "Outbox failed", value: String(summary.outbox.failed) },
    { label: "Oldest pending outbox row", value: `${summary.outbox.oldest_pending_age_seconds} s` },
    { label: "RMS dispatch pending", value: String(summary.rms_dispatch.pending) },
    { label: "RMS dispatch failed", value: String(summary.rms_dispatch.failed) },
    { label: "Open directory drift findings", value: String(summary.directory_drift.open) },
    { label: "Last directory sync", value: formatDateTime(summary.directory_sync.last_succeeded_at) },
    { label: "Last directory sync status", value: summary.directory_sync.last_status || "-" },
    { label: "Last directory sync error code", value: summary.directory_sync.last_error_code || "-" },
    {
      label: "Directory sync age",
      value: summary.directory_sync.age_seconds === null ? "-" : `${summary.directory_sync.age_seconds} s`,
    },
    { label: "Sharing notices owed", value: String(summary.sharing_notices_owed) },
  ];
  return (
    <div className="grid gap-6">
      <Card>
        <CardHeader>
          <CardTitle>Build</CardTitle>
        </CardHeader>
        <CardContent>
          <MeasureTable caption="Build information" rows={build} />
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Backlogs</CardTitle>
          <CardDescription>
            Counts only, read from the database. Failed outbox rows have a last error and are not counted as pending.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <MeasureTable caption="Operations counts" rows={backlog} />
        </CardContent>
      </Card>
    </div>
  );
}
