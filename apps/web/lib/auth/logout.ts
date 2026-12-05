// RP-initiated logout (OpenID Connect). Pure functions (no next-auth import) so they can be unit tested.

const endpointCache = new Map<string, string>();

/**
 * Reads end_session_endpoint from the issuer's discovery document. Returns null when it is
 * missing or points at another origin than the issuer, so the caller signs out locally only.
 */
export async function discoverEndSession(issuer: string, fetchImpl: typeof fetch = fetch): Promise<string | null> {
  const base = issuer.replace(/\/$/, "");
  const cached = endpointCache.get(base);
  if (cached) return cached;

  let doc: { end_session_endpoint?: unknown } | null;
  try {
    const res = await fetchImpl(`${base}/.well-known/openid-configuration`, {
      cache: "no-store",
      signal: AbortSignal.timeout(5_000),
    });
    if (!res.ok) return null;
    doc = (await res.json().catch(() => null)) as { end_session_endpoint?: unknown } | null;
  } catch {
    return null;
  }
  if (typeof doc?.end_session_endpoint !== "string") return null;

  let endpoint: URL;
  try {
    endpoint = new URL(doc.end_session_endpoint);
  } catch {
    return null;
  }
  // A poisoned or misconfigured discovery document must not send the browser to another host.
  if (endpoint.origin !== new URL(base).origin) return null;

  endpointCache.set(base, endpoint.toString());
  return endpoint.toString();
}

/** The app's own origin, used as post_logout_redirect_uri. Null when AUTH_URL is unset or invalid. */
export function postLogoutRedirectUri(authUrl: string | undefined): string | null {
  if (!authUrl) return null;
  try {
    return `${new URL(authUrl).origin}/`;
  } catch {
    return null;
  }
}

export function buildEndSessionUrl(params: {
  endpoint: string;
  clientId: string;
  postLogoutRedirectUri: string;
  idToken?: string;
}): string {
  const url = new URL(params.endpoint);
  url.searchParams.set("client_id", params.clientId);
  url.searchParams.set("post_logout_redirect_uri", params.postLogoutRedirectUri);
  // Without the hint Keycloak asks the user to confirm the logout. Sessions from before this change have no id token.
  if (params.idToken) url.searchParams.set("id_token_hint", params.idToken);
  return url.toString();
}
