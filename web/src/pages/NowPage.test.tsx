import "@testing-library/jest-dom/vitest"
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { Estimate, Now, NowAttentionItem } from "@/hooks/useNow"
import type { Onboarding, ReceiptPayload } from "@/hooks/useReceipt"
import { setLanguage } from "@/i18n"
import { englishLeaks, visibleText } from "@/i18n/leaks"
import { formatElapsed } from "@/lib/time"
import { NowPage } from "@/pages/NowPage"

const NOW = Date.parse("2026-09-16T12:00:00Z")
const state: { now: Now | undefined; receipt: ReceiptPayload | undefined; onboarding: Onboarding | undefined } = {
  now: undefined,
  receipt: undefined,
  onboarding: undefined,
}
const refetch = vi.fn()

vi.mock("@/hooks/useReceipt", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/hooks/useReceipt")>()),
  useReceipt: () => ({ data: state.receipt }),
  useOnboarding: () => ({ data: state.onboarding, refetch, isFetching: false }),
}))

let estimate: Estimate | undefined
let preflight: { code: string; commands?: string[] }[] | undefined
vi.mock("@/hooks/useNow", () => ({
  useNow: () => ({ data: state.now, isLoading: false, isError: false }),
  useEstimate: (enabled: boolean) => ({ data: enabled ? estimate : undefined }),
  usePreflight: (enabled: boolean) => ({ data: enabled ? preflight : undefined }),
  useTicker: () => NOW,
}))
const flow = vi.hoisted(() => ({ state: undefined as { running: boolean; run_error?: string } | undefined, step: vi.fn() }))
vi.mock("@/hooks/useFlow", () => ({
  useFlow: () => ({ data: flow.state, refetch: vi.fn() }),
  flowStep: (...a: unknown[]) => flow.step(...a),
}))
const moveTask = vi.hoisted(() => vi.fn())
vi.mock("@/lib/api", async (importOriginal) => ({ ...(await importOriginal<typeof import("@/lib/api")>()), moveTask }))
vi.mock("@/hooks/useEventStream", () => ({ useEventStream: () => ({ status: "open", lastEventAt: null }) }))
let findingsPending = 0
vi.mock("@/hooks/useFindings", () => ({ useFindings: () => ({ data: { findings: [], pending: findingsPending, can_send: true, repo: "Guria-Studio/orch" } }) }))
vi.mock("@/hooks/useMilestones", () => ({
  useMilestones: () => ({
    data: [{ phase: 0, name: "Foundation", status: "active", progress: { total: 3, done: 2, pct: 66 }, in_progress: 1, blocked: 0, eta: null }],
  }),
}))
vi.mock("@/hooks/useBudgetSummary", () => ({
  useBudgetSummary: () => ({
    data: {
      available: true,
      preset: "conservative",
      path: "budgets.yaml",
      waiting: [],
      rows: [
        {
          provider: "claude", token_budget: 480_000, tokens_used: 29_394, raw_tokens_used: 60_735, pct: 6,
          threshold_pct: 80, over_threshold: false, window_hours: 5, reset_at: null,
          cost_usd: 1.2, cost_source: "reported", estimated_cost_usd: 0, used: true,
        },
        {
          provider: "muse", token_budget: 2_000_000, tokens_used: 0, raw_tokens_used: 0, pct: 0,
          threshold_pct: 70, over_threshold: false, window_hours: 24, reset_at: null,
          cost_usd: 0, cost_source: "none", estimated_cost_usd: 0, used: false,
        },
      ],
    },
  }),
}))
vi.mock("@/hooks/useTasks", () => ({ useTasks: () => ({ data: { tasks: [{ id: "F3.T1", title: "Cursor pagination" }] } }) }))
const activityCalls: Array<[string | null, boolean]> = []
vi.mock("@/hooks/useTaskActivity", () => ({
  useTaskActivity: (taskId: string | null, live: boolean) => {
    activityCalls.push([taskId, live])
    return { steps: [{ kind: "tool", tool: "Edit", detail: "routes/items.ts" }], exists: true, loaded: true, failed: false }
  },
}))

