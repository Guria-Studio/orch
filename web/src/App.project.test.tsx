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
  "/api/tasks": { tasks: [], counts: {}, total: 0 },
}

let asked: string[] = []

beforeEach(() => {
  asked = []
  apiClient.defaults.adapter = (config: InternalAxiosRequestConfig) => {
    const path = new URL(apiClient.getUri(config)).pathname
    asked.push(path)
    const answer = ANSWERS[path.replace(BASE, "")]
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
    // An old address, and one that is no page, stay in the project as well.
    fireEvent.click(within(screen.getByRole("navigation", { name: "Main" })).getByRole("link", { name: "Now" }))
    await waitFor(() => expect(window.location.pathname).toBe(BASE))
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
