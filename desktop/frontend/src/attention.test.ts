import { describe, expect, it } from "vitest";
import type { AttentionReason, NeedsAttentionItem, ProjectTasks, Task } from "./api";
import { needsOperator, railAttention, serverDownDetail } from "./attention";
import { setLanguage, t } from "./i18n";

function task(over: Partial<Task> & { id: string }): Task {
  return {
    phase: 1,
    title: `Task ${over.id}`,
    description: "",
    model: "claude/haiku",
    status: "todo",
    dependencies: [],
    files: [],
    last_updated: "2026-12-18T10:00:00Z",
    ...over,
  };
}

function project(over: Partial<ProjectTasks> & { tasks: Task[] }): ProjectTasks {
  return {
    project_id: "orch",
    project_name: "orch",
    root: "/work/orch",
    available: true,
    in_progress: 0,
    blocked: 0,
    done: 0,
    ...over,
  };
}

describe("needsOperator", () => {
  it("needsOperator: blocked with a question is question", () => {
    expect(needsOperator(task({ id: "T1", status: "blocked", question: { text: "Which DB?" } }))).toBe("question");
  });

  it("blocked without a question is null", () => {
    expect(needsOperator(task({ id: "T1", status: "blocked" }))).toBeNull();
  });

  it("in-progress and stalled is stalled", () => {
    expect(needsOperator(task({ id: "T1", status: "in-progress", stalled: true }))).toBe("stalled");
  });

  it("in-progress and not stalled is null", () => {
    expect(needsOperator(task({ id: "T1", status: "in-progress", stalled: false }))).toBeNull();
  });
});

describe("railAttention", () => {
  it("railAttention lists an in-progress task with failing CI as ci_failing", () => {
    const items = railAttention([project({ tasks: [task({ id: "T1", status: "in-progress", ci_status: "failure" })] })]);
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({ taskId: "T1", reason: "ci_failing" });
  });

  it("a done task with failing CI is not listed", () => {
    expect(railAttention([project({ tasks: [task({ id: "T1", status: "done", ci_status: "failure" })] })])).toEqual([]);
  });

  it("a question is listed", () => {
    const items = railAttention([project({ tasks: [task({ id: "T1", status: "blocked", question: { text: "Which DB?" } })] })]);
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({ taskId: "T1", reason: "question", title: "Task T1", projectName: "orch", projectRoot: "/work/orch", at: "2026-12-18T10:00:00Z" });
  });

  it("a stalled agent is listed", () => {
    const items = railAttention([project({ tasks: [task({ id: "T1", status: "in-progress", stalled: true })] })]);
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({ taskId: "T1", reason: "stalled" });
  });

  it("a task both stalled and failing CI is listed once, as stalled", () => {
    const items = railAttention([project({ tasks: [task({ id: "T1", status: "in-progress", stalled: true, ci_status: "failure" })] })]);
    expect(items).toHaveLength(1);
    expect(items[0].reason).toBe("stalled");
  });

  it("items are newest first", () => {
    const items = railAttention([
      project({
        tasks: [
          task({ id: "old", status: "blocked", question: { text: "q" }, last_updated: "2026-12-16T09:00:00Z" }),
          task({ id: "new", status: "in-progress", stalled: true, last_updated: "2026-12-18T09:00:00Z" }),
          task({ id: "mid", status: "in-progress", ci_status: "failure", last_updated: "2026-12-17T09:00:00Z" }),
        ],
      }),
    ]);
    expect(items.map((i) => i.taskId)).toEqual(["new", "mid", "old"]);
  });

  it("a server project's item carries its /r/ projectBase", () => {
    const items = railAttention([
      project({ project_id: "orch", server: "office", tasks: [task({ id: "T1", status: "in-progress", stalled: true })] }),
    ]);
    expect(items[0].projectBase).toBe("/r/office/p/orch");
  });

  it("no task needing the operator gives []", () => {
    const items = railAttention([
      project({ tasks: [task({ id: "T1", status: "todo" }), task({ id: "T2", status: "blocked" }), task({ id: "T3", status: "in-progress" })] }),
    ]);
    expect(items).toEqual([]);
  });
});

const item = (task_id: string, reason: AttentionReason, over: Partial<NeedsAttentionItem> = {}): NeedsAttentionItem => ({
  task_id,
  title: task_id && `Task ${task_id}`,
  reason,
  since: "2026-12-18T10:00:00Z",
  detail: "",
  ...over,
});
const served = (items: NeedsAttentionItem[], over: Partial<ProjectTasks> & { tasks?: Task[] } = {}): ProjectTasks =>
  project({ tasks: [], needs_attention: { items, total: items.length }, ...over });

