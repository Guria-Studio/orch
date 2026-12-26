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
// Three mean to be: the ways back to the list of projects.
it("writes no address of a project from the root", () => {
  const sources = import.meta.glob<string>("../**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true })
  const rooted = /href=\{?["'`]\/(?!p\/)|location(\.href)?\s*=\s*["'`]\/|location\.(assign|replace)\(["'`]\/|\bfetch\(["'`]\/|window\.open\(["'`]\//
  const found = Object.entries(sources)
    .filter(([file]) => !file.includes(".test."))
    .flatMap(([file, text]) => text.split("\n").filter((line) => rooted.test(line)).map((line) => `${file}: ${line.trim()}`))
  expect(found).toEqual([
    expect.stringMatching(/App\.tsx: .*window\.location\.replace\("\/"\)/),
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
    const { adoptTokenFromQuery } = await import("@/hooks/useAuth")
    const { setLanguage } = await import("@/i18n")
    return { ...api, attachmentUrl, adoptTokenFromQuery, setLanguage }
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

  // One origin has every project of a portfolio, each with its own token. With
  // one key for all, opening the second sent it the first one's, and its 401
  // took that one away.
  it("keep one token for each project, and today's key where there is one", async () => {
    const one = await pageAt("/p/one/?token=token-one")
    one.adoptTokenFromQuery()
    expect(window.location.search).toBe("")
    expect(one.getToken()).toBe("token-one")

    const two = await pageAt("/p/two/login")
    expect(two.getToken()).toBeNull()
    two.apiClient.defaults.adapter = (config) => Promise.reject(Object.assign(new Error("401"), { config, response: { status: 401 } }))
    await expect(two.apiClient.get("/api/now")).rejects.toThrow("401")
    expect((await pageAt("/p/one/cost/budget")).getToken()).toBe("token-one")

    // Nobody is logged out of the dashboard of one project.
    window.localStorage.setItem("orch_token", "from-before")
    expect((await pageAt("/work/list")).getToken()).toBe("from-before")
    expect((await pageAt("/p/two/")).getToken()).toBeNull()
  })

  // What a portfolio withholds (withoutOperatorActions, internal/cli) answers
  // {"detail":"not found"}, which said nothing to who pressed the button.
  describe("say what a portfolio does not do", () => {
    const refuse = (detail: string) => (config: object) =>
      Promise.reject(Object.assign(new Error("Request failed with status code 404"), { config, response: { status: 404, data: { detail } } }))

    it("for every kind of write, in the page's language", async () => {
      const page = await pageAt("/p/mi%20app/work/list")
      page.apiClient.defaults.adapter = refuse("not found")
      const en = "This is not available in a portfolio. Open this project on its own with orch dashboard."
      await expect(page.stopTask("T1", false, "")).rejects.toThrow(en)
      await expect(page.addTask({ id: "T2" })).rejects.toThrow(en)
      await expect(page.setProvider("claude", true)).rejects.toThrow(en)
      await expect(page.curateEstimate()).rejects.toThrow(en)
      await expect(page.enableTunnel()).rejects.toThrow(en)
      page.setLanguage("es")
      await expect(page.noteTask("T1", "x")).rejects.toThrow(/no está disponible en un portafolio.*orch dashboard/)
      page.setLanguage("pt")
      await expect(page.noteTask("T1", "x")).rejects.toThrow(/não está disponível em um portfólio.*orch dashboard/)
    })

    // steerFailed's answer for a task that is not there: the action exists.
    it("and not for a task that does not exist", async () => {
      const page = await pageAt("/p/mi%20app/work/list")
      page.apiClient.defaults.adapter = refuse("task not found: T9")
      await expect(page.stopTask("T9", false, "")).rejects.toThrow("task not found: T9")
    })

    it("nor on the dashboard of one project", async () => {
      const page = await pageAt("/work/list")
      page.apiClient.defaults.adapter = refuse("not found")
      await expect(page.stopTask("T1", false, "")).rejects.toThrow(/^not found$/)
    })
  })
})
