// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { setLanguage } from "../i18n";
import { TaskChanges } from "./TaskChanges";
import { TaskEvidence } from "./TaskEvidence";
import { TestsView } from "./TestsView";

// What the verify events and the evidence now may carry, on the task's panels
// and the Tests view: a finding's level and category, why the first reviewer
// did not run, the files a person has to check and which E2E suite ran.

const project: ProjectTasks = { project_id: "app", project_name: "app", root: "/app", available: true, in_progress: 0, blocked: 1, done: 0, tasks: [] };
const task = { id: "T1", title: "t", status: "blocked", last_updated: "", merged_locally: false, dependencies: [] } as unknown as Task;
const markup = '<img src=x onerror="alert(1)">';

// Answers each read by the end of its path.
function serve(routes: Record<string, unknown>) {
  vi.stubGlobal("fetch", vi.fn((url: string) => {
    const hit = Object.entries(routes).find(([path]) => url.split("?")[0].endsWith(path));
    const body = JSON.stringify(hit?.[1] ?? {});
    return Promise.resolve({ ok: !!hit, status: hit ? 200 : 404, text: () => Promise.resolve(body), json: () => Promise.resolve(JSON.parse(body)) });
  }));
}

const verify = (extra: object) => ({ events: [{ ts: "2026-12-02T10:00:00Z", event_type: "verify_failed", task_id: "T1", raw: { extra: { attempt: 1, ...extra } } }] });
const changes = (extra: object, over: Partial<Task> = {}) => {
  serve({ "/diff": { task_id: "T1", base: "main", branch: "orch/T1", files: [] }, "/api/events": verify(extra), "/accept": { message: "T1 accepted: merged" } });
  return render(<TaskChanges project={project} task={{ ...task, ...over }} onChanged={() => {}} />);
};

const said = vi.hoisted(() => vi.fn());
vi.mock("../toasts", () => ({ toast: said, toastError: said }));

afterEach(() => {
  cleanup();
  said.mockClear();
  vi.unstubAllGlobals();
  setLanguage("en");
});

describe("the Changes panel", () => {
  it("shows level and category beside a finding, the fallback reason and the files to check, all as text", async () => {
    const view = changes({ review_fallback: `OCR ${markup}`, needs_person: ["a.spec.ts", markup], findings: [{ severity: "blocking", level: "high", category: `sec ${markup}`, title: markup }] });
    await screen.findByText("High");
    const panel = view.container.textContent!;
    expect(panel).toContain(`sec ${markup}`);
    expect(panel).toContain(`Another reviewer was used: OCR ${markup}`);
    expect(panel).toContain(`A test that had failed was changed or did not run. Check: a.spec.ts, ${markup}`);
    expect(view.container.querySelector("img")).toBeNull();
  });

  it("shows none of them for an older event, nor a level it does not know", async () => {
    const view = changes({ findings: [{ severity: "blocking", level: "apocalyptic", title: "nil map" }] });
    await screen.findByText("nil map");
    expect(view.container.textContent).not.toMatch(/apocalyptic|delivery\.|Another reviewer|did not run/);
  });

  it("stops asking once the task is no longer blocked", async () => {
    const view = changes({ needs_person: ["a.spec.ts"], findings: [{ title: "nil map" }] }, { status: "todo" });
    await screen.findByText("nil map");
    expect(view.container.textContent).not.toContain("a.spec.ts");
  });
});

describe("the verdict of a verify that stopped for a person", () => {
  it.each([
    ["en", "Verify stopped at attempt 1: a test needs your look, so the task waits for you"],
    ["es", "La verificación paró en el intento 1: hay un test que tienes que mirar, así que la tarea te espera"],
    ["pt", "A verificação parou na tentativa 1: há um teste que você precisa ver, então a tarefa espera por você"],
  ] as const)("says in %s that the task waits for the person", async (lang, sentence) => {
    setLanguage(lang);
    changes({ sent_back: false, needs_person: ["a.spec.ts"] });
    await screen.findByText(sentence);
    expect(document.body.textContent).not.toMatch(/send-back was left/);
  });

  it("reads as before without the field", async () => {
    changes({ sent_back: false });
    await screen.findByText("Verify failed attempt 1; no send-back was left, so the task was blocked");
  });
});

