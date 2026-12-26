import "@testing-library/jest-dom/vitest"
import { fireEvent, render, screen, within, waitFor } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { MemoryRouter, Route, Routes, useLocation } from "react-router"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { taskPath } from "@/lib/nav"
import { TaskPage } from "@/pages/TaskPage"
import type { Task } from "@/lib/types"

const longCall = `go test ./internal/engine/... -run '${"TestSchedulerRefillsTheSlot".repeat(10)}' -race -count=1`

const task = {
  id: "F6.1.T1",
  title: "Refill the slot once",
  status: "in-progress",
  phase: 6,
  model: "claude/claude-sonnet-4-6",
  estimate_hours: 2,
  human_hours: 1,
  downstream_impact: 3,
  parallelizable: true,
  last_updated: "2026-10-18T03:00:00Z",
  description: "",
  reason: "",
  dependencies: [],
  files: [],
  spec_ref: "",
  comments: [],
  max_attempts: 3,
} as unknown as Task

const get = vi.fn()
const editTask = vi.hoisted(() => vi.fn())
const moveTask = vi.hoisted(() => vi.fn())
let profile = "stakeholder"
vi.mock("@/lib/api", () => ({
  apiClient: { get: (...args: unknown[]) => get(...args) },
  getTaskDiff: (id: string) => get(`/api/task/${id}/diff`).then((r: { data: unknown }) => r.data),
  editTask,
  moveTask,
}))
vi.mock("@/hooks/useWhoami", () => ({ useWhoami: () => ({ data: { profile } }) }))

function Where() {
  const { pathname, search } = useLocation()
  return <output aria-label="location">{pathname + search}</output>
}

