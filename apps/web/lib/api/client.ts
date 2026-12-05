// Typed-enough HTTP client for the PLM REST API. Runs on the server only in practice
// (lib/api/server.ts wraps it), but has no server-only imports so it can be unit tested.

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly correlationId?: string;

  constructor(status: number, code: string, message: string, correlationId?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.correlationId = correlationId;
  }
}

type Query = Record<string, string | number | boolean | null | undefined>;

export interface ApiRequestOptions {
  method?: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  token: string;
  query?: Query;
  body?: unknown;
  /** Project version for optimistic concurrency (sent as If-Match). */
  ifMatch?: number;
  idempotencyKey?: string;
  timeoutMs?: number;
}

export function buildUrl(baseUrl: string, path: string, query?: Query): string {
  const url = new URL(path, baseUrl.endsWith("/") ? baseUrl : `${baseUrl}/`);
  for (const [k, v] of Object.entries(query ?? {})) {
    if (v === undefined || v === null || v === "") continue;
    url.searchParams.set(k, String(v));
  }
  return url.toString();
}

async function toApiError(res: Response): Promise<ApiError> {
  const text = await res.text().catch(() => "");
  try {
    const parsed = JSON.parse(text) as { error?: { code?: string; message?: string; correlation_id?: string } };
    if (parsed.error?.message) {
      return new ApiError(res.status, parsed.error.code ?? "http_error", parsed.error.message, parsed.error.correlation_id);
    }
  } catch {
    // Not a JSON envelope (for example a proxy error page); fall through.
  }
  const message = res.status >= 500 ? "The PLM service failed. Try again shortly." : `Request failed (HTTP ${res.status}).`;
  return new ApiError(res.status, "http_error", message);
}

export async function apiRequest<T>(
  baseUrl: string,
  path: string,
  opts: ApiRequestOptions,
  fetchImpl: typeof fetch = fetch,
): Promise<T> {
  const headers: Record<string, string> = {
    Accept: "application/json",
    Authorization: `Bearer ${opts.token}`,
  };
  if (opts.body !== undefined) headers["Content-Type"] = "application/json";
  if (opts.ifMatch !== undefined) headers["If-Match"] = `"${opts.ifMatch}"`;
  if (opts.idempotencyKey) headers["Idempotency-Key"] = opts.idempotencyKey;

  let res: Response;
  try {
    res = await fetchImpl(buildUrl(baseUrl, path, opts.query), {
      method: opts.method ?? "GET",
      headers,
      body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
      cache: "no-store",
      signal: AbortSignal.timeout(opts.timeoutMs ?? 15_000),
    });
  } catch {
    throw new ApiError(503, "dependency_unavailable", "The PLM service is unreachable. Try again shortly.");
  }

  if (!res.ok) throw await toApiError(res);
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}
