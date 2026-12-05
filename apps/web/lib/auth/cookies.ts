// Session cookie settings, shared by the Auth.js config (auth.ts) and the server-side token
// reader (session.ts). Both must use the same name: Auth.js uses the cookie name as the JWE salt.

export interface SessionCookie {
  name: string;
  options: {
    httpOnly: true;
    sameSite: "lax";
    path: "/";
    secure: boolean;
  };
}

/** https AUTH_URL gets the __Host- prefix (requires Secure, Path=/, no Domain). Plain http keeps dev working. */
export function sessionCookie(authUrl: string | undefined): SessionCookie {
  const secure = (authUrl ?? "").startsWith("https://");
  return {
    name: `${secure ? "__Host-" : ""}authjs.session-token`,
    // Lax, not Strict: the Keycloak redirect back to the app is cross-site, and Strict would
    // drop the cookie on that landing request.
    options: { httpOnly: true, sameSite: "lax", path: "/", secure },
  };
}
