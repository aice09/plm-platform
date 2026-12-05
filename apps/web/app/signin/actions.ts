"use server";

import { redirect } from "next/navigation";
import { signIn, signOut } from "@/auth";
import { getSessionToken } from "@/lib/auth/session";
import { buildEndSessionUrl, discoverEndSession, postLogoutRedirectUri } from "@/lib/auth/logout";

export async function signInAction(): Promise<void> {
  await signIn("keycloak", { redirectTo: "/" });
}

/** Ends the app session, then the Keycloak session. Falls back to a local sign-out only. */
export async function signOutAction(): Promise<void> {
  const session = await getSessionToken();
  await signOut({ redirect: false });

  const issuer = process.env.AUTH_KEYCLOAK_ISSUER;
  const clientId = process.env.AUTH_KEYCLOAK_ID;
  const landing = postLogoutRedirectUri(process.env.AUTH_URL);
  const endpoint = issuer && clientId && landing ? await discoverEndSession(issuer) : null;

  const next = endpoint && clientId && landing
    ? buildEndSessionUrl({ endpoint, clientId, postLogoutRedirectUri: landing, idToken: session?.idToken })
    : "/signin";
  // redirect() throws to end the action, so it stays outside any try block.
  redirect(next);
}