// Accept on a task stopped over its tests merges nothing (F30.2.T6): it
// approves the change and the work is checked again.
describe("accepting a task that needs a person", () => {
  async function accept(extra: object, ready: string) {
    changes({ findings: [{ title: "nil map" }], ...extra });
    await screen.findByText("nil map");
    const button = screen.getByRole("button", { name: ready });
    await vi.waitFor(() => expect(button.hasAttribute("disabled")).toBe(false));
    fireEvent.click(button);
    return screen.getByRole("dialog");
  }
  const confirm = () => fireEvent.click(screen.getByRole("button", { name: /^(Confirm|Confirmar)$/ }));

  it.each([
    ["en", "Accept", "You confirm the test change is right: a.spec.ts, b.spec.ts. orch checks the work again on its next run; this step merges nothing.", "Test change approved. orch will check the work again; nothing was merged."],
    ["es", "Aceptar", "Confirmas que el cambio en los tests está bien: a.spec.ts, b.spec.ts. orch vuelve a verificar el trabajo en su próxima corrida; este paso no fusiona nada.", "Cambio de test aprobado. orch volverá a verificar el trabajo; no se fusionó nada."],
    ["pt", "Aceitar", "Você confirma que a mudança nos testes está certa: a.spec.ts, b.spec.ts. O orch verifica o trabalho de novo na próxima execução; este passo não faz merge de nada.", "Mudança de teste aprovada. O orch vai verificar o trabalho de novo; nenhum merge foi feito."],
  ] as const)("says in %s that the work is checked again and nothing is merged", async (lang, button, question, done) => {
    setLanguage(lang);
    const dialog = await accept({ needs_person: ["a.spec.ts", "b.spec.ts"] }, button);
    const text = dialog.querySelector("p")!;
    expect(text.textContent).toBe(question);
    expect(text.className).toMatch(/max-h-32 overflow-y-auto break-all/);
    confirm();
    await vi.waitFor(() => expect(said).toHaveBeenCalledWith("success", done));
  });

  it("keeps today's words for any other task", async () => {
    const dialog = await accept({}, "Accept");
    expect(dialog.textContent).toContain("orch merges it now");
    confirm();
    await vi.waitFor(() => expect(said).toHaveBeenCalledWith("success", "T1 accepted: merged"));
  });
});

describe("the suite of an E2E run", () => {
  const evidence = (suite?: string, fallback?: string) => ({
    version: 1, task_id: "T1", run_id: "r", attempt: 1, verdict: "passed", checks: [],
    review: { reviewer: "codex", blocking: 0, findings: [], review_fallback: fallback },
    e2e: { passed: 3, failed: 0, suite },
  });

  it("is named in the evidence, with why the first reviewer did not run", async () => {
    serve({ "tests/evidence/T1": evidence("smoke", "no key") });
    render(<TaskEvidence project={project} taskId="T1" />);
    await screen.findByText(/Smoke flows/);
    expect(screen.getByText("Another reviewer was used: no key")).toBeTruthy();
  });

  it("is not named for an old manifest", async () => {
    serve({ "tests/evidence/T1": evidence() });
    const view = render(<TaskEvidence project={project} taskId="T1" />);
    await screen.findByText(/3 passed/);
    expect(view.container.textContent).not.toMatch(/Smoke|suite|Another reviewer/);
  });

  it("labels each run of the Tests view", async () => {
    const run = (task_id: string, suite?: string) => ({ run_id: "r", task_id, attempt: 1, at: "2026-12-02T10:00:00Z", passed: 1, failed: 0, flaky: 0, skipped: 0, suite });
    serve({ "/api/tests": { runs: [run("T1", "full"), run("T2", "smoke"), run("T3")] } });
    render(<TestsView project={project} onSelect={() => {}} />);
    const rows = (await screen.findAllByRole("button")).map((b) => b.textContent!);
    expect(rows[0]).toContain("Full suite");
    expect(rows[1]).toContain("Smoke flows");
    expect(rows[2]).not.toMatch(/Smoke|suite/);
    fireEvent.click(screen.getAllByRole("button")[1]);
  });
});
