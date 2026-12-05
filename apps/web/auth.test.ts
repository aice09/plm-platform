import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// Captures the config that auth.ts passes to NextAuth, so the cookie and callback wiring can be checked.
type JwtCallback = (args: {
  token: Record<string, unknown>;
  account?: Record<string, unknown> | null;
}) => Promise<Record<string, unknown>>;
interface CapturedConfig {
  cookies: { sessionToken: unknown };
  callbacks: { jwt: JwtCallback };
}

const captured = vi.hoisted(() => ({ config: undefined as undefined | CapturedConfig }));

function jwtCallback(): JwtCallback {
  if (!captured.config) throw new Error("auth.ts did not call NextAuth");
  return captured.config.callbacks.jwt;
}

vi.mock("next-auth", () => ({
  default: (config: unknown) => {
    captured.config = config as CapturedConfig;
    return { handlers: {}, auth: () => null, signIn: () => null, signOut: () => null };
  },
}));
vi.mock("next-auth/providers/keycloak", () => ({ default: { id: "keycloak" } }));

const ISSUER = "https://keycloak.example.org/realms/plm";

describe("auth config", () => {
  beforeEach(async () => {
    vi.stubEnv("AUTH_URL", "https://plm.example.org");
    vi.stubEnv("AUTH_KEYCLOAK_ISSUER", ISSUER);
    vi.stubEnv("AUTH_KEYCLOAK_ID", "plm-web");
    vi.stubEnv("AUTH_KEYCLOAK_SECRET", "s3cret");
    vi.resetModules();
    await import("@/auth");
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  it("sets the session cookie to the __Host- prefixed, HttpOnly, Secure, Lax form on https", () => {
    expect(captured.config?.cookies.sessionToken).toEqual({
      name: "__Host-authjs.session-token",
      options: { httpOnly: true, sameSite: "lax", path: "/", secure: true },
    });
  });

  it("stores the Keycloak id token at sign-in, for the logout hint", async () => {
    const jwt = jwtCallback();
    const out = await jwt({
      token: {},
      account: { access_token: "a1", refresh_token: "r1", id_token: "id1", expires_at: 2_000_000_000 },
    });
    expect(out).toMatchObject({ accessToken: "a1", refreshToken: "r1", idToken: "id1", expiresAt: 2_000_000_000_000 });
  });

  it("rotates the refresh token and id token when the token is refreshed", async () => {
    const fetchImpl = vi.fn(async () =>
      new Response(
        JSON.stringify({ access_token: "a2", refresh_token: "r2", id_token: "id2", expires_in: 300 }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );
    vi.stubGlobal("fetch", fetchImpl);
    const jwt = jwtCallback();
    const out = await jwt({
      token: { accessToken: "a1", refreshToken: "r1", idToken: "id1", expiresAt: Date.now() - 1 },
      account: undefined,
    });
    expect(fetchImpl).toHaveBeenCalledTimes(1);
    expect(out).toMatchObject({ accessToken: "a2", refreshToken: "r2", idToken: "id2" });
  });

  it("marks the token as failed when the refresh is rejected, so the next request forces sign-in", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("{}", { status: 400 })));
    const jwt = jwtCallback();
    const out = await jwt({
      token: { accessToken: "a1", refreshToken: "r1", expiresAt: Date.now() - 1 },
      account: undefined,
    });
    expect(out.error).toBe("RefreshAccessTokenError");
    expect(out.accessToken).toBeUndefined();
  });
});
