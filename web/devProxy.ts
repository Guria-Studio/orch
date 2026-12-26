// The dev server's proxy to the dashboard (vite.config.ts server.proxy).
//
// The proxy runs with changeOrigin, so the dashboard sees Host
// 127.0.0.1:7420. Its operator writes also check the browser's Origin against
// that Host (internal/dashboard sameOriginLocal): the page's own Origin,
// http://localhost:5173, would fail it and every write would be a 403.
// proxiedOrigin forwards the dev server's own origin as the dashboard's, and
// only that one: a page on another site or another local port keeps the
// Origin its browser sent, and the dashboard refuses it exactly as it would
// without the proxy. What the browser sees does not change.
import type { ProxyOptions } from 'vite'

// The dashboard `pnpm dev` proxies to.
export const DASHBOARD = 'http://127.0.0.1:7420'

// The server.proxy key (a RegExp to Vite: it starts with ^) of what the page asks
// of a project when the dashboard is a portfolio: the same routes, under
// /p/<id> (src/lib/base.ts).
export const PROJECT_ROUTES = '^/p/[^/]+/(api|stakeholder)/'

// A browser Origin: a scheme and a host, nothing after.
const ORIGIN = /^https?:\/\/([^/?#@\s]+)$/i

// proxiedOrigin is the Origin the proxy forwards for a request the browser
// sent with `origin` to the dev server at `host` (its Host header): `target`
// when `origin` is the dev server's own, `origin` unchanged otherwise.
export function proxiedOrigin(origin: string | undefined, host: string | undefined, target: string): string | undefined {
  if (origin === undefined || !host) return origin
  const m = ORIGIN.exec(origin)
  if (!m || m[1].toLowerCase() !== host.toLowerCase()) return origin
  return new URL(target).origin
}

// dashboardProxy is one server.proxy entry to the dashboard: the Origin
// rewrite above, and (for the event streams) headers flushed at once, since
// Node holds a proxied response's headers until the first body byte and the
// stream sends none until something happens — the page would sit on
// "Connecting…".
export function dashboardProxy(target = DASHBOARD): ProxyOptions {
  return {
    target,
    changeOrigin: true,
    configure: (proxy) => {
      proxy.on('proxyReq', (proxyReq, req) => {
        const sent = req.headers.origin
        const origin = proxiedOrigin(sent, req.headers.host, target)
        if (origin !== undefined && origin !== sent) proxyReq.setHeader('origin', origin)
      })
      proxy.on('proxyRes', (proxyRes, _req, res) => {
        if (String(proxyRes.headers['content-type'] ?? '').startsWith('text/event-stream')) res.flushHeaders()
      })
    },
  }
}
