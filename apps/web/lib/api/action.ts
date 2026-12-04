import { ApiError } from "@/lib/api/client";

// Server Actions return results instead of throwing: production builds redact thrown
// messages, which would hide the API's SoD and validation text and the correlation id.
export type ActionResult<T = void> =
  | { ok: true; data: T }
  | { ok: false; error: { code: string; message: string; correlationId?: string; status?: number } };

export async function runAction<T>(fn: () => Promise<T>): Promise<ActionResult<T>> {
  try {
    return { ok: true, data: await fn() };
  } catch (err) {
    if (err instanceof ApiError) {
      return { ok: false, error: { code: err.code, message: err.message, correlationId: err.correlationId, status: err.status } };
    }
    throw err; // redirects (NEXT_REDIRECT) and programming errors propagate
  }
}
