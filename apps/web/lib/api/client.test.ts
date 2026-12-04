import { describe, expect, it, vi } from "vitest";
import { ApiError, apiRequest, buildUrl } from "@/lib/api/client";

const BASE = "https://plm.example.internal";

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

describe("buildUrl", () => {
  it("joins the base and drops empty query values", () => {
    expect(buildUrl(BASE, "/v1/projects", { q: "orion", status: "", cursor: undefined, limit: 25 })).toBe(
      `${BASE}/v1/projects?q=orion&limit=25`,
    );
  });
});

describe("apiRequest", () => {
  it("sends the bearer token, quoted If-Match and a JSON body, then parses the response", async () => {
    const fetchMock = vi.fn(async () => jsonResponse(200, { id: "p1", version: 4 }));
    const out = await apiRequest<{ id: string; version: number }>(
      BASE,
      "/v1/projects/p1/hold",
      { method: "POST", token: "tok-123", ifMatch: 4, body: { reason: "audit" } },
      fetchMock as unknown as typeof fetch,
    );

    expect(out).toEqual({ id: "p1", version: 4 });
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe(`${BASE}/v1/projects/p1/hold`);
    expect(init.method).toBe("POST");
    const headers = init.headers as Record<string, string>;
    expect(headers.Authorization).toBe("Bearer tok-123");
    expect(headers["If-Match"]).toBe('"4"');
    expect(headers["Content-Type"]).toBe("application/json");
    expect(init.body).toBe(JSON.stringify({ reason: "audit" }));
  });

  it("omits the body and content type when there is no body", async () => {
    const fetchMock = vi.fn(async () => jsonResponse(200, {}));
    await apiRequest(BASE, "/v1/projects/p1/activate", { method: "POST", token: "t" }, fetchMock as unknown as typeof fetch);
    const [, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(init.body).toBeUndefined();
    expect((init.headers as Record<string, string>)["Content-Type"]).toBeUndefined();
  });

  it("turns the API error envelope into an ApiError with the message verbatim and the correlation id", async () => {
    const message = "the initiator cannot decide their own proposal";
    const fetchMock = vi.fn(async () =>
      jsonResponse(403, { error: { code: "forbidden", message, correlation_id: "c-42" } }),
    );
    const err = await apiRequest(BASE, "/v1/approvals/a1/decision", { method: "POST", token: "t" }, fetchMock as unknown as typeof fetch).catch(
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(403);
    expect(apiErr.code).toBe("forbidden");
    expect(apiErr.message).toBe(message);
    expect(apiErr.correlationId).toBe("c-42");
  });

  it("uses a generic message for non-JSON failures such as a proxy error page", async () => {
    const fetchMock = vi.fn(async () => new Response("<html>bad gateway</html>", { status: 502 }));
    const err = (await apiRequest(BASE, "/v1/me", { token: "t" }, fetchMock as unknown as typeof fetch).catch((e: unknown) => e)) as ApiError;
    expect(err).toBeInstanceOf(ApiError);
    expect(err.status).toBe(502);
    expect(err.code).toBe("http_error");
    expect(err.message).toBe("The PLM service failed. Try again shortly.");
    expect(err.message).not.toContain("<html>");
  });

  it("reports an unreachable API as dependency_unavailable", async () => {
    const fetchMock = vi.fn(async () => {
      throw new TypeError("fetch failed");
    });
    const err = (await apiRequest(BASE, "/v1/me", { token: "t" }, fetchMock as unknown as typeof fetch).catch((e: unknown) => e)) as ApiError;
    expect(err.status).toBe(503);
    expect(err.code).toBe("dependency_unavailable");
  });

  it("returns undefined for 204 No Content", async () => {
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    await expect(apiRequest(BASE, "/v1/x", { method: "DELETE", token: "t" }, fetchMock as unknown as typeof fetch)).resolves.toBeUndefined();
  });
});
