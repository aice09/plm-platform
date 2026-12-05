import { describe, expect, it, vi } from "vitest";
import { buildEndSessionUrl, discoverEndSession, postLogoutRedirectUri } from "@/lib/auth/logout";

const ISSUER = "https://keycloak.example.org/realms/plm";
const ENDPOINT = "https://keycloak.example.org/realms/plm/protocol/openid-connect/logout";

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

describe("discoverEndSession", () => {
  it("reads end_session_endpoint from the discovery document of the issuer", async () => {
    const fetchImpl = vi.fn(async () => json({ end_session_endpoint: ENDPOINT }));
    const out = await discoverEndSession(`${ISSUER}/`, fetchImpl as unknown as typeof fetch);
    const [url] = fetchImpl.mock.calls[0] as unknown as [string];
    expect(url).toBe(`${ISSUER}/.well-known/openid-configuration`);
    expect(out).toBe(ENDPOINT);
  });

  it("returns null when discovery fails", async () => {
    const fetchImpl = vi.fn(async () => json({}, 503));
    expect(await discoverEndSession("https://keycloak.example.org/realms/other", fetchImpl as unknown as typeof fetch)).toBeNull();
  });

  it("returns null when the network call throws", async () => {
    const fetchImpl = vi.fn(async () => {
      throw new TypeError("network down");
    });
    expect(await discoverEndSession("https://keycloak.example.org/realms/net", fetchImpl as unknown as typeof fetch)).toBeNull();
  });

  it("returns null when the document has no end_session_endpoint", async () => {
    const fetchImpl = vi.fn(async () => json({ issuer: ISSUER }));
    expect(await discoverEndSession("https://keycloak.example.org/realms/none", fetchImpl as unknown as typeof fetch)).toBeNull();
  });

  it("refuses an end_session_endpoint on another origin than the issuer", async () => {
    const fetchImpl = vi.fn(async () => json({ end_session_endpoint: "https://evil.example.net/logout" }));
    expect(await discoverEndSession("https://keycloak.example.org/realms/cross", fetchImpl as unknown as typeof fetch)).toBeNull();
  });
});

describe("postLogoutRedirectUri", () => {
  it("is the origin of AUTH_URL with a trailing slash, dropping any path", () => {
    expect(postLogoutRedirectUri("https://plm.example.org/some/path")).toBe("https://plm.example.org/");
  });

  it("is null when AUTH_URL is unset or invalid", () => {
    expect(postLogoutRedirectUri(undefined)).toBeNull();
    expect(postLogoutRedirectUri("not a url")).toBeNull();
  });
});

describe("buildEndSessionUrl", () => {
  it("includes id_token_hint, client_id and the encoded post-logout redirect", () => {
    const url = new URL(
      buildEndSessionUrl({
        endpoint: ENDPOINT,
        clientId: "plm-web",
        postLogoutRedirectUri: "https://plm.example.org/",
        idToken: "eyJ.id.token",
      }),
    );
    expect(url.origin + url.pathname).toBe(ENDPOINT);
    expect(url.searchParams.get("id_token_hint")).toBe("eyJ.id.token");
    expect(url.searchParams.get("client_id")).toBe("plm-web");
    expect(url.searchParams.get("post_logout_redirect_uri")).toBe("https://plm.example.org/");
  });

  it("omits id_token_hint when the session has no id token", () => {
    const url = new URL(
      buildEndSessionUrl({ endpoint: ENDPOINT, clientId: "plm-web", postLogoutRedirectUri: "https://plm.example.org/" }),
    );
    expect(url.searchParams.has("id_token_hint")).toBe(false);
    expect(url.searchParams.get("client_id")).toBe("plm-web");
  });
});
