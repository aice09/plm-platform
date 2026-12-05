import NextAuth from "next-auth";
import Keycloak from "next-auth/providers/keycloak";
import { sessionCookie } from "@/lib/auth/cookies";
import { ensureFreshToken, type AuthToken } from "@/lib/auth/token";

const refreshCfg = () => ({
  issuer: process.env.AUTH_KEYCLOAK_ISSUER ?? "",
  clientId: process.env.AUTH_KEYCLOAK_ID ?? "",
  clientSecret: process.env.AUTH_KEYCLOAK_SECRET ?? "",
});

export const { handlers, auth, signIn, signOut } = NextAuth({
  providers: [Keycloak],
  session: { strategy: "jwt" },
  pages: { signIn: "/signin" },
  cookies: { sessionToken: sessionCookie(process.env.AUTH_URL) },
  callbacks: {
    async jwt({ token, account }) {
      if (account?.access_token) {
        const next: AuthToken = {
          ...token,
          accessToken: account.access_token,
          refreshToken: account.refresh_token,
          idToken: account.id_token,
          expiresAt: account.expires_at ? account.expires_at * 1000 : Date.now() + 5 * 60_000,
          error: undefined,
        };
        return next;
      }
      return ensureFreshToken(token as AuthToken, refreshCfg());
    },
    // The browser only learns whether the session is usable. The access token stays in
    // the encrypted JWT cookie and is read server-side by lib/auth/session.ts.
    async session({ session, token }) {
      return { ...session, error: token.error as "RefreshAccessTokenError" | undefined, user: { name: session.user?.name, email: session.user?.email } };
    },
  },
});
