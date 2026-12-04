// Renders domain payloads as text. Values are JSON-stringified and escaped by React; never HTML.
export function PayloadView({ payload }: { payload: unknown }) {
  if (payload === null || payload === undefined) {
    return <p className="text-sm text-muted-foreground">No payload recorded.</p>;
  }
  if (typeof payload === "object" && !Array.isArray(payload) && ("before" in payload || "after" in payload)) {
    const { before, after } = payload as { before?: unknown; after?: unknown };
    return (
      <div className="grid gap-2 sm:grid-cols-2">
        <div>
          <p className="text-xs font-medium text-muted-foreground">Before</p>
          <pre className="max-h-64 overflow-auto rounded-md bg-muted p-2 text-xs">{JSON.stringify(before ?? null, null, 2)}</pre>
        </div>
        <div>
          <p className="text-xs font-medium text-muted-foreground">After</p>
          <pre className="max-h-64 overflow-auto rounded-md bg-muted p-2 text-xs">{JSON.stringify(after ?? null, null, 2)}</pre>
        </div>
      </div>
    );
  }
  return <pre className="max-h-64 overflow-auto rounded-md bg-muted p-2 text-xs">{JSON.stringify(payload, null, 2)}</pre>;
}
