import { fileURLToPath } from "node:url";

// Static export: `NEXT_EXPORT=1 next build` outputs a pure static directory to web/out,
// ready to drop directly into an nginx web root. In development (`next dev`), leave it unset
// to keep the /api reverse proxy and hot module replacement.
const isExport = process.env.NEXT_EXPORT === "1";
// Vercel demo: entire site runs in mock mode with no backend or /api reverse proxy needed.
const isMock = process.env.NEXT_PUBLIC_MOCK === "1";

/** @type {import('next').NextConfig} */
const nextConfig = {
  // Prevent parent-directory lockfiles from affecting root inference and asset path generation.
  turbopack: { root: fileURLToPath(new URL(".", import.meta.url)) },
  reactCompiler: true,
  // Allow LAN IP access to dev assets (HMR); adjust as needed.
  // In dev mode, allow any IPv4 origin to access /_next/* and HMR (resilient to LAN IP changes).
  // Note: Next.js disallows bare "*" for security; segmented wildcards like "*.*.*.*" match any IPv4.
  allowedDevOrigins: ["*.*.*.*"],
  compiler: {
    removeConsole: process.env.NODE_ENV === "production",
  },
  ...(isExport
    ? {
        // Pure static export: no Node runtime, unoptimized images, emits <route>/index.html per route.
        output: "export",
        images: { unoptimized: true },
        trailingSlash: true,
      }
    : isMock
      ? {
          // Vercel mock demo: no backend, so no /api reverse proxy is needed.
          images: { unoptimized: true },
        }
      : {
          // Development: reverse proxy /api/* to the Go backend (default :8787, override via AUTOPENTEST_API).
          async rewrites() {
            const backend = process.env.AUTOPENTEST_API ?? "http://localhost:8787";
            return [{ source: "/api/:path*", destination: `${backend}/api/:path*` }];
          },
        }),
};

export default nextConfig;