function renderAt(entries: string[]) {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={entries} initialIndex={entries.length - 1}>
        <Routes>
          <Route path="/work/tasks/:id" element={<TaskPage />} />
          <Route path="*" element={<p>board</p>} />
        </Routes>
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const location = () => screen.getByRole("status", { name: "location" }).textContent

beforeEach(() => {
  window.localStorage.clear()
  profile = "stakeholder"
  editTask.mockReset().mockResolvedValue({ message: "ok" })
  moveTask.mockReset().mockResolvedValue({ message: "ok" })
  get.mockReset()
  get.mockImplementation((url: string) =>
    Promise.resolve({
      data: url.startsWith("/api/task/F6.1.T1/activity")
        ? { offset: 10, exists: true, steps: [{ kind: "tool", tool: "Bash", detail: longCall }] }
        : url === "/api/events"
          ? {
              count: 2,
              events: [
                { ts: "2026-10-12T21:30:00Z", task_id: "F6.1.T1", event_type: "dispatch", backend: "claude", human: "", severity: "info", raw: { extra: { attempt: 2, cli_model: "claude-sonnet-4-6" } } },
                { ts: "2026-10-12T21:40:00Z", task_id: "F6.1.T1", event_type: "verify_failed", backend: "claude", human: "", severity: "warn", raw: { extra: { reason: "2 tests failed" } } },
              ],
            }
          : task,
    }),
  )
})

describe("TaskPage", () => {
  // The design's timeline: the task's own events, in words, with the attempt
  // the latest dispatch carried shown among the properties.
  it("folds the properties panel and remembers it", async () => {
    const { unmount } = renderAt([taskPath("F6.1.T1")])
    fireEvent.click(await screen.findByRole("button", { name: "Hide the properties" }))
    expect(screen.queryByRole("combobox", { name: "Status" })).not.toBeInTheDocument()
    expect(window.localStorage.getItem("orch.taskPropsFolded")).toBe("1")
    unmount()
    renderAt([taskPath("F6.1.T1")])
    fireEvent.click(await screen.findByRole("button", { name: "Show the properties" }))
    expect(screen.getByRole("combobox", { name: "Status" })).toBeInTheDocument()
  })

  it("draws the task's events as the activity timeline", async () => {
    renderAt([taskPath("F6.1.T1")])
    expect(await screen.findByText("dispatched attempt 2 to claude-sonnet-4-6")).toBeInTheDocument()
    expect(screen.getByText("2 tests failed")).toBeInTheDocument()
    const props = screen.getByRole("complementary", { name: "Properties" })
    expect(within(props).getByText("2 of 3")).toBeInTheDocument()
    // The running card says how long the attempt has been going, from its dispatch.
    expect(within(props).getByText(/^Running for /)).toBeInTheDocument()
  })

  // Five edits of one file read as one repeated call: on record, no alert.
  it("does not call a repeated edit a stuck agent", async () => {
    const at = "2026-10-12T21:40:00Z"
    const loop = (ts: string, extra: Record<string, unknown>) => ({ ts, task_id: "F6.1.T1", event_type: "agent_looping", backend: "claude", human: "", severity: "warn", raw: { extra } })
    get.mockImplementation((url: string) =>
      Promise.resolve({ data: url === "/api/events" ? { count: 2, events: [loop(at, { vague: true }), loop("2026-10-12T21:50:00Z", {})] } : url.includes("/activity") ? { offset: 0, exists: false, steps: [] } : task }),
    )
    renderAt([taskPath("F6.1.T1")])
    const row = (text: string) => screen.getByText(text).closest("li")?.querySelector("span > span")?.className
    expect(await screen.findByText("notes that the agent repeats a call; it may be ordinary work")).toBeInTheDocument()
    expect(row("notes that the agent repeats a call; it may be ordinary work")).toContain("bg-status-running")
    expect(row("says the agent looks stuck: it repeats the same call")).toContain("bg-status-blocked")
  })

  // Draws the page with these events as the task's whole history.
  const history = (...list: [string, unknown][]) => {
    const events = list.map(([event_type, extra], i) => ({ ts: `2026-10-12T21:4${i}:00Z`, task_id: "F6.1.T1", event_type, backend: "claude", human: "", severity: "info", raw: { extra } }))
    get.mockImplementation((url: string) =>
      Promise.resolve({ data: url === "/api/events" ? { count: events.length, events } : url.includes("/activity") ? { offset: 0, exists: false, steps: [] } : task }),
    )
    renderAt([taskPath("F6.1.T1")])
  }
  const row = async (verb: string) => within((await screen.findByText(verb)).closest("li")!)
  const routes = { from_route: "pi/qwen-local", to_route: "claude/sonnet" }

  it.each([
    ["verify", "handed the task over: its checks kept failing"],
    ["failed", "handed the task over: it kept failing"],
    ["timeout", "handed the task over: it ran out of time"],
    ["stalled", "handed the task over: its agent went silent"],
    ["looping", "handed the task over: its agent repeated the same call"],
    ["ci", "handed the task over: CI kept failing"],
    ["attempt", "moved the task to another model"],
    ["something-new", "moved the task to another model"],
    [undefined, "moved the task to another model"],
  ])("words a hand-over of cause %s and names both routes", async (cause, words) => {
    history(["escalate", { ...routes, cause, reason: "raw failure text" }])
    expect((await row(words)).getByText("pi/qwen-local → claude/sonnet")).toBeInTheDocument()
    expect(screen.queryByText("raw failure text")).not.toBeInTheDocument()
  })

  it("shows a paused route's server and never its reason code", async () => {
    history(
      ["route_paused", { server: "http://127.0.0.1:8080", routes: ["pi/qwen-local"], reason: "down" }],
      ["route_resumed", { server: "http://127.0.0.1:8081", waited_s: 30 }],
    )
    expect((await row("says the model server is not available; its tasks wait")).getByText("http://127.0.0.1:8080")).toBeInTheDocument()
    expect((await row("resumed the tasks of the model server")).getByText("http://127.0.0.1:8081")).toBeInTheDocument()
    expect(screen.queryByText("down")).not.toBeInTheDocument()
  })

  it("words the cap of hand-overs, with or without a target", async () => {
    history(["handover_capped", { from_route: "pi/qwen-local", route: "claude/sonnet", cause: "stalled", reason: "key" }], ["handover_capped", { from_route: "pi/other", route: "" }])
    const rows = await screen.findAllByText("reached the cap of hand-overs; blocked the task")
    expect(within(rows[0].closest("li")!).getByText("pi/qwen-local → claude/sonnet")).toBeInTheDocument()
    expect(within(rows[1].closest("li")!).getByText("pi/other")).toBeInTheDocument()
    expect(screen.queryByText("key")).not.toBeInTheDocument()
  })

  it("draws these events when their fields are missing or odd", async () => {
    history(["route_paused", null], ["route_resumed", { server: 7, reason: "failing" }], ["escalate", { cause: 3 }])
    expect(await screen.findByText("says the model server is not available; its tasks wait")).toBeInTheDocument()
    expect(screen.getByText("resumed the tasks of the model server")).toBeInTheDocument()
    expect(screen.getByText("moved the task to another model")).toBeInTheDocument()
    expect(screen.queryByText("failing")).not.toBeInTheDocument()
    expect(screen.queryByText(/→|undefined/)).not.toBeInTheDocument()
  })

  // tasks.json's reason is why the task got its model, not why it is
  // blocked: it reads as a plain section; the blocked alert is the block's
  // own reason, the task's latest comment, and only while it is blocked.
  it("tells the routing reason apart from the block's reason", async () => {
    const withTask = (t: Partial<Task>) =>
      get.mockImplementation((url: string) =>
        Promise.resolve({ data: url === "/api/events" ? { count: 0, events: [] } : url.includes("/activity") ? { offset: 0, exists: false, steps: [] } : { ...task, ...t } }),
      )
    withTask({ status: "todo", reason: "one route and one test, small" })
    const { unmount } = renderAt([taskPath("F6.1.T1")])
    expect(await screen.findByText("one route and one test, small")).toBeInTheDocument()
    expect(screen.queryByRole("note")).not.toBeInTheDocument()
    unmount()

    withTask({
      status: "blocked",
      reason: "one route and one test, small",
      comments: [
        { author: "orch", body: "in-progress", at: "2026-10-12T21:30:00Z" },
        { author: "claude", body: "needs a Stripe test key in .env", at: "2026-10-12T21:40:00Z" },
      ],
    })
    renderAt([taskPath("F6.1.T1")])
    const note = await screen.findByRole("note")
    expect(note).toHaveTextContent("needs a Stripe test key in .env")
    expect(note).not.toHaveTextContent("one route and one test")
  })

  // A note the operator writes after the block is not why the task is
  // blocked: the alert keeps the block's own comment.
  it("keeps the block's reason when a note follows it", async () => {
    get.mockImplementation((url: string) =>
      Promise.resolve({
        data: url === "/api/events" ? { count: 0, events: [] } : url.includes("/activity") ? { offset: 0, exists: false, steps: [] } : {
          ...task,
          status: "blocked",
          comments: [
            { author: "claude", body: "needs a Stripe test key in .env", at: "2026-10-12T21:40:00Z" },
            { author: "operator", body: "key is in 1Password, ask Ana", at: "2026-10-12T21:50:00Z", kind: "operator_note" },
          ],
        },
      }),
    )
    renderAt([taskPath("F6.1.T1")])
    const note = await screen.findByRole("note")
    expect(note).toHaveTextContent("needs a Stripe test key in .env")
    expect(note).not.toHaveTextContent("ask Ana")
  })

  it("opens a task straight from its address, dots in the id and all", async () => {
    renderAt([taskPath("F6.1.T1")])
    expect(await screen.findByRole("heading", { name: "Refill the slot once" })).toBeInTheDocument()
    expect(get).toHaveBeenCalledWith("/api/task/F6.1.T1")
  })

  it("wraps a long tool call in the feed instead of cutting it", async () => {
    renderAt([taskPath("F6.1.T1")])
    fireEvent.click(await screen.findByRole("tab", { name: "Agent" }))
    const line = await screen.findByText(longCall)
    expect(line).toHaveClass("break-all")
    expect(line).not.toHaveClass("truncate")
  })

  // #428: the description reads as markdown, not raw backticks.
  it("renders the description as markdown", async () => {
    get.mockImplementation((url: string) => Promise.resolve({ data: url === "/api/task/F6.1.T1" ? { ...task, description: "Edit `config.ts` **now**." } : { events: [], steps: [] } }))
    renderAt([taskPath("F6.1.T1")])
    expect((await screen.findByText("config.ts")).tagName).toBe("CODE")
    expect(screen.getByText("now").tagName).toBe("STRONG")
  })

  // vcs.provider: local (#455): the links say the work is on the base, in place of a PR.
  it("says a task was merged locally among its links", async () => {
    get.mockImplementation((url: string) => Promise.resolve({ data: url === "/api/task/F6.1.T1" ? { ...task, status: "done", merged_locally: true } : { events: [], steps: [] } }))
    renderAt([taskPath("F6.1.T1")])
    const links = await screen.findByRole("region", { name: "Links" })
    expect(within(links).getByText("Merged locally")).toBeInTheDocument()
    expect(within(links).queryByRole("link", { name: /PR/ })).not.toBeInTheDocument()
  })

  it("goes back to the board it came from, filters and all", async () => {
    renderAt(["/work/kanban?status=blocked", taskPath("F6.1.T1")])
    fireEvent.click(await screen.findByRole("button", { name: "Back" }))
    expect(location()).toBe("/work/kanban?status=blocked")
  })

  // #405: comments read as author · time · text, never as raw JSON. orch's
  // own status notes are muted beside a person's or an agent's, an operator
  // note says it is one, and an entry that is not a comment breaks nothing.
  it("shows the comments as a thread, not as JSON", async () => {
    const withComments = {
      ...task,
      comments: [
        { at: "2026-10-12T21:31:42Z", author: "orch", body: "in-progress" },
        { at: "2026-10-12T21:35:00Z", author: "claude/claude-sonnet-4-6", body: "Refilled the slot; the scheduler test covers it." },
        { at: "2026-10-12T21:36:00Z", author: "operator", body: "keep the old flag working", kind: "operator_note" },
        "not a comment",
        { at: "2026-10-12T21:41:42Z", author: "orch", body: "done" },
      ],
    }
    get.mockImplementation((url: string) =>
      Promise.resolve({ data: url.includes("/activity") ? { offset: 0, exists: false, steps: [] } : withComments }),
    )
    renderAt([taskPath("F6.1.T1")])

    const list = await screen.findByRole("list", { name: "Comments (5)" })
    expect(list.textContent).not.toContain('"author"')
    const items = list.querySelectorAll("li")
    expect(items).toHaveLength(4)
    expect(items[0]).toHaveTextContent("orch")
    expect(items[0]).toHaveTextContent("in-progress")
    expect(items[0]).toHaveAttribute("data-muted", "true")
    expect(items[1]).toHaveTextContent("Refilled the slot; the scheduler test covers it.")
    expect(items[1]).not.toHaveAttribute("data-muted")
    expect(items[2]).toHaveTextContent("Operator note")
    expect(items[2].querySelector("time")).toHaveAttribute("dateTime", "2026-10-12T21:36:00Z")
  })

  // #421: the properties are edited in place; a change goes through the same
  // editor as `orch task edit`, a status through the board's move.
  it("saves an edited estimate and moves the status, for the local operator", async () => {
    profile = "operator"
    renderAt([taskPath("F6.1.T1")])
    const estimate = await screen.findByRole("spinbutton", { name: "Est." })
    fireEvent.change(estimate, { target: { value: "3.5" } })
    fireEvent.blur(estimate)
    await waitFor(() => expect(editTask).toHaveBeenCalledWith("F6.1.T1", { estimate_hours: 3.5 }))

    // A running task is the run's: stop it first, the server says.
    expect(screen.getByRole("combobox", { name: "Status" })).toBeDisabled()
  })

  it("moves a task that is not running to another status", async () => {
    profile = "operator"
    get.mockImplementation((url: string) =>
      Promise.resolve({ data: url.includes("/activity") ? { offset: 0, exists: false, steps: [] } : { ...task, status: "todo" } }),
    )
    renderAt([taskPath("F6.1.T1")])
    fireEvent.change(await screen.findByRole("combobox", { name: "Status" }), { target: { value: "done" } })
    await waitFor(() => expect(moveTask).toHaveBeenCalledWith("F6.1.T1", "done", ""))
  })

  it("shows the server's reason when an edit is refused", async () => {
    profile = "operator"
    editTask.mockRejectedValueOnce(new Error("F6.1.T1 depends on itself"))
    renderAt([taskPath("F6.1.T1")])
    const estimate = await screen.findByRole("spinbutton", { name: "Est." })
    fireEvent.change(estimate, { target: { value: "1" } })
    fireEvent.blur(estimate)
    expect(await screen.findByRole("alert")).toHaveTextContent("F6.1.T1 depends on itself")
  })

  it("is read-only for a stakeholder", async () => {
    renderAt([taskPath("F6.1.T1")])
    expect(await screen.findByRole("spinbutton", { name: "Est." })).toBeDisabled()
    expect(screen.queryByRole("button", { name: "Edit prompt" })).not.toBeInTheDocument()
  })

  // #454: the Changes tab is the operator's; a stakeholder sees it only when
  // the operator put api_task_diff on their allow-list.
  it("shows the Changes tab to the operator, not to a stakeholder", async () => {
    const { unmount } = renderAt([taskPath("F6.1.T1")])
    await screen.findByRole("heading", { name: "Refill the slot once" })
    expect(screen.queryByRole("tab", { name: "Changes" })).not.toBeInTheDocument()
    unmount()

    profile = "operator"
    get.mockImplementation((url: string) =>
      Promise.resolve({ data: url.endsWith("/diff") ? { task_id: "F6.1.T1", base: "main", branch: "orch/F6.1.T1", files: [] } : url.includes("/activity") ? { steps: [] } : task }),
    )
    renderAt([taskPath("F6.1.T1")])
    fireEvent.click(await screen.findByRole("tab", { name: "Changes" }))
    expect(await screen.findByText("The branch changes nothing against its base.")).toBeInTheDocument()
  })

  it("goes to the list when it was opened straight from a link", async () => {
    renderAt([taskPath("F6.1.T1")])
    fireEvent.click(await screen.findByRole("button", { name: "Back" }))
    expect(location()).toBe("/work/list")
  })
})