function base(): Now {
  return {
    project: "acme-billing-api",
    run: { run_id: "run-7", started_at: "2026-09-16T11:00:00Z", updated_at: "", mode: "run", status: "live" },
    working: [
      {
        task_id: "F2.T2", title: "POST /items", phase: 2, provider: "claude", model: "claude/sonnet",
        attempt: 2, max_attempts: 3, started_at: "2026-09-16T11:53:19Z", stalled: false,
      },
    ],
    slots: { used: 1, max: 4 },
    summary: { total: 22, done: 14, in_progress: 1, blocked: 1, backlog: 0 },
    pace: {
      available: true, velocity_per_day: 1, done_count: 14, remaining_tasks: 7, remaining_hours: 9,
      blocked_count: 1, eta_days: 7, eta_date: "2026-09-23", confidence: "high", blockers: [],
    },
    attention: [
      { task_id: "F2.T3", title: "DELETE /items/{id}", phase: 2, reason: "needs a product decision", blocked_at: "2026-09-16T09:00:00Z", estimate_hours: 1 },
    ],
    waiting_for_budget: [{ task_id: "F3.T1", provider: "codex", reset_at: "2026-09-16T14:00:00Z", reason: "blocked-by-budget:codex" }],
  }
}

function renderPage() {
  return render(
    <MemoryRouter>
      <NowPage />
    </MemoryRouter>,
  )
}

