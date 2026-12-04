import { NextResponse } from "next/server";
import { auth } from "@/auth";

// Runs before every page. It refreshes the session cookie (auth() saves the refreshed
// JWT on the response), forces sign-in when there is no usable session, and sets a
// per-request CSP with a script nonce.
const PUBLIC_PATHS = new Set(["/signin"]);

function contentSecurityPolicy(nonce: string): string {
  const dev = process.env.NODE_ENV !== "production";
  const issuerOrigin = (() => {
    try {
      return new URL(process.env.AUTH_KEYCLOAK_ISSUER ?? "").origin;
    } catch {
      return "";
    }
  })();
  return [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${dev ? " 'unsafe-eval'" : ""}`,
    // Radix and sonner set inline style attributes; scripts are nonce-only.
    "style-src 'self' 'unsafe-inline'",
    "img-src 'self' data:",
    "font-src 'self'",
    `connect-src 'self'${dev ? " ws:" : ""}`,
    "object-src 'none'",
    "base-uri 'self'",
    // Sign-in redirects to Keycloak after a form POST, so the issuer must be allowed here.
    `form-action 'self'${issuerOrigin ? ` ${issuerOrigin}` : ""}`,
    "frame-ancestors 'none'",
  ].join("; ");
}

export default auth((req) => {
  const { pathname, search } = req.nextUrl;
  const nonce = Buffer.from(crypto.getRandomValues(new Uint8Array(16))).toString("base64");
  const policy = contentSecurityPolicy(nonce);

  if (!PUBLIC_PATHS.has(pathname) && (!req.auth || req.auth.error)) {
    const url = new URL("/signin", req.nextUrl.origin);
    url.searchParams.set("callbackUrl", pathname + search);
    const res = NextResponse.redirect(url);
    res.headers.set("Content-Security-Policy", policy);
    return res;
  }

  const requestHeaders = new Headers(req.headers);
  requestHeaders.set("x-nonce", nonce);
  requestHeaders.set("Content-Security-Policy", policy);
  const res = NextResponse.next({ request: { headers: requestHeaders } });
  res.headers.set("Content-Security-Policy", policy);
  return res;
});

export const config = {
  matcher: ["/((?!api/auth|api/health|_next/static|_next/image|favicon.ico).*)"],
};
