import { ApiError } from "@/lib/api/client";

export type Loaded<T> = { ok: true; data: T } | { ok: false; error: ApiError };

/**
 * Renders API failures inline (with message and correlation id) instead of throwing to
 * error.tsx, where production builds would redact them. Redirects still propagate.
 */
export async function load<T>(fn: () => Promise<T>): Promise<Loaded<T>> {
  try {
    return { ok: true, data: await fn() };
  } catch (err) {
    if (err instanceof ApiError) return { ok: false, error: err };
    throw err;
  }
}
