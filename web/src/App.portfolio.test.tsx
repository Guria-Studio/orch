import "@testing-library/jest-dom/vitest"
import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import type { InternalAxiosRequestConfig } from "axios"
import { afterEach, beforeEach, describe, expect, it } from "vitest"
import App from "@/App"
import { setLanguage } from "@/i18n"
import { apiClient } from "@/lib/api"
import { EXAMPLE_PORTFOLIO } from "@/lib/portfolio.example"

// The whole page at the root of `orch dashboard --portfolio`: only the network
// is a stand-in. That server has the list of projects and no project of its
// own, so it answers these two addresses and 404 to every other.
const ANSWERS: Record<string, unknown> = {
  "/api/whoami": { profile: "operator", portfolio: true },
  "/api/portfolio": EXAMPLE_PORTFOLIO,
}

let asked: string[] = []

beforeEach(() => {
  asked = []
  apiClient.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
    const path = new URL(apiClient.getUri(config)).pathname
    asked.push(path)
    if (path in ANSWERS) return { data: ANSWERS[path], status: 200, statusText: "OK", headers: {}, config }
    throw Object.assign(new Error("Request failed with status code 404"), { config, response: { status: 404 } })
  }
})

afterEach(() => {
  setLanguage("en")
  window.history.replaceState(null, "", "/")
})

describe("the portfolio's own page", () => {
  it("lists the projects, each a link to its dashboard, and asks for nothing of a project", async () => {
    render(<App />)
    expect(await screen.findByRole("heading", { name: "Portfolio" })).toBeInTheDocument()
    const first = EXAMPLE_PORTFOLIO.projects[0]
    expect(await screen.findByRole("link", { name: new RegExp(first.project_name) })).toHaveAttribute("href", `/p/${first.project_id}/`)

    // The only links are the projects': no menu entry leads to a page of a
    // project that is not here.
    const available = EXAMPLE_PORTFOLIO.projects.filter((p) => p.available)
    expect(screen.getAllByRole("link").map((a) => a.getAttribute("href"))).toEqual(available.map((p) => `/p/${p.project_id}/`))
    // Nor a way to log out of a page that has no session, or to share it.
    expect(screen.queryByRole("button", { name: "Log out" })).not.toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Share" })).not.toBeInTheDocument()

    expect([...new Set(asked)].sort()).toEqual(["/api/portfolio", "/api/whoami"])
  })

  it("keeps the language and the theme at hand", async () => {
    render(<App />)
    expect(await screen.findByRole("button", { name: /^Theme: / })).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: /Switch to Español/ }))
    expect(await screen.findByRole("heading", { name: "Portafolio" })).toBeInTheDocument()
  })

  // A bookmark of a one-project dashboard on the same port.
  it.each(["/work/list", "/now/portfolio", "/system/tools"])("shows the list at %s too", async (path) => {
    window.history.replaceState(null, "", path)
    render(<App />)
    expect(await screen.findByRole("heading", { name: "Portfolio" })).toBeInTheDocument()
    await waitFor(() => expect(window.location.pathname).toBe("/"))
    expect(asked.filter((asks) => !(asks in ANSWERS))).toEqual([])
  })
})
