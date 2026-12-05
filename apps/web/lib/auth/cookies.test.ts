import { describe, expect, it } from "vitest";
import { sessionCookie } from "@/lib/auth/cookies";

describe("sessionCookie", () => {
  it("uses the __Host- prefix with Secure, HttpOnly, Lax and Path=/ for an https AUTH_URL", () => {
    expect(sessionCookie("https://plm.example.org")).toEqual({
      name: "__Host-authjs.session-token",
      options: { httpOnly: true, sameSite: "lax", path: "/", secure: true },
    });
  });

  it("keeps the plain name and no Secure flag for an http AUTH_URL (local development)", () => {
    expect(sessionCookie("http://localhost:3000")).toEqual({
      name: "authjs.session-token",
      options: { httpOnly: true, sameSite: "lax", path: "/", secure: false },
    });
  });

  it("falls back to the plain name when AUTH_URL is unset", () => {
    expect(sessionCookie(undefined).name).toBe("authjs.session-token");
    expect(sessionCookie(undefined).options.secure).toBe(false);
  });
});
