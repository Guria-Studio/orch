import "@testing-library/jest-dom/vitest"
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import type { InternalAxiosRequestConfig } from "axios"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

// The page reads its base once, when it loads, so the address is set before
// the imports, as a browser has it.
vi.hoisted(() => window.history.replaceState(null, "", "/p/mi%20app/work/list"))

import App from "@/App"
import { apiClient } from "@/lib/api"

const BASE = "/p/mi%20app"

// The whole page of one project of a portfolio: only the network is a
// stand-in, and it never answers what the test does not look at.
const ANSWERS: Record<string, unknown> = {
  "/api/whoami": { profile: "operator" },
  "/api/tasks": { tasks: [], summary: { total: 0, done: 0 }, count: 0, total: 0 },
}

// What a portfolio withholds, as its server says it.
const WITHHELD = ["/api/flow"]

let asked: string[] = []

beforeEach(() => {
  asked = []
  apiClient.defaults.adapter = (config: InternalAxiosRequestConfig) => {
    const path = new URL(apiClient.getUri(config)).pathname
    asked.push(path)
    const answer = ANSWERS[path.replace(BASE, "")]
    if (WITHHELD.includes(path.replace(BASE, "")))
      return Promise.reject(Object.assign(new Error("Request failed with status code 404"), { config, response: { status: 404, data: { detail: "not found" } } }))
    if (path.startsWith(`${BASE}/`) && answer) return Promise.resolve({ data: answer, status: 200, statusText: "OK", headers: {}, config })
    return new Promise(() => {})
  }
  vi.stubGlobal("fetch", vi.fn((url: string) => {
    asked.push(new URL(url).pathname)
    return new Promise(() => {})
  }))
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState(null, "", `${BASE}/work/list`)
})

const hrefs = (el: HTMLElement) => within(el).getAllByRole("link").map((a) => a.getAttribute("href"))

describe("a project's dashboard under a portfolio", () => {
  it("asks, streams and links under its own prefix", async () => {
    render(<App />)
    expect(await screen.findByRole("navigation", { name: "Main" })).toBeInTheDocument()
    await waitFor(() => expect(asked).toContain(`${BASE}/api/events/stream`))
    await waitFor(() => expect(asked).toContain(`${BASE}/api/tasks`))
    expect(asked.filter((path) => !path.startsWith(`${BASE}/`))).toEqual([])
    // It knows it is in a portfolio: it does not ask its own server for one.
    expect(asked).not.toContain(`${BASE}/api/portfolio`)

    expect(hrefs(screen.getByRole("navigation", { name: "Main" }))).toEqual([BASE, `${BASE}/work/list`, `${BASE}/cost/usage`, `${BASE}/delivery/client`])
    expect(window.location.pathname).toBe(`${BASE}/work/list`)
  })

  it("moves between its pages without leaving the prefix", async () => {
    render(<App />)
    fireEvent.click(within(await screen.findByRole("navigation", { name: "Main" })).getByRole("link", { name: "Usage" }))
    await waitFor(() => expect(window.location.pathname).toBe(`${BASE}/cost/usage`))
    fireEvent.click(within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name: "Now" }))
    await waitFor(() => expect(window.location.pathname).toBe(BASE))
  })

  it.each([
    ["an old address", "/kanban?status=todo", "/work/kanban?status=todo"],
    ["one that is no page", "/now/budget", ""],
  ])("keeps %s in the project", async (_, from, to) => {
    window.history.replaceState(null, "", BASE + from)
    render(<App />)
    await waitFor(() => expect(window.location.pathname + window.location.search).toBe(BASE + to))
    expect(await screen.findByRole("navigation", { name: "Main" })).toBeInTheDocument()
  })

  // Planning and sharing are not for a project of a portfolio.
  it("offers no Plan and no Share", async () => {
    render(<App />)
    const views = await screen.findByRole("navigation", { name: "Sections" })
    expect(within(views).getByRole("link", { name: "Pace" })).toBeInTheDocument()
    expect(within(views).queryByRole("link", { name: "Plan" })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "More" }))
    expect(screen.getByRole("dialog")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Share" })).not.toBeInTheDocument()
  })

  // An empty list and the first-run checklist still link to it.
  it("says at the Plan page why it is empty", async () => {
    window.history.replaceState(null, "", `${BASE}/work/plan`)
    render(<App />)
    expect(await screen.findByText(/not available in a portfolio.*orch dashboard/)).toBeInTheDocument()
    expect(screen.queryByText(/status code 404/)).not.toBeInTheDocument()
  })

  // The page that says "Portfolio mode is off", on a dashboard started with it.
  it.each(["/now/portfolio", "/portfolio"])("leaves %s for the list of projects", async (path) => {
    window.history.replaceState(null, "", BASE + path)
    const replace = vi.fn()
    // The browser's own location, less the page load that jsdom does not do.
    const real = window.location
    vi.stubGlobal("location", new Proxy({}, { get: (_, key) => (key === "replace" ? replace : Reflect.get(real, key)) }))
    render(<App />)
    await waitFor(() => expect(replace).toHaveBeenCalledWith("/"))
    expect(asked).not.toContain(`${BASE}/api/portfolio`)
  })

  it("has the way back to the list of projects, on a phone too", async () => {
    render(<App />)
    const sidebar = await screen.findByRole("complementary")
    expect(within(sidebar).getByRole("link", { name: "Portfolio" })).toHaveAttribute("href", "/")
    fireEvent.click(screen.getByRole("button", { name: "More" }))
    expect(within(screen.getByRole("dialog")).getByRole("link", { name: "Portfolio" })).toHaveAttribute("href", "/")
  })

  // A project with a token of its own opens at its login, and Back only leads
  // to the 401 that sent the person there.
  it("has it at the project's login", async () => {
    window.history.replaceState(null, "", `${BASE}/login`)
    render(<App />)
    expect(await screen.findByRole("link", { name: "Portfolio" })).toHaveAttribute("href", "/")
    fireEvent.change(screen.getByLabelText("Token"), { target: { value: "a-token" } })
    fireEvent.click(screen.getByRole("button", { name: "Open the dashboard" }))
    await waitFor(() => expect(window.location.pathname).toBe(BASE))
    window.localStorage.clear()
  })
})
