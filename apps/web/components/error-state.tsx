import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import type { ApiError } from "@/lib/api/client";

const TITLES: Record<string, string> = {
  not_found: "Not found",
  forbidden: "You do not have access to this",
  dependency_unavailable: "The PLM service is unavailable",
  version_mismatch: "This record changed since you opened it",
};

export function ErrorState({ error }: { error: ApiError }) {
  return (
    <Alert variant="destructive" role="alert">
      <AlertTitle>{TITLES[error.code] ?? "Something went wrong"}</AlertTitle>
      <AlertDescription>
        <p>{error.message}</p>
        {error.correlationId ? <p className="mt-1 text-xs">Correlation ID: {error.correlationId}</p> : null}
      </AlertDescription>
    </Alert>
  );
}