describe("the server's answer", () => {
  it("is used instead of the page's rules: a task only the page would flag is absent", () => {
    const p = served([item("T2", "blocked", { detail: "no token" })], {
      tasks: [task({ id: "T1", status: "in-progress", stalled: true }), task({ id: "T2", status: "blocked" })],
    });
    expect(railAttention([p])).toEqual([
      { projectBase: "/p/orch", projectName: "orch", projectRoot: "/work/orch", taskId: "T2", title: "Task T2", reason: "blocked", at: "2026-12-18T10:00:00Z", detail: "no token" },
    ]);
  });

  it("orders two projects by urgency, then newest first", () => {
    const one = served([item("A", "blocked", { since: "2026-12-18T12:00:00Z" }), item("B", "ci_failing", { since: "2026-12-18T13:00:00Z" })]);
    const two = served([item("", "run_died", { since: "2026-12-10T00:00:00Z" }), item("C", "blocked", { since: "2026-12-18T14:00:00Z" })], { project_id: "web" });
    expect(railAttention([one, two]).map((i) => [i.projectBase, i.taskId, i.reason])).toEqual([
      ["/p/web", "", "run_died"],
      ["/p/web", "C", "blocked"],
      ["/p/orch", "A", "blocked"],
      ["/p/orch", "B", "ci_failing"],
    ]);
  });

  it("leaves a budget wait out", () => {
    expect(railAttention([served([item("A", "budget_wait")])])).toEqual([]);
  });

  it("an empty list is empty, whatever the tasks say", () => {
    expect(railAttention([served([], { tasks: [task({ id: "T1", status: "in-progress", stalled: true })] })])).toEqual([]);
  });

  it("needsOperator answers question, stalled, looping or null from the items", () => {
    const t = task({ id: "T1", status: "in-progress", stalled: true });
    expect(needsOperator(t, served([item("T1", "looping")]))).toBe("looping");
    expect(needsOperator(t, served([item("T1", "question")]))).toBe("question");
    expect(needsOperator(t, served([item("T1", "stalled")]))).toBe("stalled");
    expect(needsOperator(t, served([item("T1", "ci_failing")]))).toBeNull();
    expect(needsOperator(t, served([item("T9", "stalled")]))).toBeNull();
    expect(needsOperator(t, project({ tasks: [t] }))).toBe("stalled");
  });
});

describe("a list the server cut", () => {
  const cut = (items: NeedsAttentionItem[], tasks: Task[] = []) => project({ tasks, needs_attention: { items, total: items.length + 3 } });

  it("marks its items when what was left out can be urgent", () => {
    expect(railAttention([cut([item("A", "blocked")])])[0].more).toBe(true);
  });

  it("does not mark them when it holds a budget wait, so only waits were left out", () => {
    expect(railAttention([cut([item("A", "blocked"), item("B", "budget_wait")])])[0].more).toBeUndefined();
    expect(railAttention([served([item("A", "blocked")])])[0].more).toBeUndefined();
  });

  it("needsOperator reads a task that may have been left out by the page's rules", () => {
    const t = task({ id: "T1", status: "in-progress", stalled: true });
    expect(needsOperator(t, cut([item("A", "blocked")]))).toBe("stalled");
    expect(needsOperator(t, cut([item("A", "budget_wait")]))).toBeNull();
  });
});

describe("a reason from a newer server", () => {
  it("sorts last among the urgent ones, as other", () => {
    const p = served([item("N", "brand_new" as AttentionReason), item("", "run_died"), item("C", "ci_failing")]);
    expect(railAttention([p]).map((i) => [i.taskId, i.reason])).toEqual([
      ["", "run_died"],
      ["C", "ci_failing"],
      ["N", "other"],
    ]);
  });
});

describe("a looping task in /api/tasks", () => {
  it("is read by the page's rules", () => {
    const t = task({ id: "T1", status: "in-progress", looping: true });
    expect(needsOperator(t, project({ tasks: [t] }))).toBe("looping");
    expect(needsOperator(t, project({ tasks: [t], needs_attention: { items: [], total: 60 } }))).toBe("looping");
    expect(railAttention([project({ tasks: [t] })]).map((i) => i.reason)).toEqual(["looping"]);
  });
});

describe("a paused model server", () => {
  const down = item("T1", "server_down", { detail: "http://a:1 (down): pi/a" });

  it("is listed after a question and before a blocked task, beside the task's own item", () => {
    const p = served([item("T1", "blocked"), down, item("Q", "question")]);
    expect(railAttention([p]).map((i) => [i.taskId, i.reason])).toEqual([
      ["Q", "question"],
      ["T1", "server_down"],
      ["T1", "blocked"],
    ]);
  });

  it("does not hide what the task's own item asks of the operator", () => {
    const t = task({ id: "T1", status: "in-progress", stalled: true });
    expect(needsOperator(t, served([down, item("T1", "stalled")]))).toBe("stalled");
    expect(needsOperator(t, served([down]))).toBeNull();
    expect(needsOperator(t, project({ tasks: [t], needs_attention: { items: [down], total: 60 } }))).toBe("stalled");
  });

  it.each([
    ["en", "http://a:1 (is not answering): pi/a, pi/b", "rejects the key", "keeps failing"],
    ["es", "http://a:1 (no responde): pi/a, pi/b", "rechaza la clave", "sigue fallando"],
    ["pt", "http://a:1 (não responde): pi/a, pi/b", "recusa a chave", "continua falhando"],
  ] as const)("says the reason in words (%s)", (lang, down, key, failing) => {
    setLanguage(lang);
    expect(serverDownDetail("http://a:1 (down): pi/a, pi/b", t)).toBe(down);
    expect(serverDownDetail("http://a:1 (key): pi/a", t)).toBe(`http://a:1 (${key}): pi/a`);
    expect(serverDownDetail("http://a:1 (failing): pi/a", t)).toBe(`http://a:1 (${failing}): pi/a`);
    setLanguage("en");
  });

  it.each(["http://a:1: pi/a", "http://a:1 (brand_new): pi/a", ""])("shows a text of another shape as it is: %j", (detail) => {
    expect(serverDownDetail(detail, t)).toBe(detail);
  });
});
