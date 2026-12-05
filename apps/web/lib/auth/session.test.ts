import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({ getToken: vi.fn(), redirect: vi.fn() }));

vi.mock("next-auth/jwt", () => ({ getToken: mocks.getToken }));
vi.mock("next/headers", () => ({ headers: async () => new Headers() }));
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    mocks.redirect(url);
    throw new Error("NEXT_REDIRECT");
  },
}));

import { getAccessToken, requireAccessToken } from "@/lib/auth/session";

describe("session token reader", () => {
  beforeEach(() => {
    vi.stubEnv("AUTH_SECRET", "x".repeat(32));
    vi.stubEnv("AUTH_URL", "https://plm.example.org");
    mocks.getToken.mockReset();
    mocks.redirect.mockReset();
  });

  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("reads the cookie under the same name the Auth.js config writes", async () => {
    mocks.getToken.mockResolvedValue({ accessToken: "a", expiresAt: Date.now() + 60_000 });
    await getAccessToken();
    expect(mocks.getToken).toHaveBeenCalledWith(
      expect.objectContaining({ cookieName: "__Host-authjs.session-token", secureCookie: true }),
    );
  });

  it("returns the access token while it is valid", async () => {
    mocks.getToken.mockResolvedValue({ accessToken: "a", expiresAt: Date.now() + 60_000 });
    expect(await getAccessToken()).toBe("a");
  });

  it("returns null after a refresh failure, so the caller cannot use the stale token", async () => {
    mocks.getToken.mockResolvedValue({ accessToken: "stale", expiresAt: Date.now() + 60_000, error: "RefreshAccessTokenError" });
    expect(await getAccessToken()).toBeNull();
  });

  it("requireAccessToken sends the user to sign-in after a refresh failure", async () => {
    mocks.getToken.mockResolvedValue({ error: "RefreshAccessTokenError", refreshToken: "r" });
    await expect(requireAccessToken()).rejects.toThrow("NEXT_REDIRECT");
    expect(mocks.redirect).toHaveBeenCalledWith("/signin");
  });
});
