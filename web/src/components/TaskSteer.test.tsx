import "@testing-library/jest-dom/vitest"
import { act, fireEvent, render, screen } from "@testing-library/react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { TaskSteer } from "@/components/TaskSteer"
import type { Task } from "@/lib/types"

const whoami = vi.fn()
vi.mock("@/hooks/useWhoami", () => ({ useWhoami: () => whoami() }))
const stopTask = vi.fn()
const noteTask = vi.fn()
const moveTask = vi.fn()
const answerTask = vi.fn()
vi.mock("@/lib/api", () => ({
  stopTask: (...a: unknown[]) => stopTask(...a),
  noteTask: (...a: unknown[]) => noteTask(...a),
  moveTask: (...a: unknown[]) => moveTask(...a),
  answerTask: (...a: unknown[]) => answerTask(...a),
}))

const task = { id: "F1.T2", status: "in-progress" } as Task

function renderSteer(t: Task = task) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <TaskSteer task={t} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  whoami.mockReturnValue({ data: { profile: "operator" } })
  stopTask.mockReset()
  noteTask.mockReset()
})

describe("TaskSteer", () => {
  // orch_ask: the agent's question, answered with one of its options or in the
  // operator's own words.
  it("shows the agent's question and answers it with an option or the text", async () => {
    answerTask.mockResolvedValue({ message: "F1.T2 blocked -> todo" })
    const asked = { id: "F1.T2", status: "blocked", question: { text: "Which port?", options: ["8000", "8080"] } } as Task
    renderSteer(asked)
    expect(screen.getByText("Which port?")).toBeInTheDocument()
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "8080" }))
    })
    expect(answerTask).toHaveBeenCalledWith("F1.T2", "8080")

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "9000, it is free" } })
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Answer" }))
    })
    expect(answerTask).toHaveBeenLastCalledWith("F1.T2", "9000, it is free")
  })

  // #549: the hint promised "until you unblock it" with nothing to press.
  it("unblocks a held task back to todo, with the note", async () => {
    moveTask.mockResolvedValue({ message: "F1.T2: blocked → todo" })
    renderSteer({ id: "F1.T2", status: "blocked" } as Task)
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "go on" } })
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Unblock" }))
    })
    expect(moveTask).toHaveBeenCalledWith("F1.T2", "todo", "go on")
    expect(screen.getByRole("status")).toHaveTextContent("blocked → todo")
  })

  // #549: no CLI verb is called "redirect"; the button says what it does,
  // which is `orch task stop --note`.
  it("names the stop that dispatches again by what it does", () => {
    renderSteer()
    expect(screen.getByRole("button", { name: "Stop and retry with the note" })).toBeInTheDocument()
    expect(screen.getByText(/orch task stop --note/)).toBeInTheDocument()
  })

  it("is not shown to a stakeholder", () => {
    whoami.mockReturnValue({ data: { profile: "stakeholder" } })
    const { container } = renderSteer()
    expect(container).toBeEmptyDOMElement()
  })

  it("stops and holds a running task with the note, and shows the answer", async () => {
    stopTask.mockResolvedValue({ message: "stop requested: the running orch run ends F1.T2's attempt" })
    renderSteer()
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "wait for the API" } })
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Stop and hold" }))
    })
    expect(stopTask).toHaveBeenCalledWith("F1.T2", true, "wait for the API")
    expect(screen.getByRole("status")).toHaveTextContent("stop requested")
  })

  it("offers only the note on a task that is not running, and shows a refusal", async () => {
    noteTask.mockRejectedValue(new Error("loopback only"))
    renderSteer({ ...task, status: "todo" } as Task)
    expect(screen.queryByRole("button", { name: "Stop and hold" })).toBeNull()
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "use uv" } })
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Add note" }))
    })
    expect(noteTask).toHaveBeenCalledWith("F1.T2", "use uv")
    expect(screen.getByRole("alert")).toHaveTextContent("loopback only")
  })
})
