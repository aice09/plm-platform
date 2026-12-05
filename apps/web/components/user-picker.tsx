"use client";

import { useId, useState, useTransition } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { searchDirectoryAction } from "@/app/(app)/actions";
import type { DirectoryUser } from "@/lib/api/types";
import { notifyFailure } from "@/lib/ui/feedback";

export interface UserPickerProps {
  name: string;
  label: string;
  required?: boolean;
  hint?: string;
  onSelect?: (user: DirectoryUser | null) => void;
  /** Keeps only the results a caller may offer, for example the members of one organization. */
  filter?: (user: DirectoryUser) => boolean;
  /** Sent to the API as organization_id, so the search finds members before its 20-result cap. */
  organizationId?: string;
}

/**
 * Searches the directory and stores the selected user's ID in a hidden field. Searching
 * is an explicit action (button or Enter), so it works without extra JavaScript state.
 */
export function UserPicker({ name, label, required, hint, onSelect, filter, organizationId }: UserPickerProps) {
  const inputId = useId();
  const hintId = useId();
  const resultsId = useId();
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<DirectoryUser[] | null>(null);
  const [selected, setSelected] = useState<DirectoryUser | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();

  const search = () => {
    const q = query.trim();
    if (q.length < 3) {
      setError("Type at least 3 characters to search.");
      return;
    }
    setError(null);
    startTransition(async () => {
      const result = await (organizationId ? searchDirectoryAction(q, organizationId) : searchDirectoryAction(q));
      if (result.ok) {
        setResults(result.data);
      } else {
        setResults(null);
        setError(`${result.error.message}${result.error.correlationId ? ` (correlation ID ${result.error.correlationId})` : ""}`);
        notifyFailure(result.error);
      }
    });
  };

  const shown = results && filter ? results.filter(filter) : results;

  const choose = (user: DirectoryUser) => {
    setSelected(user);
    onSelect?.(user);
  };

  const clear = () => {
    setSelected(null);
    onSelect?.(null);
  };

  return (
    <div className="grid gap-2">
      <Label htmlFor={inputId}>
        {label}
        {required ? <span aria-hidden="true"> *</span> : null}
        {required ? <span className="sr-only"> (required)</span> : null}
      </Label>
      <input type="hidden" name={name} value={selected?.id ?? ""} />
      {selected ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/40 px-3 py-2 text-sm">
          <span>
            Selected: <strong>{selected.display_name || selected.username}</strong>{" "}
            <span className="text-muted-foreground">({selected.username}, {selected.relationship})</span>
          </span>
          <Button type="button" variant="ghost" size="sm" onClick={clear}>
            Change
          </Button>
        </div>
      ) : (
        <>
          <div className="flex gap-2">
            <Input
              id={inputId}
              type="search"
              value={query}
              aria-describedby={`${hintId} ${resultsId}`}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  search();
                }
              }}
              autoComplete="off"
            />
            <Button type="button" variant="outline" onClick={search} disabled={pending}>
              {pending ? "Searching..." : "Search"}
            </Button>
          </div>
          <p id={hintId} className="text-xs text-muted-foreground">
            {hint ?? "Search by name or username (at least 3 characters)."}
          </p>
        </>
      )}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      <div id={resultsId} aria-live="polite">
        {!selected && shown ? (
          shown.length === 0 ? (
            <p className="text-sm text-muted-foreground">No matching users.</p>
          ) : (
            <ul className="divide-y rounded-md border" aria-label="Search results">
              {shown.map((u) => (
                <li key={u.id}>
                  <button
                    type="button"
                    onClick={() => choose(u)}
                    className="flex w-full flex-wrap items-center justify-between gap-2 px-3 py-2 text-left text-sm hover:bg-accent focus-visible:bg-accent"
                  >
                    <span>{u.display_name || u.username}</span>
                    <span className="text-muted-foreground">
                      {u.username} · {u.relationship}
                      {u.active ? "" : " · inactive"}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )
        ) : null}
      </div>
    </div>
  );
}
