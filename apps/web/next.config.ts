import path from "node:path";
import type { NextConfig } from "next";

// Security headers that do not depend on the request. The CSP (with a per-request
// script nonce) is set in proxy.ts because it needs the nonce.
const securityHeaders = [
  { key: "X-Content-Type-Options", value: "nosniff" },
  { key: "X-Frame-Options", value: "DENY" },
  { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
  { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=(), payment=()" },
];

const nextConfig: NextConfig = {
  output: "standalone",
  // Keep tracing rooted at this app so the standalone output is flat (server.js at .next/standalone/).
  outputFileTracingRoot: path.join(process.cwd()),
  poweredByHeader: false,
  reactStrictMode: true,
  turbopack: { root: path.join(process.cwd()) },
  async headers() {
    return [{ source: "/:path*", headers: securityHeaders }];
  },
};

export default nextConfig;
