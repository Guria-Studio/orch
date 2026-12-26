import axios from "axios"
import { t } from "@/i18n"
import { PROJECT_BASE, TOKEN_KEY } from "@/lib/base"
import { isWithheld } from "@/lib/errors"
import type {
  Portfolio,
  ProjectConfig,
  TunnelCapabilities,
  TunnelProviderId,
  TunnelStatus,
} from "@/lib/types"

// API base URL resolution:
// 1. If VITE_API_BASE_URL is set in .env.local (dev split-origin): use it
// 2. Otherwise (production): use window.location.origin (same-origin, port-agnostic)
// 3. Server-side fallback (for build-time or non-browser contexts): use 7420
// A project of a portfolio is served under its own prefix, which goes after any
// of them (lib/base.ts).
//
// IMPORTANT: .env.local should ONLY be used for development. The production
// build must NOT have VITE_API_BASE_URL set to prevent hardcoding 7420 into
// the bundle (which breaks multi-port and cross-origin scenarios).
export const API_BASE_URL =
  (import.meta.env.VITE_API_BASE_URL ??
    (typeof window !== "undefined" ? window.location.origin : "http://127.0.0.1:7420")) + PROJECT_BASE

/**
 * Returns the current bearer token from localStorage (or null).
 *
 * Shared between the axios request interceptor and manual fetch call sites
 * (e.g. SSE streaming, which cannot use axios). Do NOT read the token from
 * localStorage anywhere else — always route through this helper so the token
 * key stays defined in one place.
 */
export function getToken(): string | null {
  if (typeof window === "undefined") return null
  return window.localStorage.getItem(TOKEN_KEY)
}

export const apiClient = axios.create({
  baseURL: API_BASE_URL,
})

