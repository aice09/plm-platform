// Random hex key for the Idempotency-Key header. getRandomValues also works on plain http,
// where crypto.randomUUID is unavailable.
export function newIdempotencyKey(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

/**
 * The API stores and replays every response below 500 under its Idempotency-Key, and drops the
 * key only on 5xx. So a key must be rotated after any response below 500 (success or 4xx),
 * and kept only when no response arrived (network error, timeout) or the response was 5xx.
 */
export function shouldRotateKey(
  result: { ok: true; data?: unknown } | { ok: false; error: { status?: number } },
): boolean {
  if (result.ok) return true;
  const status = result.error.status;
  return status !== undefined && status < 500;
}
