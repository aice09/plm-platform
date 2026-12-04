import { toast } from "sonner";
import type { ActionResult } from "@/lib/api/action";

type Failure = Extract<ActionResult<unknown>, { ok: false }>["error"];

/** Shows the API message verbatim with the correlation id, so support can trace the request. */
export function notifyFailure(error: Failure): void {
  toast.error(error.message, {
    description: error.correlationId ? `Correlation ID: ${error.correlationId}` : `Code: ${error.code}`,
    duration: 10_000,
  });
}

export function notifySuccess(message: string): void {
  toast.success(message);
}