apiClient.interceptors.request.use((config) => {
  const token = getToken()
  if (token) {
    config.headers = config.headers ?? {}
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

/**
 * A 200 whose body is not JSON: a page of HTML where data was asked for, from a
 * proxy in between or a server with no such route. axios hands the text over as
 * if it were the data, and the first `data.releases.some` of a component took
 * the whole page down.
 */
export class NotJSONError extends Error {
  constructor() {
    super(t("errors.not_json"))
    this.name = "NotJSONError"
  }
}

apiClient.interceptors.response.use(
  (response) => {
    // Every route the page reads answers a JSON object; the one read as text
    // (the receipt's SVG) asks for it with responseType.
    if (typeof response.data === "string" && response.config.responseType !== "text") throw new NotJSONError()
    return response
  },
  (error) => {
    if (error?.response?.status === 401) {
      if (typeof window !== "undefined") {
        window.localStorage.removeItem(TOKEN_KEY)
        const login = `${PROJECT_BASE}/login`
        if (window.location.pathname !== login) {
          window.location.href = login
        }
      }
    }
    return Promise.reject(error)
  },
)

export async function getProjectConfig(): Promise<ProjectConfig> {
  const { data } = await apiClient.get<ProjectConfig>("/api/config")
  return data
}

/**
 * Every operator write (tunnel, steer, task edits, findings) hits the same
 * loopback gate and answers an identical 403 `detail: "loopback only"` when
 * the request did not come from this machine (#617). One mapping here means
 * every write button that surfaces `detail` as its error gets the same
 * actionable message instead of the bare gate string, without each call
 * site repeating it. So does a write that a portfolio withholds.
 */
function friendlyDetail(detail: string | undefined): string | undefined {
  if (isWithheld(detail)) return t("errors.not_in_portfolio")
  if (detail !== "loopback only") return detail
  return "This only works from this machine: open the dashboard at http://127.0.0.1:<port> " +
    "(e.g. via `ssh -L`), or run the matching `orch` command in a terminal there."
}

/**
 * Dashboard tunnel. `/capabilities` always answers 200; `/status`, `/start`
 * and `/stop` answer only the local operator. Start and stop resolve with the
 * new status; a refusal rejects with the server's `detail` as the message.
 */
export async function getTunnelCapabilities(): Promise<TunnelCapabilities> {
  const { data } = await apiClient.get<TunnelCapabilities>(
    "/api/tunnel/capabilities",
  )
  return data
}

export async function getTunnelStatus(): Promise<TunnelStatus> {
  const { data } = await apiClient.get<TunnelStatus>("/api/tunnel/status")
  return data
}

async function tunnelAction(action: "start" | "stop" | "enable", body?: object): Promise<TunnelStatus> {
  try {
    const { data } = await apiClient.post<TunnelStatus>(`/api/tunnel/${action}`, body)
    return data
  } catch (err) {
    const detail = (err as { response?: { data?: { detail?: string } } })?.response?.data?.detail
    throw new Error(friendlyDetail(detail) ?? (err instanceof Error ? err.message : `could not ${action} the tunnel`))
  }
}

export const startTunnel = (provider: TunnelProviderId) => tunnelAction("start", { provider })
export const stopTunnel = () => tunnelAction("stop")
/** Writes tunnel.enabled: true to config.yaml and turns sharing on in this dashboard, no restart (#548). */
export const enableTunnel = () => tunnelAction("enable")

/** What `POST /api/task/{id}/stop` did (project.StopResult). */
export interface StopResult {
  task_id: string
  requested: boolean
  hold: boolean
  from?: string
  to?: string
  message: string
}

/**
 * The operator's stop and note controls (#356). Local operator only, like the
 * tunnel controls; a refusal rejects with the server's `detail`.
 */
async function steer<T>(id: string, action: "stop" | "note", body: { hold?: boolean; note?: string }): Promise<T> {
  try {
    const { data } = await apiClient.post<T>(`/api/task/${encodeURIComponent(id)}/${action}`, body)
    return data
  } catch (err) {
    const detail = (err as { response?: { data?: { detail?: string } } })?.response?.data?.detail
    throw new Error(friendlyDetail(detail) ?? (err instanceof Error ? err.message : `could not ${action} ${id}`))
  }
}

export const stopTask = (id: string, hold: boolean, note: string) => steer<StopResult>(id, "stop", { hold, note })
export const noteTask = (id: string, note: string) => steer<{ message: string }>(id, "note", { note })

/** One file of a task's change (`GET /api/task/{id}/diff`). */
export interface DiffFile {
  path: string
  old_path?: string
  additions: number
  deletions: number
  binary?: boolean
  /** The file's hunks, from its first `@@` line. */
  patch: string
  truncated?: boolean
}

export interface TaskDiff {
  task_id: string
  base: string
  branch: string
  files: DiffFile[]
}

export async function getTaskDiff(id: string): Promise<TaskDiff> {
  const { data } = await apiClient.get<TaskDiff>(`/api/task/${encodeURIComponent(id)}/diff`)
  return data
}

/** The Changes tab's review (#454): Accept is `orch task accept`, Send back `orch task note --retry`. */
export const acceptTask = (id: string) => taskWrite<{ message: string }>("post", `/api/task/${encodeURIComponent(id)}/accept`, {})
export const sendBackTask = (id: string, note: string) =>
  taskWrite<{ message: string }>("post", `/api/task/${encodeURIComponent(id)}/note`, { note, retry: true })

/** Answers the question the task's agent asked with orch_ask: `orch task answer`. */
export const answerTask = (id: string, answer: string) =>
  taskWrite<{ message: string }>("post", `/api/task/${encodeURIComponent(id)}/answer`, { answer })

/** A task's definition fields, as `PATCH /api/task/{id}` takes them; unset ones stay. */
export interface TaskFields {
  title?: string
  description?: string
  model?: string
  reason?: string
  spec_ref?: string
  phase?: number
  estimate_hours?: number
  dependencies?: string[]
  files?: string[]
}

/**
 * The operator's task management (v0.22): add, edit and move a task through
 * the same editor as `orch task add|edit`. Local operator only, like steer; a
 * refused edit (an unknown dependency, a cycle, a model with no route) rejects
 * with the server's `detail`.
 */
async function taskWrite<T>(method: "post" | "patch" | "delete", path: string, body: object): Promise<T> {
  try {
    const { data } = await apiClient.request<T>({ method, url: path, data: body })
    return data
  } catch (err) {
    const detail = (err as { response?: { data?: { detail?: string } } })?.response?.data?.detail
    throw new Error(friendlyDetail(detail) ?? (err instanceof Error ? err.message : `${method} ${path} failed`))
  }
}

export const addTask = (task: TaskFields & { id: string; backlog?: boolean }) =>
  taskWrite<{ task_id: string; status: string }>("post", "/api/tasks", task)
/** Turns a provider off or back on, as `orch provider disable|enable` does; its tasks wait while off. */
export const setProvider = (backend: string, disabled: boolean, reason = "") =>
  taskWrite<{ backend: string; disabled: boolean }>("post", `/api/provider/${encodeURIComponent(backend)}/${disabled ? "disable" : "enable"}`, { reason })
/** Files a queued finding on orch's repo with the operator's gh, as `orch findings send` does (#536). */
export const sendFinding = (id: number) => taskWrite<{ id: number; status: string; url: string }>("post", `/api/findings/${id}/send`, {})
/** Drops a queued finding without sending it, as `orch findings dismiss` does. */
export const dismissFinding = (id: number) => taskWrite<{ id: number; status: string }>("post", `/api/findings/${id}/dismiss`, {})
export const editTask = (id: string, fields: TaskFields) =>
  taskWrite<{ message: string }>("patch", `/api/task/${encodeURIComponent(id)}`, fields)
/** A lesson as the Knowledge page writes it (#453); the server fills id and date. */
export interface LessonFields {
  title: string
  body: string
  area?: string[]
  tags?: string[]
  task?: string
  source?: string
}

/** The Knowledge page's writes: the same knowledge.Editor as `orch knowledge add|rm`, local operator only. */
export const addLesson = (l: LessonFields) => taskWrite<{ id: string }>("post", "/api/knowledge", l)
export const editLesson = (id: string, l: LessonFields) => taskWrite<{ id: string }>("patch", `/api/knowledge/${encodeURIComponent(id)}`, l)
export const removeLesson = (id: string) => taskWrite<{ lesson: string }>("delete", `/api/knowledge/${encodeURIComponent(id)}`, {})
/** A curation (#452) as `orch knowledge curate` shows it before asking: its task and what it would do and cost. */
export interface Curation {
  task: string
  estimate: string
}
/** Curate now: the estimate, dispatching nothing; then, confirmed, the curation runs in the background. */
export const curateEstimate = () => taskWrite<Curation>("post", "/api/knowledge/curate/estimate", {})
export const startCuration = () => taskWrite<Curation>("post", "/api/knowledge/curate", {})
/** Moves a task from its page's status control (Kanban has no drag-and-drop); `blocked` needs a note (the reason). A running task is stopped, not moved. */
export const moveTask = (id: string, status: string, note = "") =>
  taskWrite<StopResult>("post", `/api/task/${encodeURIComponent(id)}/status`, { status, note })

/**
 * Thrown by `getPortfolio` when `/api/portfolio` answered with something
 * that isn't a portfolio payload — a single-project dashboard has no
 * route registered for it at all, so the request falls through to the
 * SPA's own catch-all and comes back **200 with the HTML shell**, not a
 * 404. Caught this via opus's review of this PR: axios treats a 200 as
 * success regardless of body, so without this check `getPortfolio` would
 * resolve with a string where a `Portfolio` was promised, and the very
 * first read of `.projects.length` downstream would throw a TypeError
 * instead of the page ever reaching its "portfolio mode is off" branch.
 *
 * Deliberately not an `AxiosError` — the failure isn't in the transport,
 * it's in the body — but `isPortfolioDisabled` (usePortfolio.ts) treats
 * this exactly like the real 404 the dashboard is supposed to send once
 * it registers the route, so this is defense in depth against "the
 * server sent something that isn't my type" generally (a proxy, a
 * redirect, an older binary), not only against today's specific gap.
 */
export class PortfolioShapeError extends Error {
  constructor() {
    super(
      "`/api/portfolio` did not return a portfolio payload — likely the " +
        "SPA's own HTML shell, meaning this dashboard has no portfolio " +
        "route registered (not started with --portfolio)",
    )
    this.name = "PortfolioShapeError"
  }
}

/**
 * G8.5 — `/api/portfolio`. Rejects (via apiClient, so as an axios error
 * carrying `response.status === 404`, OR a `PortfolioShapeError` — see
 * its own doc comment) when the dashboard wasn't started with
 * `--portfolio` — see usePortfolio.isPortfolioDisabled, the one place
 * either shape is interpreted rather than treated as a generic fetch
 * failure.
 */
export async function getPortfolio(): Promise<Portfolio> {
  const { data } = await apiClient.get<Portfolio | unknown>("/api/portfolio")
  if (!data || !Array.isArray((data as Portfolio).projects)) {
    throw new PortfolioShapeError()
  }
  return data as Portfolio
}
