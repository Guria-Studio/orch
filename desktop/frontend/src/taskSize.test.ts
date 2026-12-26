import { afterEach, describe, expect, it } from "vitest";
import type { Task } from "./api";
import { setLanguage } from "./i18n";
import { adviceLines, isSmall } from "./taskSize";

const task = (more: Partial<Task> = {}): Task => ({
  id: "T1", phase: 1, title: "t", description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "", ...more,
});

const advised = task({
  task_size: "small",
  advice: [
    { kind: "size.files", value: 5, limit: 3 },
    { kind: "size.estimate", value: 2.5, limit: 1 },
    { kind: "estimate.missing", value: 0, limit: 0 },
  ],
});

afterEach(() => setLanguage("en"));

describe("a task's size and advice", () => {
  it.each([
    ["en", ["Names 5 files; a small task names up to 3.", "Estimated at 2.5h; a small task takes up to 1h.", "No estimate: its agent gets the default time limit."]],
    ["es", ["Nombra 5 archivos; una tarea pequeña nombra hasta 3.", "Estimada en 2,5h; una tarea pequeña toma hasta 1h.", "Sin estimación: su agente recibe el límite de tiempo por defecto."]],
    ["pt", ["Nomeia 5 arquivos; uma tarefa pequena nomeia até 3.", "Estimada em 2,5 h; uma tarefa pequena leva até 1 h.", "Sem estimativa: o agente recebe o limite de tempo padrão."]],
  ] as const)("says the three sentences in %s, with their numbers", (lang, lines) => {
    setLanguage(lang);
    expect(adviceLines(advised)).toEqual(lines);
  });

  it("shows a kind it does not know as the kind itself", () => {
    expect(adviceLines(task({ advice: [{ kind: "size.tokens", value: 9, limit: 1 }] }))).toEqual(["size.tokens"]);
  });

  it("reads small from task_size", () => {
    expect(isSmall(advised)).toBe(true);
  });

  // A task on a normal route, and every task of an orch older than the fields.
  it("is not small and has no sentences without the fields", () => {
    expect(isSmall(task())).toBe(false);
    expect(adviceLines(task())).toEqual([]);
  });
});
