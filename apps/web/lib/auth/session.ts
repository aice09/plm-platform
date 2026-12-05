import "server-only";
import { headers } from "next/headers";
import { redirect } from "next/navigation";
import { getToken } from "next-auth/jwt";
import { sessionCookie } from "@/lib/auth/cookies";
import type { AuthToken } from "@/lib/auth/token";

/** The decrypted session token, server-side only. Null when there is no session secret or cookie. */
export async function getSessionToken(): Promise<AuthToken | null> {
  const secret = process.env.AUTH_SECRET;
  if (!secret) return null;
  // getToken reassembles chunked session cookies (Keycloak tokens can push the JWE past 4 KB).
  const { name } = sessionCookie(process.env.AUTH_URL);
  return (await getToken({
    req: { headers: await headers() },
    secret,
    cookieName: name,
    secureCookie: name.startsWith("__Host-"),
  })) as AuthToken | null;
}

/** Reads the Keycloak access token from the encrypted session cookie. Never sent to the browser. */
export async function getAccessToken(): Promise<string | null> {
  const token = await getSessionToken();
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
