import "next-auth";

declare module "next-auth" {
  interface Session {
    /** Set when the access token could not be refreshed; the user must sign in again. */
    error?: "RefreshAccessTokenError";
  }
}
