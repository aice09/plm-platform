import { NextResponse } from "next/server";

// Liveness only: no auth and no dependency checks, so probes never depend on Keycloak or the API.
export function GET() {
  return NextResponse.json({ status: "ok" }, { headers: { "Cache-Control": "no-store" } });
}
