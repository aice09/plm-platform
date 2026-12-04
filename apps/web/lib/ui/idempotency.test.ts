import { describe, expect, it } from "vitest";
import { newIdempotencyKey, shouldRotateKey } from "@/lib/ui/idempotency";

const fail = (status?: number) => ({ ok: false as const, error: { status } });

describe("newIdempotencyKey", () => {
  it("returns a 32-character hex key that differs between calls", () => {
    const a = newIdempotencyKey();
    expect(a).toMatch(/^[0-9a-f]{32}$/);
    expect(newIdempotencyKey()).not.toBe(a);
  });
});

describe("shouldRotateKey", () => {
  it("rotates after success", () => {
    expect(shouldRotateKey({ ok: true, data: {} })).toBe(true);
  });

  it("rotates after 4xx responses (the API replays them, so a stale error would stick)", () => {
    for (const status of [400, 403, 404, 409, 422, 423]) {
      expect(shouldRotateKey(fail(status)), String(status)).toBe(true);
    }
  });

  it("keeps the key after 5xx responses, which the API does not store", () => {
    for (const status of [500, 502, 503]) {
      expect(shouldRotateKey(fail(status)), String(status)).toBe(false);
    }
  });

  it("keeps the key after a network error or timeout (no HTTP status)", () => {
    expect(shouldRotateKey(fail(undefined))).toBe(false);
  });
});
