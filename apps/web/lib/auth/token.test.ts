import { describe, expect, it, vi } from "vitest";
import { ensureFreshToken, needsRefresh, refreshAccessToken, REFRESH_SKEW_MS, type AuthToken } from "@/lib/auth/token";

const ISSUER = "https://keycloak.example.internal/realms/plm";
const NOW = 1_700_000_000_000;
const cfg = (fetchImpl: typeof fetch) => ({
  issuer: `${ISSUER}/`,
  clientId: "plm-web",
  clientSecret: "s3cret",
  fetchImpl,
  now: () => NOW,
});

const fresh: AuthToken = { accessToken: "old-access", refreshToken: "old-refresh", expiresAt: NOW + 10 * 60_000 };

function tokenResponse(body: Record<string, unknown>, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

describe("needsRefresh", () => {
  it("is false while the token is comfortably valid", () => {
    expect(needsRefresh(fresh, NOW)).toBe(false);
  });

  it("is true inside the skew window before expiry", () => {
    expect(needsRefresh({ ...fresh, expiresAt: NOW + REFRESH_SKEW_MS - 1 }, NOW)).toBe(true);
  });

  it("is true when there is no access token", () => {
    expect(needsRefresh({ refreshToken: "r" }, NOW)).toBe(true);
  });
});

describe("refreshAccessToken", () => {
  it("exchanges the refresh token at the Keycloak token endpoint and stores the new access token and expiry", async () => {
    const fetchImpl = vi.fn(async () => tokenResponse({ access_token: "new-access", refresh_token: "new-refresh", expires_in: 300 }));
    const out = await refreshAccessToken({ ...fresh, expiresAt: NOW - 1 }, cfg(fetchImpl as unknown as typeof fetch));

    const [url, init] = fetchImpl.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe(`${ISSUER}/protocol/openid-connect/token`);
    const body = new URLSearchParams(String(init.body));
    expect(body.get("grant_type")).toBe("refresh_token");
    expect(body.get("refresh_token")).toBe("old-refresh");
    expect(body.get("client_id")).toBe("plm-web");
    expect(out.accessToken).toBe("new-access");
    expect(out.refreshToken).toBe("new-refresh");
    expect(out.expiresAt).toBe(NOW + 300_000);
    expect(out.error).toBeUndefined();
  });

  it("keeps the previous refresh token when Keycloak does not rotate it", async () => {
    const fetchImpl = vi.fn(async () => tokenResponse({ access_token: "a2", expires_in: 60 }));
    const out = await refreshAccessToken({ ...fresh }, cfg(fetchImpl as unknown as typeof fetch));
    expect(out.refreshToken).toBe("old-refresh");
  });

  it("flags RefreshAccessTokenError and drops the access token when Keycloak rejects the refresh", async () => {
    const fetchImpl = vi.fn(async () => tokenResponse({ error: "invalid_grant" }, 400));
    const out = await refreshAccessToken({ ...fresh }, cfg(fetchImpl as unknown as typeof fetch));
    expect(out.error).toBe("RefreshAccessTokenError");
    expect(out.accessToken).toBeUndefined();
    expect(out.expiresAt).toBeUndefined();
  });

  it("flags an error on network failure", async () => {
    const fetchImpl = vi.fn(async () => {
      throw new TypeError("network down");
    });
    const out = await refreshAccessToken({ ...fresh }, cfg(fetchImpl as unknown as typeof fetch));
    expect(out.error).toBe("RefreshAccessTokenError");
  });

  it("flags an error without calling Keycloak when there is no refresh token", async () => {
    const fetchImpl = vi.fn();
    const out = await refreshAccessToken({ accessToken: "a" }, cfg(fetchImpl as unknown as typeof fetch));
    expect(fetchImpl).not.toHaveBeenCalled();
    expect(out.error).toBe("RefreshAccessTokenError");
  });

  it("treats a success response without an access token as a failure", async () => {
    const fetchImpl = vi.fn(async () => tokenResponse({ expires_in: 60 }));
    const out = await refreshAccessToken({ ...fresh }, cfg(fetchImpl as unknown as typeof fetch));
    expect(out.error).toBe("RefreshAccessTokenError");
  });
});

describe("ensureFreshToken", () => {
  it("returns the same token without calling Keycloak while it is fresh", async () => {
    const fetchImpl = vi.fn();
    const token = { ...fresh };
    const out = await ensureFreshToken(token, cfg(fetchImpl as unknown as typeof fetch));
    expect(out).toBe(token);
    expect(fetchImpl).not.toHaveBeenCalled();
  });

  it("refreshes a token that is about to expire", async () => {
    const fetchImpl = vi.fn(async () => tokenResponse({ access_token: "fresh", expires_in: 300 }));
    const out = await ensureFreshToken({ ...fresh, expiresAt: NOW + 1000 }, cfg(fetchImpl as unknown as typeof fetch));
    expect(fetchImpl).toHaveBeenCalledTimes(1);
    expect(out.accessToken).toBe("fresh");
  });

  it("does not retry a token already marked as failed", async () => {
    const fetchImpl = vi.fn();
    const out = await ensureFreshToken({ error: "RefreshAccessTokenError" }, cfg(fetchImpl as unknown as typeof fetch));
    expect(fetchImpl).not.toHaveBeenCalled();
    expect(out.error).toBe("RefreshAccessTokenError");
  });
});
