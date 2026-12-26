import { afterEach, describe, expect, it, vi } from "vitest"
import { projectBase } from "@/lib/base"

describe("projectBase", () => {
  it.each([
    // One project's dashboard, and the portfolio's own page.
    ["/", ""],
    ["/work/list", ""],
    ["/login", ""],
    ["/p", ""],
    ["/p/", ""],
    ["/p//x", ""],
    ["/projects/demo/", ""],
    ["/work/p/demo/", ""],
    // A project of a portfolio.
    ["/p/demo/", "/p/demo"],
    ["/p/demo", "/p/demo"],
    ["/p/demo/cost/budget", "/p/demo"],
    ["/p/demo/p/other/", "/p/demo"],
    // The id stays as the browser spells it: decoded and encoded again it
    // would be another address for some of these.
    ["/p/mi%20app/work/list", "/p/mi%20app"],
    ["/p/caf%C3%A9/", "/p/caf%C3%A9"],
    ["/p/R%26D/", "/p/R%26D"],
    ["/p/R&D/", "/p/R&D"],
    ["/p/100%25/", "/p/100%25"],
    ["/p/50%2520off/", "/p/50%2520off"],
    ["/p/it's/", "/p/it's"],
  ])("%s is under %j", (pathname, base) => {
    expect(projectBase(pathname)).toBe(base)
  })
})

// An address written by hand from the root is outside a project's prefix: it
// opened the portfolio's page, or nothing, from every project of a portfolio.
// Two mean to be: the way back to the list of projects.
it("writes no address of a project from the root", () => {
  const sources = import.meta.glob<string>("../**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true })
  const rooted = /href=\{?["'`]\/(?!p\/)|location(\.href)?\s*=\s*["'`]\/|location\.(assign|replace)\(["'`]\/|\bfetch\(["'`]\/|window\.open\(["'`]\//
  const found = Object.entries(sources)
    .filter(([file]) => !file.includes(".test."))
    .flatMap(([file, text]) => text.split("\n").filter((line) => rooted.test(line)).map((line) => `${file}: ${line.trim()}`))
  expect(found).toEqual([
    expect.stringMatching(/components\/AppLayout\.tsx: <a href="\/" /),
    expect.stringMatching(/pages\/LoginPage\.tsx: <a href="\/" /),
  ])
})

// Every address the page builds outside the router starts at API_BASE_URL or
// at PROJECT_BASE, both read once, when the page loads.
describe("the addresses of a page", () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.resetModules()
    window.history.replaceState(null, "", "/")
    window.localStorage.clear()
  })

  async function pageAt(path: string) {
    window.history.replaceState(null, "", path)
    vi.resetModules()
    const api = await import("@/lib/api")
    const { attachmentUrl } = await import("@/lib/tests")
    return { ...api, attachmentUrl }
  }

  it.each([
    ["/", ""],
    ["/work/list", ""],
    ["/p/mi%20app/cost/budget", "/p/mi%20app"],
    ["/p/R%26D/", "/p/R%26D"],
    ["/p/100%25/", "/p/100%25"],
  ])("opened at %s are under %j", async (path, base) => {
    const { API_BASE_URL, apiClient, attachmentUrl } = await pageAt(path)
    const root = `${window.location.origin}${base}`
    expect(API_BASE_URL).toBe(root)
    expect(apiClient.getUri({ url: "/api/tasks" })).toBe(`${root}/api/tasks`)
    expect(attachmentUrl({ run_id: "r", task_id: "T1", attempt: 1 }, "shot.png")).toBe(`${root}/api/tests/r/T1/1/files/shot.png`)
  })

  it.each([
    ["/work/list", "/login"],
    ["/p/mi%20app/cost/budget", "/p/mi%20app/login"],
  ])("a 401 at %s goes to %s, and stays there", async (path, login) => {
    const { apiClient } = await pageAt(path)
    apiClient.defaults.adapter = (config) => Promise.reject(Object.assign(new Error("401"), { config, response: { status: 401 } }))
    const location = { pathname: path, href: "" }
    vi.stubGlobal("location", location)
    await expect(apiClient.get("/api/now")).rejects.toThrow("401")
    expect(location.href).toBe(login)

    location.pathname = login
    location.href = ""
    await expect(apiClient.get("/api/now")).rejects.toThrow("401")
    expect(location.href).toBe("")
  })
})
