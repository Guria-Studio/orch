import "@testing-library/jest-dom/vitest"
import { render, screen } from "@testing-library/react"
import type { InternalAxiosRequestConfig } from "axios"
import { afterEach, describe, expect, it } from "vitest"
import App from "@/App"
import { apiClient, NotJSONError } from "@/lib/api"
import { isPortfolioDisabled } from "@/hooks/usePortfolio"
import { isStakeholderSummaryUnavailable } from "@/hooks/useStakeholderSummary"
import { describeLoadError } from "@/lib/errors"

const HTML = "<!doctype html><html><body><div id=root></div></body></html>"

// answer makes the API answer 200 with a body; axios parses a string that is
// JSON and hands over the text of one that is not.
function answer(data: (path: string) => unknown) {
  apiClient.defaults.adapter = async (config: InternalAxiosRequestConfig) => ({
    data: data(new URL(apiClient.getUri(config)).pathname),
    status: 200,
    statusText: "OK",
    headers: {},
    config,
  })
}

afterEach(() => window.history.replaceState(null, "", "/"))

describe("an answer that is not JSON", () => {
  it("is an error of the request, said in words", async () => {
    answer(() => HTML)
    const err = await apiClient.get("/api/now").catch((e: unknown) => e)
    expect(err).toBeInstanceOf(NotJSONError)
    expect(describeLoadError(err)).toMatch(/something that is not data/)
    // Two pages read it as "this dashboard has no such route".
    expect(isPortfolioDisabled(err)).toBe(true)
    expect(isStakeholderSummaryUnavailable(err)).toBe(true)
  })

  it("leaves alone the JSON, and the text a caller asked for as text", async () => {
    answer(() => '{"project":"demo"}')
    expect((await apiClient.get("/api/now")).data).toEqual({ project: "demo" })
    answer(() => "<svg/>")
    expect((await apiClient.get("/api/receipt.svg", { responseType: "text" })).data).toBe("<svg/>")
  })

  // The blank page of `orch dashboard --portfolio`: the header read
  // `.releases.some` off the HTML and the whole tree went away.
  it("shows an error on the page and keeps the rest of it", async () => {
    answer((path) => (path === "/api/whoami" ? { profile: "operator" } : HTML))
    render(<App />)
    expect(await screen.findByText(/something that is not data/, undefined, { timeout: 4000 })).toBeInTheDocument()
    expect(screen.getByRole("navigation", { name: "Main" })).toBeInTheDocument()
  })
})
