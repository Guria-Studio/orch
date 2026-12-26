// @vitest-environment node
import http from 'node:http'
import type { AddressInfo } from 'node:net'
import { createServer } from 'vite'
import { describe, expect, it } from 'vitest'
import { DASHBOARD, dashboardProxy, proxiedOrigin } from './devProxy'
import config from './vite.config'

// The dev server proxies /api to the dashboard with changeOrigin, so the
// dashboard sees Host 127.0.0.1:7420; the page's own Origin
// (http://localhost:5173) then fails its same-origin check and every operator
// write is a 403. proxiedOrigin turns the dev server's own origin into the
// dashboard's and leaves every other one as the browser sent it, so a page on
// another site or port is still refused by the dashboard.
describe('proxiedOrigin', () => {
  it("rewrites the dev server's own origin to the dashboard's", () => {
    expect(proxiedOrigin('http://localhost:5173', 'localhost:5173', DASHBOARD)).toBe('http://127.0.0.1:7420')
    expect(proxiedOrigin('http://LOCALHOST:5173', 'localhost:5173', DASHBOARD)).toBe('http://127.0.0.1:7420')
    expect(proxiedOrigin('http://127.0.0.1:5173', '127.0.0.1:5173', DASHBOARD)).toBe('http://127.0.0.1:7420')
  })

  it('leaves a request with no Origin without one', () => {
    expect(proxiedOrigin(undefined, 'localhost:5173', DASHBOARD)).toBeUndefined()
  })

  it("keeps any other page's Origin, so the dashboard still refuses it", () => {
    for (const origin of [
      'http://evil.example',
      'http://localhost:3000',
      'http://127.0.0.1:5173', // the dev server under another name: not the page's Host
      'null',
      'http://localhost:5173/path',
      'http://user@localhost:5173',
    ]) {
      expect(proxiedOrigin(origin, 'localhost:5173', DASHBOARD)).toBe(origin)
    }
  })

  it('keeps the Origin when the request has no Host', () => {
    expect(proxiedOrigin('http://localhost:5173', undefined, DASHBOARD)).toBe('http://localhost:5173')
  })
})

// What `pnpm dev` hands to the dashboard, by vite.config.ts itself and Vite's
// rule: a key that starts with ^ is a RegExp, any other a prefix. Under a
// portfolio the page asks /p/<id>/api/…, the id as the browser spells it; the
// project's own pages stay the dev server's.
describe('server.proxy', () => {
  const keys = Object.keys(config({ command: 'serve', mode: 'development' }).server?.proxy ?? {})

  it.each([
    ['/api/tasks', true],
    ['/stakeholder/data.json', true],
    ['/work/list', false],
    ['/p/demo/api/tasks', true],
    ['/p/mi%20app/api/events/stream?task_id=T1', true],
    ['/p/R&D/stakeholder/data.json', true],
    ['/p/demo/', false],
    ['/p/demo/cost/budget', false],
    ['/p/demo/work/tasks/api/', false],
    ['/src/p/demo/api/x.ts', false],
  ])('%s goes to the dashboard: %s', (url, proxied) => {
    expect(keys.some((key) => (key.startsWith('^') ? new RegExp(key).test(url) : url.startsWith(key)))).toBe(proxied)
  })
})

// Through a real dev server: what a stand-in dashboard receives.
describe('dashboardProxy', () => {
  it("forwards the page's own Origin as the dashboard's and any other as sent", async () => {
    const seen: Array<{ origin?: string; host?: string }> = []
    const dashboard = http.createServer((req, res) => {
      seen.push({ origin: req.headers.origin, host: req.headers.host })
      res.end('{}')
    })
    await new Promise<void>((resolve) => dashboard.listen(0, '127.0.0.1', resolve))
    const target = `http://127.0.0.1:${(dashboard.address() as AddressInfo).port}`
    const vite = await createServer({
      configFile: false,
      logLevel: 'silent',
      server: { port: 0, host: '127.0.0.1', proxy: { '/api': dashboardProxy(target) } },
    })
    try {
      await vite.listen()
      const dev = `127.0.0.1:${(vite.httpServer!.address() as AddressInfo).port}`
      const post = (origin: string) =>
        new Promise<void>((resolve, reject) => {
          const req = http.request(
            { host: '127.0.0.1', port: dev.split(':')[1], path: '/api/task/T1/stop', method: 'POST', headers: { origin } },
            (res) => res.resume().on('end', resolve),
          )
          req.on('error', reject)
          req.end('{}')
        })
      await post(`http://${dev}`)
      await post('http://localhost:3000')
      expect(seen).toEqual([
        { origin: target, host: target.slice('http://'.length) },
        { origin: 'http://localhost:3000', host: target.slice('http://'.length) },
      ])
    } finally {
      await vite.close()
      dashboard.close()
    }
  })
})
