import "server-only";
import { headers } from "next/headers";
import { redirect } from "next/navigation";
import { getToken } from "next-auth/jwt";
import type { AuthToken } from "@/lib/auth/token";

/** Reads the Keycloak access token from the encrypted session cookie. Never sent to the browser. */
export async function getAccessToken(): Promise<string | null> {
  const secret = process.env.AUTH_SECRET;
  if (!secret) return null;
  // getToken reassembles chunked session cookies (Keycloak tokens can push the JWE past 4 KB).
  // The __Secure- cookie prefix is used when AUTH_URL is https, matching Auth.js.
  const token = (await getToken({
    req: { headers: await headers() },
    secret,
    secureCookie: (process.env.AUTH_URL ?? "").startsWith("https://"),
  })) as AuthToken | null;
  if (!token?.accessToken || token.error) return null;
  // The proxy refreshes tokens before they expire; an expired one means sign in again.
  if (token.expiresAt !== undefined && Date.now() >= token.expiresAt) return null;
  return token.accessToken;
}

/** For pages and actions: forces sign-in when there is no usable token. */
export async function requireAccessToken(): Promise<string> {
  const token = await getAccessToken();
  if (!token) redirect("/signin");
  return token;
}
