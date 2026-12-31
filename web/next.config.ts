import type { NextConfig } from "next";
import path from "node:path";

// Monorepo root: the PWA imports ../contracts/categorias.json (shared with Go and Python).
const raiz = path.resolve(process.cwd(), "..");

// Same origin in production: the PWA proxies the Go API and the qr-service,
// so the browser never needs CORS and the token never leaves this origin.
const alvo = (v: string | undefined): string | undefined => v?.trim().replace(/\/+$/, "") || undefined;

const cabecalhos = [
  { key: "X-Content-Type-Options", value: "nosniff" },
  { key: "Referrer-Policy", value: "no-referrer" },
  { key: "X-Frame-Options", value: "DENY" },
  { key: "Permissions-Policy", value: "camera=(self), microphone=(), geolocation=()" },
];

const config: NextConfig = {
  reactStrictMode: true,
  // the e2e build goes to its own folder so it never replaces the real build
  distDir: process.env.NEXT_DIST_DIR?.trim() || ".next",
  turbopack: { root: raiz },
  outputFileTracingRoot: raiz,
  poweredByHeader: false,
  async headers() {
    return [
      { source: "/:path*", headers: cabecalhos },
      { source: "/sw.js", headers: [{ key: "Cache-Control", value: "no-cache" }] },
    ];
  },
  async rewrites() {
    const api = alvo(process.env.API_PROXY_TARGET);
    const qr = alvo(process.env.QR_PROXY_TARGET);
    return [
      ...(api
        ? [
            { source: "/api/v1/:path*", destination: `${api}/api/v1/:path*` },
            { source: "/captures/:path*", destination: `${api}/captures/:path*` },
            { source: "/health", destination: `${api}/health` },
          ]
        : []),
      ...(qr ? [{ source: "/qr/:path*", destination: `${qr}/qr/:path*` }] : []),
    ];
  },
};

export default config;