describe("NowPage", () => {
  beforeEach(() => {
    state.now = base()
    state.receipt = undefined
    state.onboarding = { complete: true, items: [] }
  })

  it("shows each agent at work with a running clock and its attempt", () => {
    renderPage()
    const working = screen.getByRole("heading", { name: "Working now" }).closest("section")!
    expect(within(working).getByText("1 of 4 slots")).toBeInTheDocument()
    expect(within(working).getByText("POST /items")).toBeInTheDocument()
    // The design gives the model and the attempt their own columns.
    expect(within(working).getByText("claude/sonnet")).toBeInTheDocument()
    expect(within(working).getByText("attempt 2 of 3")).toBeInTheDocument()
    expect(within(working).getByText("6:41")).toBeInTheDocument()
  })

  it("opens a working row onto what its agent is doing, followed live", () => {
    activityCalls.length = 0
    renderPage()
    // The design's eye button opens the activity; the id and title link to the task page.
    expect(screen.getByRole("link", { name: "POST /items" })).toHaveAttribute("href", "/work/tasks/F2.T2")
    const row = screen.getByRole("button", { name: "Show what F2.T2 is doing" })
    expect(row).toHaveAttribute("aria-expanded", "false")
    expect(activityCalls).toHaveLength(0)
    fireEvent.click(row)
    expect(row).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByText("routes/items.ts")).toBeInTheDocument()
    expect(activityCalls[0]).toEqual(["F2.T2", true])
  })

  // #549: Unblock used to show a command only ("the dashboard only reads");
  // it moves the task back to todo, as that command does.
  it("lists blocked and budget-waiting tasks, and unblocks one back to todo", async () => {
    moveTask.mockResolvedValue({ message: "F2.T3: blocked → todo" })
    renderPage()
    const attention = screen.getByRole("heading", { name: "Needs your attention" }).closest("section")!
    expect(within(attention).getByText(/needs a product decision/)).toBeInTheDocument()
    expect(within(attention).getByText("Cursor pagination")).toBeInTheDocument()
    expect(within(attention).getByText(/Waiting for codex's budget window, resets in 2 hours/)).toBeInTheDocument()
    const unblock = within(attention).getByRole("button", { name: "Unblock" })
    // The command it runs the equivalent of stays one hover away.
    expect(unblock).toHaveAttribute("title", "orch task set --id F2.T3 --status todo")
    await act(async () => {
      fireEvent.click(unblock)
    })
    expect(moveTask).toHaveBeenCalledWith("F2.T3", "todo")
    expect(within(attention).getByRole("status")).toHaveTextContent("F2.T3: blocked → todo")
  })

  // #533: a stalled agent only coloured a dot on its task's timeline.
  it("lists a stalled agent under attention, with the command that ends its attempt", () => {
    const now = base()
    now.working = [{ ...now.working[0], stalled: true }]
    state.now = now
    renderPage()
    const attention = screen.getByRole("heading", { name: "Needs your attention" }).closest("section")!
    expect(within(attention).getByText(/Stalled: no output/)).toBeInTheDocument()
    expect(within(attention).getByText("orch task stop --id F2.T2")).toBeInTheDocument()
  })

  // #524: tradex F7.7 was flagged stalled while it downloaded 163 MB in silence.
  it("shows a silent but working agent as waiting, with the evidence, and not under attention", () => {
    const now = base()
    now.working = [
      {
        ...now.working[0],
        waiting: {
          activity: "download", files_bytes: 163_000_000, read_bytes: 170_000_000, cpu_s: 40, window_s: 3600,
          evidence: "downloading data: +163 MB in 1h0m0s", since: "2026-09-16T12:53:19Z",
        },
      },
    ]
    state.now = now
    renderPage()
    const working = screen.getByRole("heading", { name: "Working now" }).closest("section")!
    expect(within(working).getByText("Waiting: downloading data, +163 MB in 1h 0m")).toBeInTheDocument()
    const attention = screen.getByRole("heading", { name: "Needs your attention" }).closest("section")!
    expect(within(attention).queryByText(/F2.T2|POST \/items/)).not.toBeInTheDocument()
  })

  it("says the ETA leaves blocked work out, and budget shows weighted and raw tokens", () => {
    renderPage()
    // The finish date is its own figure, with what it leaves out beneath it.
    expect(screen.getByText("Estimated finish")).toBeInTheDocument()
    expect(screen.getByText("excludes 1 blocked task")).toBeInTheDocument()
    // The design's budget row: provider, window and weighted tokens (raw and
    // cost source stay on the Budget page).
    expect(screen.getByText("29,394 / 480,000 tokens")).toBeInTheDocument()
    expect(screen.getByText("5h window")).toBeInTheDocument()
  })

  it("says so plainly when nothing runs and nothing needs attention", () => {
    state.now = { ...base(), run: null, working: [], attention: [], waiting_for_budget: [] }
    renderPage()
    expect(screen.getByText(/This project has not run yet/)).toBeInTheDocument()
    expect(screen.getByText(/Nothing is running/)).toBeInTheDocument()
    expect(screen.getByText(/Nothing needs you/)).toBeInTheDocument()
  })

  // #536: the bugs agents queued about orch wait for the operator, and Now
  // says how many, linking to where they are reviewed and sent.
  it("says how many of orch's own bugs wait to be reviewed", () => {
    findingsPending = 2
    renderPage()
    expect(screen.getByText("orch found 2 bugs of its own")).toBeInTheDocument()
    expect(screen.getByRole("link", { name: "Review and send" })).toHaveAttribute("href", "/system/findings")
    findingsPending = 0
  })

  it("says what the next run would take while nothing runs", () => {
    estimate = {
      tasks: ["A", "B", "C"], cost_usd: 3.2, cost_by_backend: { claude: 3.2 }, wall_s: 7800, critical_path_s: 5400,
      slots: 4, past_attempts: 37, attempts_per_task: 1.3, confidence: "medium",
    }
    state.now = { ...base(), run: null, working: [], attention: [], waiting_for_budget: [] }
    renderPage()
    expect(screen.getByText("Next run: ≈ 3 tasks · ≈ $3.20 · ≈ 2h 10m with 4 slots")).toBeInTheDocument()
    expect(screen.getByText("From 37 past attempts in this project · confidence medium")).toBeInTheDocument()
    // While a run works, the page shows the agents instead.
    state.now = base()
    renderPage()
    expect(screen.getAllByText(/Next run/)).toHaveLength(1)
    estimate = undefined
  })

  // #548: the Now page runs the plan, after showing what it would take.
  it("runs the next run once its estimate is confirmed", async () => {
    estimate = {
      tasks: ["A", "B", "C"], cost_usd: 3.2, cost_by_backend: { claude: 3.2 }, wall_s: 7800, critical_path_s: 5400,
      slots: 4, past_attempts: 37, attempts_per_task: 1.3, confidence: "medium",
    }
    flow.state = { running: false }
    flow.step.mockResolvedValue({ running: true })
    state.now = { ...base(), run: null, working: [], attention: [], waiting_for_budget: [] }
    renderPage()
    fireEvent.click(screen.getByRole("button", { name: "Run" }))
    const dialog = screen.getByRole("dialog")
    expect(within(dialog).getByText("Next run: ≈ 3 tasks · ≈ $3.20 · ≈ 2h 10m with 4 slots")).toBeInTheDocument()
    expect(flow.step).not.toHaveBeenCalled()
    fireEvent.click(within(dialog).getByRole("button", { name: "Run 3 tasks" }))
    await waitFor(() => expect(flow.step).toHaveBeenCalledWith("run"))
    estimate = undefined
    flow.state = undefined
  })

  // #1062: claude's missing commands, before the run is confirmed; the other
  // preflight problems are not this page's.
  it.each([
    ["en", "claude_commands_missing", "Claude agents are not allowed to run pnpm test, pnpm build. Allow it with this command, or in the desktop app's project permissions.", "Run"],
    ["es", "claude_commands_missing", "Los agentes claude no tienen permiso para ejecutar pnpm test, pnpm build. Se permite con este comando o en los permisos del proyecto de la app de escritorio.", ""],
    ["pt", "claude_commands_missing", "Os agentes claude não têm permissão para executar pnpm test, pnpm build. Permita com este comando ou nas permissões do projeto no app desktop.", ""],
    ["en", "claude_commands_manual", "Claude agents are not allowed to run pnpm test, pnpm build, and orch adds no rule for that. Add it to .claude/settings.json and approve it, or change the check.", ""],
    ["en", "claude_commands_refused", "Claude's deny or ask rules refuse pnpm test, pnpm build. Remove the rule or change the check.", ""],
  ] as const)("in %s warns of %s", (lang, code, words, run) => {
    estimate = {
      tasks: ["A"], cost_usd: 1, cost_by_backend: { claude: 1 }, wall_s: 60, critical_path_s: 60,
      slots: 1, past_attempts: 0, attempts_per_task: 1, confidence: "none",
    }
    preflight = [{ code, commands: ["pnpm test", "pnpm build"] }, { code: "base_dirty" }]
    flow.state = { running: false }
    state.now = { ...base(), run: null, working: [], attention: [], waiting_for_budget: [] }
    setLanguage(lang)
    renderPage()
    expect(screen.getByText(words)).toBeInTheDocument()
    expect(screen.queryByText("orch claude-permissions") !== null).toBe(code === "claude_commands_missing")
    if (run) {
      fireEvent.click(screen.getByRole("button", { name: run }))
      expect(within(screen.getByRole("dialog")).getByText(words)).toBeInTheDocument()
    }
    estimate = preflight = flow.state = undefined
    cleanup()
    setLanguage("en")
  })

  it("says a run it started is starting, and how one that failed ended", () => {
    state.now = { ...base(), run: null, working: [], attention: [], waiting_for_budget: [] }
    flow.state = { running: true }
    renderPage()
    expect(screen.getByText("Starting the run…")).toBeInTheDocument()
    cleanup()
    flow.state = { running: false, run_error: "orch run: exit status 1" }
    renderPage()
    expect(screen.getByRole("alert")).toHaveTextContent("orch run: exit status 1")
    flow.state = undefined
  })

  it("sends a project with no tasks to the Plan page", () => {
    state.now = { ...base(), run: null, working: [], attention: [], waiting_for_budget: [], summary: { total: 0, done: 0, in_progress: 0, blocked: 0, backlog: 0 } }
    renderPage()
    expect(screen.getByRole("link", { name: "Plan the work" })).toHaveAttribute("href", "/work/plan")
  })

  it("shows the last finished run's receipt, with costs labelled by where they come from", () => {
    state.receipt = {
      markdown: "## orch run `run-6` — finished\n",
      summary: null,
      built_with: "Built with [orch](https://github.com/Guria-Studio/orch)",
      receipt: {
        run_id: "run-6", started_at: "2026-09-15T08:00:00Z", finished_at: "2026-09-15T10:05:00Z", finished: true,
        wall_seconds: 7500, agent_seconds: 3000, dispatches: 3, failed_attempts: 1, retries: 1,
        done: [{ task_id: "A", title: "Alpha" }, { task_id: "B", title: "Beta" }], blocked: [{ task_id: "C", title: "Gamma" }],
        providers: [
          { provider: "claude", dispatches: 2, tokens_in: 12000, tokens_out: 800, weighted_tokens: 4000, cost_usd: 1.25, estimated_cost_usd: 0, cost_source: "reported" },
          { provider: "codex", dispatches: 1, tokens_in: 3000, tokens_out: 200, weighted_tokens: 3200, cost_usd: 0.4, estimated_cost_usd: 0.4, cost_source: "estimated" },
          { provider: "gemini", dispatches: 1, tokens_in: 0, tokens_out: 0, weighted_tokens: 0, cost_usd: 0, estimated_cost_usd: 0, cost_source: "no_data" },
        ],
        total_cost_usd: 1.65, estimated_cost_usd: 0.4,
        prs: [{ task_id: "A", title: "Alpha", url: "https://github.com/x/y/pull/7", ci_status: "success" }],
      },
    }
    renderPage()
    const last = screen.getByRole("heading", { name: "Last run" }).closest("section")!
    // The design's label/value rows; tokens and cost are the run's totals.
    expect(within(last).getByText("2 tasks done")).toBeInTheDocument()
    expect(within(last).getByText(/1 blocked/)).toBeInTheDocument()
    expect(within(last).getByText("1 failed attempt")).toBeInTheDocument()
    expect(within(last).getByText("2h 5m wall clock · 50m of agents")).toBeInTheDocument()
    expect(within(last).getByText("1 PR, 1 passed CI")).toBeInTheDocument()
    expect(within(last).getByText("7,200 weighted · 16,000 raw")).toBeInTheDocument()
    expect(within(last).getByText("~$1.65")).toBeInTheDocument()
    expect(within(last).getByText("estimated")).toBeInTheDocument()
  })

  it("walks a new project to its first run, with the command for each unmet step", () => {
    state.now = { ...base(), run: null, working: [], attention: [], waiting_for_budget: [] }
    state.onboarding = {
      complete: false,
      items: [
        { id: "providers", done: false, optional: false, detail: "claude not on PATH", command: "orch doctor" },
        { id: "budget", done: true, optional: false, detail: "" },
        { id: "tasks", done: true, optional: false, detail: "" },
        { id: "vcs", done: false, optional: true, detail: "", link: "/delivery/ci" },
        { id: "first_run", done: false, optional: false, detail: "", command: "orch run" },
      ],
    }
    renderPage()
    const card = screen.getByRole("heading", { name: "Get to your first run" }).closest("section")!
    expect(within(card).getByText("2 of 4 required")).toBeInTheDocument()
    expect(within(card).getByText("claude not on PATH")).toBeInTheDocument()
    expect(within(card).getByText("orch doctor")).toBeInTheDocument()
    expect(within(card).getByText("orch run")).toBeInTheDocument()
    expect(within(card).getByText("Needed only for worktrees and automatic PRs.")).toBeInTheDocument()
    // The checklist replaces the bare "has not run yet" line.
    expect(screen.queryByText(/This project has not run yet/)).not.toBeInTheDocument()
    fireEvent.click(within(card).getByRole("button", { name: "Check again" }))
    expect(refetch).toHaveBeenCalled()
  })
  // The panel shows the providers the project uses; the Budget page keeps them all.
  it("shows only the budget windows of providers the project uses", async () => {
    renderPage()
    const budget = await screen.findByRole("region", { name: /budget/i })
    expect(within(budget).getByText(/claude/)).toBeInTheDocument()
    expect(within(budget).queryByText(/muse/)).not.toBeInTheDocument()
  })
})

describe("NowPage in Portuguese", () => {
  afterEach(() => setLanguage("en"))

  // Every section at once — working, attention, budget, onboarding — so an
  // English string left outside the dictionary shows up here.
  it("leaves no English on the page", () => {
    state.now = base()
    state.receipt = undefined
    state.onboarding = {
      complete: false,
      items: [
        { id: "providers", done: false, optional: false, detail: "", command: "orch doctor" },
        { id: "vcs", done: false, optional: true, detail: "", link: "/delivery/ci" },
      ],
    }
    setLanguage("pt")
    const { container } = renderPage()
    expect(screen.getByRole("heading", { name: "Trabalhando agora" })).toBeInTheDocument()
    expect(screen.getByText("29.394 / 480.000 tokens")).toBeInTheDocument()
    expect(englishLeaks(visibleText(container), "pt")).toEqual([])
  })

  it("says the next run's estimate in Portuguese", () => {
    estimate = {
      tasks: ["A"], cost_usd: 0.75, cost_by_backend: { claude: 0.75 }, wall_s: 600, critical_path_s: 600,
      slots: 4, past_attempts: 0, attempts_per_task: 1, confidence: "none",
    }
    state.now = { ...base(), run: null, working: [], attention: [], waiting_for_budget: [] }
    state.onboarding = undefined
    setLanguage("pt")
    const { container } = renderPage()
    expect(screen.getByText(/Próxima execução: ≈ 1 tarefa ·/)).toBeInTheDocument()
    expect(screen.getByText("Ainda sem histórico: é uma estimativa aproximada")).toBeInTheDocument()
    expect(englishLeaks(visibleText(container), "pt")).toEqual([])
    estimate = undefined
  })
})

const item = (reason: NowAttentionItem["reason"], task_id: string, title: string, detail = ""): NowAttentionItem => ({
  task_id, title, reason, since: "2026-09-16T11:30:00Z", detail,
})

// One item of each reason, in the server's order (most urgent first).
function sevenReasons(): Now {
  return {
    ...base(),
    needs_attention: {
      total: 7,
      items: [
        item("run_died", "", ""),
        item("question", "F4.T1", "Choose the currency"),
        item("blocked", "F2.T3", "DELETE /items/{id}", "needs a product decision"),
        item("stalled", "F2.T2", "POST /items"),
        item("looping", "F4.T2", "Webhook retries"),
        item("ci_failing", "F4.T3", "Invoice totals"),
        item("budget_wait", "F3.T1", "Cursor pagination", "blocked-by-budget:codex"),
      ],
    },
  }
}

const attentionSection = () => screen.getByRole("heading", { name: "Needs your attention" }).closest("section")!

function ended(end: Partial<NonNullable<Now["run"]>>): Now {
  const now = base()
  return { ...now, working: [], run: { ...now.run!, status: "ended", updated_at: "2026-09-16T11:00:00Z", ...end } }
}

describe("NowPage: how the run ended", () => {
  beforeEach(() => {
    state.onboarding = { complete: true, items: [] }
    state.receipt = undefined
  })

  it.each([
    ["finished", "Run run-7 finished 2 hours ago"],
    ["stopped", "Run run-7 was stopped by you 2 hours ago"],
    ["stuck", "Run run-7 got stuck 2 hours ago"],
    ["failed", "Run run-7 failed 2 hours ago"],
    ["died", "Run run-7 died 2 hours ago: its process is gone"],
  ])("says a %s run in its own words", (end_reason, words) => {
    state.now = ended({ end_reason, ended_at: "2026-09-16T10:00:00Z" })
    renderPage()
    expect(screen.getByText(words)).toBeInTheDocument()
  })

  it("keeps today's word for an ended run with no reason", () => {
    state.now = ended({})
    renderPage()
    expect(screen.getByText("Last run run-7 ended 1 hour ago")).toBeInTheDocument()
  })

  it("shows the end's detail under the pill, whole in its title", () => {
    const end_detail = "no task can start: F2.T3 is blocked and every other one waits for it"
    state.now = ended({ end_reason: "stuck", ended_at: "2026-09-16T10:00:00Z", end_detail })
    renderPage()
    expect(screen.getByText(end_detail)).toHaveAttribute("title", end_detail)
  })
})

describe("NowPage: what needs you, from the server's list", () => {
  beforeEach(() => {
    state.onboarding = { complete: true, items: [] }
    state.receipt = undefined
    state.now = sevenReasons()
  })

  it("renders the seven reasons in the server's order, each with its action", () => {
    renderPage()
    const rows = within(attentionSection()).getAllByRole("listitem")
    const want = [
      /The run died/, /Choose the currency/, /needs a product decision/, /Stalled: no output/,
      /Looping: same call/, /CI failed/, /Waiting for codex's budget window, resets in 2 hours/,
    ]
    expect(rows).toHaveLength(want.length)
    want.forEach((w, i) => expect(rows[i]).toHaveTextContent(w))
    expect(rows[0]).toHaveTextContent("Starting a run goes on from where it was.")
    expect(within(rows[2]).getByRole("button", { name: "Unblock" })).toBeInTheDocument()
    expect(rows[2]).toHaveTextContent("blocked 30 minutes ago")
    expect(within(rows[3]).getByText("orch task stop --id F2.T2")).toBeInTheDocument()
    expect(within(rows[4]).getByText("orch task stop --id F4.T2")).toBeInTheDocument()
    expect(within(rows[5]).getByRole("link", { name: "Invoice totals" })).toHaveAttribute("href", "/work/tasks/F4.T3")
    expect(within(attentionSection()).getAllByRole("button", { name: "Unblock" })).toHaveLength(1)
  })

  it("links a question to its task and offers no Unblock", () => {
    renderPage()
    const row = within(attentionSection()).getAllByRole("listitem")[1]
    expect(within(row).getByRole("link", { name: "Choose the currency" })).toHaveAttribute("href", "/work/tasks/F4.T1")
    expect(within(row).queryByRole("button", { name: "Unblock" })).not.toBeInTheDocument()
  })

  it("gives a died run no task link", () => {
    renderPage()
    const row = within(attentionSection()).getAllByRole("listitem")[0]
    expect(within(row).queryByRole("link")).not.toBeInTheDocument()
  })

  it("lists a budget wait and does not count it", () => {
    renderPage()
    const section = attentionSection()
    expect(within(section).getByText("Cursor pagination")).toBeInTheDocument()
    expect(within(section).getByText("6")).toBeInTheDocument()
    expect(within(section).queryByText("7")).not.toBeInTheDocument()
  })

  it("says how many more there are than it lists", () => {
    const items = Array.from({ length: 50 }, (_, i) => item("ci_failing", `T${i}`, `Task ${i}`))
    state.now = { ...base(), needs_attention: { items, total: 60 } }
    renderPage()
    expect(within(attentionSection()).getByText("and 10 more")).toBeInTheDocument()
    // base()'s F3.T1 waits for a budget and is one of the ten left out.
    expect(within(attentionSection()).getByText("59")).toBeInTheDocument()
  })

  const waits = (n: number, prefix = "W") =>
    Array.from({ length: n }, (_, i) => ({ task_id: `${prefix}${i}`, provider: "codex", reset_at: "2026-09-16T14:00:00Z", reason: "blocked-by-budget:codex" }))

  it("does not count the budget waits a cut list leaves out", () => {
    const items = Array.from({ length: 50 }, (_, i) => item("ci_failing", `T${i}`, `Task ${i}`))
    state.now = { ...base(), needs_attention: { items, total: 60 }, waiting_for_budget: waits(10) }
    renderPage()
    expect(within(attentionSection()).getByText("50")).toBeInTheDocument()
  })

  it("never counts fewer than the urgent items it lists", () => {
    const items = Array.from({ length: 50 }, (_, i) => item("ci_failing", `T${i}`, `Task ${i}`))
    state.now = { ...base(), needs_attention: { items, total: 52 }, waiting_for_budget: waits(8) }
    renderPage()
    expect(within(attentionSection()).getByText("50")).toBeInTheDocument()
  })

  it("dates and explains a blocked row by the item, before the older row", () => {
    state.now = { ...base(), needs_attention: { items: [item("blocked", "F2.T3", "DELETE /items/{id}", "held by hand")], total: 1 } }
    renderPage()
    const row = within(attentionSection()).getByRole("listitem")
    expect(row).toHaveTextContent("blocked 30 minutes ago · held by hand")
    expect(row).not.toHaveTextContent("needs a product decision")
  })

  it("falls back to the older row when the item has no time or reason", () => {
    state.now = { ...base(), needs_attention: { items: [{ ...item("blocked", "F2.T3", "DELETE /items/{id}"), since: "" }], total: 1 } }
    renderPage()
    expect(within(attentionSection()).getByRole("listitem")).toHaveTextContent("blocked 3 hours ago · needs a product decision")
  })

  it("takes an empty list as nothing to do, whatever the older fields say", () => {
    state.now = { ...base(), needs_attention: { items: [], total: 0 } }
    renderPage()
    expect(within(attentionSection()).getByText(/Nothing needs you/)).toBeInTheDocument()
    expect(within(attentionSection()).queryByRole("listitem")).not.toBeInTheDocument()
  })
})

describe("NowPage: nothing on the list, after a run that ended", () => {
  const nothing = { items: [], total: 0 }

  beforeEach(() => {
    state.onboarding = { complete: true, items: [] }
    state.receipt = undefined
  })
  afterEach(() => setLanguage("en"))

  it.each(["stuck", "failed"])("does not say that nothing needs you when it ended %s", (end_reason) => {
    state.now = { ...ended({ end_reason }), needs_attention: nothing }
    renderPage()
    expect(within(attentionSection()).getByText(/No task is waiting for you, but the run stopped before it finished/)).toBeInTheDocument()
    expect(screen.queryByText(/Nothing needs you/)).not.toBeInTheDocument()
  })

  it.each(["finished", "stopped", undefined])("says so when it ended %s", (end_reason) => {
    state.now = { ...ended({ end_reason }), needs_attention: nothing }
    renderPage()
    expect(within(attentionSection()).getByText(/Nothing needs you/)).toBeInTheDocument()
  })

  it("says so when what the run left was done since", () => {
    const now = ended({ end_reason: "stuck" })
    state.now = { ...now, needs_attention: nothing, summary: { ...now.summary, done: now.summary.total } }
    renderPage()
    expect(within(attentionSection()).getByText(/Nothing needs you/)).toBeInTheDocument()
  })

  it.each([
    ["es", /Ninguna tarea te espera, pero la corrida/],
    ["pt", /Nenhuma tarefa espera por você, mas a execução/],
  ] as const)("says it in %s", (lang, words) => {
    setLanguage(lang)
    state.now = { ...ended({ end_reason: "failed" }), needs_attention: nothing }
    const { container } = renderPage()
    expect(screen.getByText(words)).toBeInTheDocument()
    expect(englishLeaks(visibleText(container), lang)).toEqual([])
  })
})

describe("NowPage without needs_attention", () => {
  beforeEach(() => {
    state.onboarding = { complete: true, items: [] }
    state.receipt = undefined
  })

  const quiet = (): Now => ({ ...base(), attention: [], waiting_for_budget: [] })

  it("does not say nothing needs you when the run died", () => {
    state.now = { ...quiet(), working: [], run: { ...base().run!, status: "ended", end_reason: "died" } }
    renderPage()
    expect(screen.queryByText(/Nothing needs you/)).not.toBeInTheDocument()
  })

  it("does not say nothing needs you while an agent loops", () => {
    const now = quiet()
    now.working = [{ ...now.working[0], looping: true }]
    state.now = now
    renderPage()
    expect(screen.queryByText(/Nothing needs you/)).not.toBeInTheDocument()
  })
})

describe("NowPage in Spanish and Portuguese with the new rows", () => {
  afterEach(() => setLanguage("en"))

  it.each(["es", "pt"] as const)("leaves no English on the page in %s", (lang) => {
    state.onboarding = { complete: true, items: [] }
    state.receipt = undefined
    setLanguage(lang)
    for (const end_reason of ["finished", "stopped", "stuck", "failed", "died"]) {
      const now = sevenReasons()
      now.run = { ...now.run!, status: "ended", end_reason, ended_at: "2026-09-16T10:00:00Z" }
      now.needs_attention!.total = 9
      // A budget wait the waiting list does not name, too.
      now.waiting_for_budget = end_reason === "died" ? [] : now.waiting_for_budget
      state.now = now
      const { container } = renderPage()
      expect(englishLeaks(visibleText(container), lang)).toEqual([])
      cleanup()
    }
  })
})

describe("formatElapsed", () => {
  it("reads like a clock", () => {
    expect(formatElapsed(37_000)).toBe("0:37")
    expect(formatElapsed(401_000)).toBe("6:41")
    expect(formatElapsed(3_729_000)).toBe("1:02:09")
    expect(formatElapsed(-5)).toBe("0:00")
  })

})

describe("NowPage: a model server that is down", () => {
  const detail = "http://127.0.0.1:8080 (down): pi/qwen-local"
  const items = [
    item("question", "F4.T1", "Choose the currency"),
    item("server_down", "F2.T3", "DELETE /items/{id}", detail),
    item("server_down", "F2.T3", "DELETE /items/{id}", "http://127.0.0.1:8081 (failing): pi/devstral"),
    item("blocked", "F2.T3", "DELETE /items/{id}", "needs a product decision"),
  ]

  beforeEach(() => {
    state.onboarding = { complete: true, items: [] }
    state.receipt = undefined
    state.now = { ...base(), needs_attention: { items, total: 4 } }
  })
  afterEach(() => setLanguage("en"))

  it.each([
    ["en", "Model server not available: ", "is not answering", "keeps failing"],
    ["es", "Servidor del modelo no disponible: ", "no responde", "sigue fallando"],
    ["pt", "Servidor do modelo indisponível: ", "não responde", "continua falhando"],
  ] as const)("says it in %s, in the server's order", (lang, words, down, failing) => {
    setLanguage(lang)
    const { container } = renderPage()
    const text = container.textContent ?? ""
    const line = `${words}http://127.0.0.1:8080 (${down}): pi/qwen-local`
    expect(text).toContain(line)
    expect(text).toContain(`(${failing}): pi/devstral`)
    expect(text.indexOf(line)).toBeGreaterThan(text.indexOf("Choose the currency"))
    expect(text.indexOf(line)).toBeLessThan(text.indexOf("needs a product decision"))
    expect(text).not.toMatch(/server_down|\((down|failing)\)/)
  })

  it.each([
    ["en", "rejects the key"],
    ["es", "rechaza la clave"],
    ["pt", "recusa a chave"],
  ] as const)("says a rejected key in %s", (lang, words) => {
    setLanguage(lang)
    state.now = { ...base(), needs_attention: { items: [item("server_down", "F2.T3", "", "http://a:1 (key): pi/a, pi/b")], total: 1 } }
    renderPage()
    expect(document.body.textContent).toContain(`http://a:1 (${words}): pi/a, pi/b`)
  })

  it("shows a detail of another shape as it is", () => {
    state.now = { ...base(), needs_attention: { items: [item("server_down", "F2.T3", "", "http://a:1: pi/a")], total: 1 } }
    renderPage()
    expect(within(attentionSection()).getByTitle("Model server not available: http://a:1: pi/a")).toBeInTheDocument()
  })

  it("counts each server, two found by one task, under keys of their own", () => {
    const errors = vi.spyOn(console, "error")
    renderPage()
    const section = attentionSection()
    expect(within(section).getByText("4")).toBeInTheDocument()
    expect(within(section).getByTitle("Model server not available: http://127.0.0.1:8080 (is not answering): pi/qwen-local")).toBeInTheDocument()
    expect(errors.mock.calls.flat().join(" ")).not.toContain("same key")
    errors.mockRestore()
  })

  it("does not take a server's task as listed when counting budget waits", () => {
    const many = Array.from({ length: 50 }, (_, i) => item("ci_failing", `T${i}`, `Task ${i}`))
    many[0] = item("server_down", "F3.T1", "Cursor pagination", detail)
    state.now = { ...base(), needs_attention: { items: many, total: 60 } }
    renderPage()
    // base()'s F3.T1 waits for a budget and is one of the ten left out.
    expect(within(attentionSection()).getByText("59")).toBeInTheDocument()
  })
})
