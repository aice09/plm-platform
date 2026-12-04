import type { Metadata } from "next";
import { CursorPagination } from "@/components/pagination";
import { ErrorState } from "@/components/error-state";
import { PayloadView } from "@/components/payload-view";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getStateAt, listHistory } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { formatDateTime, orDash } from "@/lib/format";

export const metadata: Metadata = { title: "History" };

function one(v: string | string[] | undefined): string | undefined {
  return Array.isArray(v) ? v[0] : v;
}

const DATE = /^\d{4}-\d{2}-\d{2}$/;
const TIME = /^\d{2}:\d{2}$/;

export default async function HistoryPage({
  params,
  searchParams,
}: {
  params: Promise<{ ref: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const { ref } = await params;
  const sp = await searchParams;
  const cursor = one(sp.cursor) || undefined;
  const atDate = one(sp.at) ?? "";
  const atTime = one(sp.time) ?? "";
  // The state-at timestamp is entered in UTC, so it never depends on the server's time zone.
  const atValid = DATE.test(atDate) && TIME.test(atTime);
  const timestamp = atValid ? `${atDate}T${atTime}:00Z` : undefined;

  const [events, stateAt] = await Promise.all([
    load(() => listHistory(ref, cursor)),
    timestamp ? load(() => getStateAt(ref, timestamp)) : Promise.resolve(null),
  ]);

  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <div className="grid gap-6 lg:col-span-2">
        <Card>
          <CardHeader>
            <CardTitle>Timeline</CardTitle>
            <CardDescription>Every recorded change, newest first. Times are UTC.</CardDescription>
          </CardHeader>
          <CardContent>
            {!events.ok ? (
              <ErrorState error={events.error} />
            ) : (events.data.items ?? []).length === 0 ? (
              <p className="text-sm text-muted-foreground">No history recorded yet.</p>
            ) : (
              <ol className="grid gap-4">
                {(events.data.items ?? []).map((ev) => (
                  <li key={ev.id} className="grid gap-2 border-l-2 border-border pl-4">
                    <div className="flex flex-wrap items-baseline justify-between gap-2">
                      <h3 className="font-medium">{ev.type.replaceAll("_", " ")}</h3>
                      <time dateTime={ev.occurred_at} className="text-xs text-muted-foreground tabular-nums">
                        {formatDateTime(ev.occurred_at)}
                      </time>
                    </div>
                    <dl className="grid gap-x-4 gap-y-1 text-xs sm:grid-cols-2">
                      <div>
                        <dt className="inline text-muted-foreground">Actor: </dt>
                        <dd className="inline break-all">{ev.actor?.user_id ?? ev.actor?.service ?? "-"}</dd>
                      </div>
                      <div>
                        <dt className="inline text-muted-foreground">Effective: </dt>
                        <dd className="inline">{formatDateTime(ev.effective_at)}</dd>
                      </div>
                      <div>
                        <dt className="inline text-muted-foreground">Reason: </dt>
                        <dd className="inline">{orDash(ev.reason)}</dd>
                      </div>
                      <div>
                        <dt className="inline text-muted-foreground">Approval: </dt>
                        <dd className="inline break-all">{orDash(ev.approval_ref)}</dd>
                      </div>
                      <div className="sm:col-span-2">
                        <dt className="inline text-muted-foreground">Correlation ID: </dt>
                        <dd className="inline break-all font-mono">{orDash(ev.correlation_id)}</dd>
                      </div>
                    </dl>
                    <details className="text-sm">
                      <summary className="cursor-pointer text-xs font-medium underline-offset-4 hover:underline">
                        Details and payload
                      </summary>
                      <div className="mt-2">
                        <PayloadView payload={ev.payload} />
                      </div>
                    </details>
                  </li>
                ))}
              </ol>
            )}
          </CardContent>
        </Card>
        {events.ok ? <CursorPagination basePath={`/projects/${ref}/history`} params={{}} nextCursor={events.data.next_cursor} /> : null}
      </div>

      <div className="grid content-start gap-6">
        <Card>
          <CardHeader>
            <CardTitle>State at a time</CardTitle>
            <CardDescription>Shows the project and its members as they were at this UTC moment.</CardDescription>
          </CardHeader>
          <CardContent className="grid gap-4">
            <form method="get" className="grid gap-4">
              <div className="grid gap-2">
                <Label htmlFor="at">Date (UTC)</Label>
                <Input id="at" name="at" type="date" defaultValue={atDate} required />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="time">Time (UTC, HH:MM)</Label>
                <Input id="time" name="time" type="time" defaultValue={atTime} required step={60} />
              </div>
              <Button type="submit" variant="outline">Show state</Button>
            </form>
            {stateAt === null ? null : !stateAt.ok ? (
              <ErrorState error={stateAt.error} />
            ) : (
              <section aria-label="Project state at selected time" className="grid gap-2 rounded-md border p-3 text-sm">
                <p className="font-medium">At {formatDateTime(stateAt.data.timestamp)}</p>
                <p className="flex flex-wrap items-center gap-2">
                  <StatusBadge status={stateAt.data.project.status} />
                  <span>Version {stateAt.data.project.version}</span>
                </p>
                <p>Name: {stateAt.data.project.name}</p>
                <p>Classification: {stateAt.data.project.classification}</p>
                <p>Members then: {(stateAt.data.members ?? []).length}</p>
              </section>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
