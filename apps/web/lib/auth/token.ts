// Access-token lifecycle for the BFF. Pure functions (no next-auth import) so they can be unit tested.

export const REFRESH_SKEW_MS = 30_000;
export const REFRESH_ERROR = "RefreshAccessTokenError" as const;

export interface AuthToken {
  accessToken?: string;
  refreshToken?: string;
  /** Kept for RP-initiated logout (id_token_hint). Not sent to the browser. */
  idToken?: string;
  /** Access-token expiry, epoch milliseconds. */
  expiresAt?: number;
  error?: typeof REFRESH_ERROR;
  [key: string]: unknown;
}

export interface RefreshConfig {
  issuer: string;
  clientId: string;
  clientSecret: string;
  fetchImpl?: typeof fetch;
  now?: () => number;
}

export function needsRefresh(token: AuthToken, now: number): boolean {
  if (!token.accessToken || token.expiresAt === undefined) return true;
  return now >= token.expiresAt - REFRESH_SKEW_MS;
}

interface TokenResponse {
  access_token?: unknown;
  refresh_token?: unknown;
  id_token?: unknown;
  expires_in?: unknown;
}

/**
 * Exchanges the refresh token at the Keycloak token endpoint. On any failure the
 * returned token carries `error` and no access token, so the caller forces sign-in.
 */
export async function refreshAccessToken(token: AuthToken, cfg: RefreshConfig): Promise<AuthToken> {
  const fail = (): AuthToken => ({ ...token, accessToken: undefined, expiresAt: undefined, error: REFRESH_ERROR });
  if (!token.refreshToken) return fail();

  const fetchImpl = cfg.fetchImpl ?? fetch;
  const now = cfg.now ?? Date.now;
  let res: Response;
  try {
    res = await fetchImpl(`${cfg.issuer.replace(/\/$/, "")}/protocol/openid-connect/token`, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({
        grant_type: "refresh_token",
        client_id: cfg.clientId,
        client_secret: cfg.clientSecret,
        refresh_token: token.refreshToken,
      }),
      cache: "no-store",
      signal: AbortSignal.timeout(10_000),
    });
  } catch {
    return fail();
  }
  if (!res.ok) return fail();

  const body = (await res.json().catch(() => null)) as TokenResponse | null;
  if (!body || typeof body.access_token !== "string" || typeof body.expires_in !== "number") return fail();

  return {
    ...token,
    accessToken: body.access_token,
    // Keycloak may rotate the refresh token; keep the old one when it is not returned.
    refreshToken: typeof body.refresh_token === "string" ? body.refresh_token : token.refreshToken,
    idToken: typeof body.id_token === "string" ? body.id_token : token.idToken,
    expiresAt: now() + body.expires_in * 1000,
    error: undefined,
  };
}

/** Returns the token unchanged while it is fresh, otherwise refreshes it. */
export async function ensureFreshToken(token: AuthToken, cfg: RefreshConfig): Promise<AuthToken> {
  if (token.error) return token;
  if (!needsRefresh(token, (cfg.now ?? Date.now)())) return token;
  return refreshAccessToken(token, cfg);
}
