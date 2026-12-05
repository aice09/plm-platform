"use client";

import { useId, useState, useTransition } from "react";
import { useRouter } from "next/navigation";
import { setDirectorySourceAction } from "@/app/(app)/admin/actions";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import type { DirectorySource } from "@/lib/api/types";
import { formatDateTime } from "@/lib/format";
import { notifyFailure, notifySuccess } from "@/lib/ui/feedback";

const modeLabel: Record<DirectorySource["mode"], string> = {
  ldap: "LDAP sync (copied by the worker)",
  local: "Managed in PLM (no sync)",
};

/**
 * The stored directory source. The bind password is never shown: the card only says whether one is stored.
 * With no source (null), PLM reads the deployment's Talaan settings.
 */
export function DirectorySourceCard({ source }: { source: DirectorySource | null }) {
  return (
    <div className="grid gap-4">
      {source ? (
        <dl className="grid gap-3 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-muted-foreground">Source</dt>
            <dd>{modeLabel[source.mode]}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Bind password</dt>
            <dd>{source.password_set ? "Stored (write-only)" : "Not stored"}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">URL</dt>
            <dd className="break-all font-mono text-xs">{source.url || "-"}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Bind DN</dt>
            <dd className="break-all font-mono text-xs">{source.bind_dn || "-"}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Base DN</dt>
            <dd className="break-all font-mono text-xs">{source.base_dn || "-"}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Last changed</dt>
            <dd>{formatDateTime(source.updated_at)}</dd>
          </div>
          {source.ca_pem ? (
            <div className="sm:col-span-2">
              <dt className="text-muted-foreground">CA certificate (PEM)</dt>
              <dd>
                <pre className="max-h-40 overflow-auto rounded-md bg-muted p-2 text-xs">{source.ca_pem}</pre>
              </dd>
            </div>
          ) : null}
        </dl>
      ) : (
        <p className="text-sm text-muted-foreground">
          No directory source is stored. PLM reads the directory from the deployment&apos;s Talaan settings until one is
          saved here.
        </p>
      )}
      {/* Keyed by the stored version, so a saved change re-initialises the form from the new source. */}
      <DirectorySourceDialog key={source?.updated_at ?? "none"} source={source} />
    </div>
  );
}

/** Edits the directory source. The password field starts empty; leaving it empty keeps the stored password. */
export function DirectorySourceDialog({ source }: { source: DirectorySource | null }) {
  const [open, setOpen] = useState(false);
  const [mode, setMode] = useState<DirectorySource["mode"]>(source?.mode ?? "ldap");
  const [url, setUrl] = useState(source?.url ?? "");
  const [bindDn, setBindDn] = useState(source?.bind_dn ?? "");
  const [baseDn, setBaseDn] = useState(source?.base_dn ?? "");
  const [caPem, setCaPem] = useState(source?.ca_pem ?? "");
  const [bindPassword, setBindPassword] = useState("");
  const [reason, setReason] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, startTransition] = useTransition();
  const router = useRouter();
  const ids = {
    mode: useId(),
    url: useId(),
    bindDn: useId(),
    baseDn: useId(),
    caPem: useId(),
    password: useId(),
    reason: useId(),
  };

  const reset = () => {
    setMode(source?.mode ?? "ldap");
    setUrl(source?.url ?? "");
    setBindDn(source?.bind_dn ?? "");
    setBaseDn(source?.base_dn ?? "");
    setCaPem(source?.ca_pem ?? "");
    setBindPassword("");
    setReason("");
    setError(null);
  };

  const submit = () => {
    if (!reason.trim()) return setError("A reason is required.");
    setError(null);
    startTransition(async () => {
      const result = await setDirectorySourceAction({
        mode,
        url: url.trim(),
        bindDn: bindDn.trim(),
        baseDn: baseDn.trim(),
        caPem: caPem.trim(),
        bindPassword: bindPassword || undefined,
        reason: reason.trim(),
      });
      setBindPassword("");
      if (result.ok) {
        notifySuccess("Directory source saved. The next sync uses it.");
        // The form is re-initialised from the saved source when the refreshed page re-keys this dialog.
        setOpen(false);
        router.refresh();
      } else {
        const suffix = result.error.correlationId ? ` (correlation ID ${result.error.correlationId})` : "";
        setError(`${result.error.message}${suffix}`);
        notifyFailure(result.error);
      }
    });
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return;
        setOpen(next);
        if (!next) reset();
      }}
    >
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          {source ? "Edit source" : "Set up source"}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Directory source</DialogTitle>
          <DialogDescription>
            Changes are audited, and the bind password is never shown again. Use ldaps:// only, with the CA certificate
            that signs the directory&apos;s certificate.
          </DialogDescription>
        </DialogHeader>
        <form
          noValidate
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <div className="grid gap-2">
            <Label htmlFor={ids.mode}>Mode</Label>
            <select
              id={ids.mode}
              className="h-9 rounded-md border border-input bg-transparent px-3 text-sm"
              value={mode}
              onChange={(e) => setMode(e.target.value as DirectorySource["mode"])}
            >
              <option value="ldap">LDAP sync (copied by the worker)</option>
              <option value="local">Managed in PLM (no sync)</option>
            </select>
          </div>
          <div className="grid gap-2">
            <Label htmlFor={ids.url}>URL</Label>
            <Input id={ids.url} type="url" value={url} onChange={(e) => setUrl(e.target.value)} placeholder="ldaps://" />
          </div>
          <div className="grid gap-2">
            <Label htmlFor={ids.bindDn}>Bind DN</Label>
            <Input id={ids.bindDn} value={bindDn} onChange={(e) => setBindDn(e.target.value)} spellCheck={false} />
          </div>
          <div className="grid gap-2">
            <Label htmlFor={ids.baseDn}>Base DN</Label>
            <Input id={ids.baseDn} value={baseDn} onChange={(e) => setBaseDn(e.target.value)} spellCheck={false} />
          </div>
          <div className="grid gap-2">
            <Label htmlFor={ids.caPem}>CA certificate (PEM)</Label>
            <Textarea id={ids.caPem} rows={4} value={caPem} onChange={(e) => setCaPem(e.target.value)} spellCheck={false} />
          </div>
          <div className="grid gap-2">
            <Label htmlFor={ids.password}>Bind password</Label>
            <Input
              id={ids.password}
              type="password"
              autoComplete="new-password"
              value={bindPassword}
              onChange={(e) => setBindPassword(e.target.value)}
            />
            <p className="text-xs text-muted-foreground">
              {source?.password_set
                ? "A password is stored. Leave this empty to keep it, or type a new one to replace it."
                : "Required for LDAP sync. Stored encrypted; it is not shown again."}
            </p>
          </div>
          <div className="grid gap-2">
            <Label htmlFor={ids.reason}>Reason (required)</Label>
            <Textarea
              id={ids.reason}
              rows={2}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              aria-required="true"
            />
          </div>
          {error ? (
            <Alert variant="destructive" role="alert">
              <AlertTitle>Source not saved</AlertTitle>
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={pending}>
              Cancel
            </Button>
            <Button type="submit" disabled={pending}>
              {pending ? "Saving..." : "Save source"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
