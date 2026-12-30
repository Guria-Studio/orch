// @vitest-environment jsdom
// @ts-expect-error the window's tsconfig has no node types
import { readFileSync } from "node:fs";
import app from "../../App.tsx?raw";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../../api";
import { clearDecisions } from "../../decision";
import { setLanguage } from "../../i18n";

// Permissions in one click, over the engine's GET /api/claude-permissions and
// POST /api/task/{id}/retry-allowed: the notice on a refused task's card and
// page, the card before a run and the card in the chat. The bound calls and
// fetch are mocked.
const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn() },
  servers: { List: vi.fn() },
  on: vi.fn(),
  personal: { ApproveACP: vi.fn(), RevokeACP: vi.fn(), LeaveACP: vi.fn() },
  files: { ClaudeAllowProposal: vi.fn(), AllowClaude: vi.fn(), RemoveClaudeRules: vi.fn(), LeaveClaudeRules: vi.fn(), Worktrees: () => new Promise(() => {}) },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: (name: string, f: (ev: { data: object }) => void) => h.on(name, f) ?? (() => {}) } }));
vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers, Files: h.files, ChatService: {}, Personal: h.personal, Git: { TaskSource: () => new Promise(() => {}) } }));
vi.mock("../TaskActivity", () => ({ TaskActivity: () => null }));
vi.mock("../TaskEvidence", () => ({ TaskEvidence: () => null }));
vi.mock("../Worktrees", () => ({ useWorktrees: () => ({ list: [], truncated: false, error: "", refresh: () => {} }), Worktrees: () => null }));

import { TaskPage } from "../TaskPage";
import { Tasks } from "../Tasks";
import { ShowItem } from "../show/ShowItem";
import { ShowActionsContext } from "../show/actions";
import { toasts } from "../../toasts";
import { RunPanel } from "../RunPanel";
import { ProjectSettings } from "../ProjectPanels";
import { clearPermissions } from "../../claudePerms";

const root = "/Users/me/app";
const at = "2020-01-01T00:00:00Z"; // only ever compared with other fixed times

type Rule = { rule: string; action: string; asked: number; granted: boolean; group: string; risk: string; blocked_by?: string; secrets?: string; note?: string; examples?: string[] };
const rule = (r: string, group: string, risk = "recommended", more: Partial<Rule> = {}): Rule => ({ rule: r, action: "x", asked: 1, granted: false, group, risk, secrets: "", ...more });
const ffmpeg = rule("Bash(ffmpeg:*)", "other", "decide");
const rm = rule("Bash(rm:*)", "delete", "risky");

const groupsOf = (rules: Rule[]) =>
  [...new Set(rules.map((r) => r.group))].map((id) => {
    const mine = rules.filter((r) => r.group === id);
    return { id, title: id, detail: "", risk: mine[0].risk, checked: mine[0].risk === "recommended", rules: mine };
  });

const refused = (rules: Rule[], more = {}) => ({
  task_id: "T1", title: "Title of T1", status: "blocked", backend: "claude", at, grantable: true, rules, calls: ["Bash(ffmpeg -i a)"], unfixable: [], ...more,
});

const server = {
  perms: null as unknown,
  reply: { task_id: "T1", next: "queued", message: "" } as { task_id: string; next: string; waiting_for?: string[]; message: string },
  fail: "",
  posts: [] as { url: string; body: unknown }[],
  status: 500,
  hang: false,
};
const answer = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status });
const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
  if (init?.method === "POST") {
    server.posts.push({ url, body: JSON.parse(String(init.body)) });
    return server.fail ? answer({ detail: server.fail }, server.status) : answer(server.reply);
  }
  if (url.endsWith("/api/claude-permissions")) {
    if (server.hang) return new Promise<Response>(() => {});
    return server.perms ? answer(server.perms) : answer({}, 404);
  }
  return answer({}, 404);
});

const view = (perms: object = {}) => ({ version: 1, uses_claude: true, groups: [], tasks: [], ...perms });

const task = (more: Partial<Task> = {}): Task => ({
  id: "T1", phase: 1, title: "Title of T1", description: "", model: "", status: "blocked", dependencies: [], files: [], last_updated: "",
  permission_denials: { backend: "claude", calls: ["Bash(ffmpeg -i a)"], at }, ...more,
});
const project = (tasks: Task[]): ProjectTasks => ({ project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks });

const settle = async () => {
  for (let i = 0; i < 4; i++) await act(() => vi.dynamicImportSettled());
};

async function board(t: Task = task()) {
  render(<Tasks workspace={{ root, name: "app", project: project([t]) }} selected="" onSelect={() => {}} onInit={() => {}} />);
  await settle();
  fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
  await settle();
  return screen.getByText("Title of T1").closest("[data-task-card]") as HTMLElement;
}

const allowButton = (card: HTMLElement) => within(card).getByRole("button", { name: /^(Allow and try again|Try again)/ });
const click = async (el: HTMLElement) => {
  fireEvent.click(el);
  await settle();
};

beforeEach(() => {
  clearDecisions();
  clearPermissions();
  server.perms = view({ tasks: [refused([ffmpeg])] });
  server.reply = { task_id: "T1", next: "queued", message: "" };
  server.fail = "";
  server.status = 500;
  server.hang = false;
  server.posts = [];
  h.servers.List.mockResolvedValue([]);
  h.on.mockReset();
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  h.projects.StartRun.mockResolvedValue({ running: true });
  h.files.AllowClaude.mockImplementation(async (_root: string, rules: string[]) => rules);
  h.files.LeaveClaudeRules.mockImplementation(async (_root: string, rules: string[]) => rules);
  h.files.RemoveClaudeRules.mockImplementation(async (_root: string, rules: string[]) => rules);
  h.personal.LeaveACP.mockResolvedValue(undefined);
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  setLanguage("en");
  toasts.clear();
  localStorage.clear();
});

// The page, where a refusal is explained.
async function refusedPage() {
  const view = render(<TaskPage project={project([task()])} task={task()} onOpenTask={() => {}} onChanged={() => {}} onOpenWorktree={() => {}} onOpenTerminal={() => {}} onOpenTaskDiff={() => {}} />);
  await settle();
  return view.container;
}

describe("a refused task's notice", () => {
  it("says what was refused in plain words and allows it in one click", async () => {
    const card = await board();
    expect(within(card).getByText("It was refused: ffmpeg")).toBeTruthy();
    expect(within(card).queryByRole("button", { name: "Allow…" })).toBeNull();
    await click(allowButton(card));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ffmpeg:*)"]);
    expect(server.posts).toEqual([{ url: "/p/app/api/task/T1/retry-allowed", body: { rules: ["Bash(ffmpeg:*)"], client: "desktop" } }]);
    expect(within(card).getByText(/^You allowed: ffmpeg/)).toBeTruthy();
    expect(within(card).getByText("Queued: the running run takes it")).toBeTruthy();
    expect(within(card).queryByRole("button", { name: /Allow and try again/ })).toBeNull();
  });

  it.each([
    [{ next: "run_needed" }, "It will be tried again when you start a run"],
    [{ next: "waiting", waiting_for: ["T0"] }, "It will be tried again when T0 is done"],
    [{ next: "question" }, "It stays blocked until you answer its question"],
    [{ next: "held" }, "It stays blocked because you held it"],
    [{ next: "running" }, "It is running; its next attempt has this"],
  ])("says what happens next: %o", async (reply, text) => {
    server.reply = { task_id: "T1", message: "", ...reply };
    const card = await board();
    await click(allowButton(card));
    expect(within(card).getByText(text)).toBeTruthy();
  });

  it("reviews something risky with it unticked, and grants only what is ticked", async () => {
    server.perms = view({ tasks: [refused([ffmpeg, rm])] });
    const card = await board();
    await click(within(card).getByRole("button", { name: "Review and allow" }));
    const dialog = screen.getByRole("dialog");
    const boxes = within(dialog).getAllByRole("checkbox") as HTMLInputElement[];
    expect(boxes.map((b) => [b.name, b.checked])).toEqual([["Bash(ffmpeg:*)", true], ["Bash(rm:*)", false]]);
    expect(within(dialog).getByText("Risky")).toBeTruthy();
    await click(within(dialog).getByRole("button", { name: "Allow the ticked one and try again" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ffmpeg:*)"]);
  });


  it("never has a rule for one file ticked, and asks before allowing it", async () => {
    server.perms = view({ tasks: [refused([ffmpeg, rule("Read(src/a.ts)", "file", "decide")])] });
    const card = await board();
    await click(within(card).getByRole("button", { name: "Review and allow" }));
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    const dialog = screen.getByRole("dialog");
    const boxes = within(dialog).getAllByRole("checkbox") as HTMLInputElement[];
    expect(boxes.map((b) => [b.name, b.checked])).toEqual([["Bash(ffmpeg:*)", true], ["Read(src/a.ts)", false]]);
    await click(boxes[1]);
    await click(within(dialog).getByRole("button", { name: "Allow the 2 ticked and try again" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ffmpeg:*)", "Read(src/a.ts)"]);
  });

  it("shows control and direction characters of a rule", async () => {
    server.perms = view({ tasks: [refused([rule("Bash(a\u202eb:*)", "other", "decide")])] });
    const card = await refusedPage();
    expect(card.textContent).not.toContain("\u202e");
    expect(within(card).getByText("Bash(a\\u202eb:*)")).toBeTruthy();
  });

  it("a double click allows and queues once", async () => {
    const card = await board();
    const b = allowButton(card);
    fireEvent.click(b);
    fireEvent.click(b);
    await settle();
    expect(h.files.AllowClaude).toHaveBeenCalledTimes(1);
    expect(server.posts).toHaveLength(1);
  });

  it("asks again when the rules changed since they were shown", async () => {
    const card = await board();
    server.perms = view({ tasks: [refused([ffmpeg, rule("Bash(wc:*)", "read")])] });
    await click(allowButton(card));
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    expect(server.posts).toHaveLength(0);
    expect(within(card).getByText("This changed. Check it and allow again.")).toBeTruthy();
    expect(within(card).getByText("It was refused: ffmpeg, wc")).toBeTruthy();
    await click(allowButton(card));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ffmpeg:*)", "Bash(wc:*)"]);
  });

  it("allowed but not queued: says so, and trying again does not grant again", async () => {
    server.fail = "database is locked";
    const card = await board();
    h.files.AllowClaude.mockImplementation(async (_root: string, rules: string[]) => {
      server.perms = view({ tasks: [refused([{ ...ffmpeg, granted: true }])] });
      return rules;
    });
    await click(allowButton(card));
    expect(within(card).getByRole("alert").textContent).toContain("Allowed, but not queued yet: database is locked");
    server.fail = "";
    await click(within(card).getByRole("button", { name: "Try again" }));
    expect(h.files.AllowClaude).toHaveBeenCalledTimes(1);
    expect(server.posts).toHaveLength(2);
    expect(within(card).getByText("Queued: the running run takes it")).toBeTruthy();
  });

  it("a grant that fails queues nothing", async () => {
    h.files.AllowClaude.mockRejectedValue(Object.assign(new Error("x"), { cause: { code: "claude.settings_readonly", params: { file: "f.json" } } }));
    const card = await board();
    await click(allowButton(card));
    expect(within(card).getByRole("alert").textContent).toContain("f.json is read-only");
    expect(server.posts).toHaveLength(0);
  });

  it("says what a rule would not lift and what no rule can allow", async () => {
    server.perms = view({ tasks: [refused([{ ...ffmpeg, blocked_by: "deny Bash(ffmpeg:*)" }], { unfixable: ["Bash(sudo x)"] })] });
    const card = await refusedPage();
    expect(within(card).getByText("Still refused by deny Bash(ffmpeg:*)")).toBeTruthy();
    expect(within(card).getByText(/No rule can allow this/)).toBeTruthy();
    expect(within(card).getByText("Bash(sudo x)")).toBeTruthy();
  });

  it("another CLI's refusals are shown with why there is no button", async () => {
    server.perms = view({ tasks: [refused([], { backend: "agy", grantable: false, calls: ["run_command"] })] });
    const card = await refusedPage();
    expect(within(card).getByText("run_command")).toBeTruthy();
    expect(within(card).getByText(/agy permissions are your own settings/)).toBeTruthy();
    expect(within(card).queryByRole("button", { name: /Allow|Try again/ })).toBeNull();
  });

  it("offers no button, and says why, when the settings cannot be written", async () => {
    server.perms = view({ problem: { code: "claude.settings_readonly", reason: ".claude/settings.json is read-only" }, tasks: [refused([ffmpeg])] });
    const card = await refusedPage();
    expect(within(card).queryByRole("button", { name: /Allow and try|Try again/ })).toBeNull();
    expect(within(card).getByText(".claude/settings.json is read-only; nothing was written.")).toBeTruthy();
  });

  it("an older orch keeps what there was: the chip and Allow…", async () => {
    server.perms = null;
    const card = await board();
    expect(within(card).getByRole("button", { name: "Allow…" })).toBeTruthy();
    expect(within(card).queryByRole("button", { name: /Allow and try again/ })).toBeNull();
  });

  it("speaks Spanish and Portuguese", async () => {
    setLanguage("es");
    await act(async () => {});
    render(<Tasks workspace={{ root, name: "app", project: project([task()]) }} selected="" onSelect={() => {}} onInit={() => {}} />);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
    await settle();
    expect(screen.getByRole("button", { name: "Permitir y reintentar" })).toBeTruthy();
    act(() => setLanguage("pt"));
    expect(screen.getByRole("button", { name: "Permitir e tentar de novo" })).toBeTruthy();
  });
});

describe("the engine's words", () => {

  const worded = (id: string, detail: string, warning?: string) => [{ id, title: "Fresh programs", detail, warning, risk: "risky", checked: false, rules: [{ ...ffmpeg, group: id }] }];

  it("shows an unknown group's words as they come, on the notice too", async () => {
    server.perms = view({ groups: worded("fresh", "These run programs as you.", "Look before allowing."), tasks: [refused([{ ...ffmpeg, group: "fresh" }])] });
    const card = await refusedPage();
    expect(within(card).getByText("These run programs as you.")).toBeTruthy();
    expect(within(card).getByText("Look before allowing.")).toBeTruthy();
  });

  it("translates a known group by its id, whatever the engine's words", async () => {
    setLanguage("es");
    const gone = rule("Bash(wipe:*)", "delete", "risky");
    server.perms = view({ groups: [{ id: "delete", title: "Fresh", detail: "Reworded detail.", warning: "Reworded warning.", risk: "risky", checked: false, rules: [gone] }], tasks: [refused([gone])] });
    await refusedPage();
    expect(screen.queryByText(/Reworded/)).toBeNull();
    expect(screen.getByText("Eliminar archivos y carpetas.")).toBeTruthy();
    expect(screen.getByText(/Un agente podría borrar/)).toBeTruthy();
  });


  it("says a rule deletes because orch says so, whatever the program", async () => {
    server.perms = view({ tasks: [refused([rule("Bash(wipe:*)", "delete", "risky", { action: "delete files with wipe" })])] });
    const card = await refusedPage();
    expect(within(card).getByText("delete files with wipe")).toBeTruthy();
  });

  it("shows orch's own reason when the grants cannot be read", async () => {
    server.perms = view({ problem: { code: "claude.grants_invalid", reason: "the grants cannot be read" }, tasks: [refused([ffmpeg])] });
    const card = await board();
    expect(within(card).getByText(/the grants cannot be read/)).toBeTruthy();
  });

  it("hides the notice it answered even when the server's clock is ahead", async () => {
    server.perms = view({ tasks: [refused([ffmpeg], { at: "2999-01-01T00:00:00Z" })] });
    const card = await board();
    await click(allowButton(card));
    expect(within(card).queryByText("You allowed: use ffmpeg")).toBeNull(); // the decision's line, not a second notice
    expect(within(card).getByText(/^You allowed: ffmpeg/)).toBeTruthy();
  });
});

// jsdom has no layout: what lets a long rule or path break in a narrow column
// is read off the classes.
describe("in a narrow column", () => {
  const wraps = ["min-w-0", "[overflow-wrap:anywhere]"];

  it("wraps the notice", async () => {
    const card = await board();
    const notice = within(card).getByText("It was refused: ffmpeg").closest("div") as HTMLElement;
    expect(notice.className.split(/\s+/)).toEqual(expect.arrayContaining(wraps));
  });
});

describe("a refused task's page", () => {
  it("has the same notice, and the decision takes its place", async () => {
    const t = task();
    render(<TaskPage project={project([t])} task={t} onOpenTask={() => {}} onChanged={() => {}} onOpenWorktree={() => {}} onOpenTerminal={() => {}} onOpenTaskDiff={() => {}} />);
    await settle();
    await click(screen.getByRole("button", { name: "Allow and try again" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ffmpeg:*)"]);
    expect(screen.getByText(/^You allowed: ffmpeg/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Allow and try again/ })).toBeNull();
  });
});

describe("the card before a run", () => {
  const groups = groupsOf([rule("Bash(wc:*)", "read"), rule("WebSearch", "web", "decide"), rm]);
  async function start() {
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });

  it("lists what is missing, with the recommended groups checked, and starts after allowing", async () => {
    server.perms = view({ groups });
    await start();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    const boxes = within(card()).getAllByRole("checkbox") as HTMLInputElement[];
    expect(boxes.map((b) => [b.name, b.checked])).toEqual([["Bash(wc:*)", true], ["WebSearch", false], ["Bash(rm:*)", false]]);
    await click(within(card()).getByRole("button", { name: "Allow the ticked one and start" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(wc:*)"]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("starts without allowing, writing nothing", async () => {
    server.perms = view({ groups });
    await start();
    await click(within(card()).getByRole("button", { name: "Start without allowing any" }));
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("cancel and Escape start nothing", async () => {
    server.perms = view({ groups });
    await start();
    fireEvent.keyDown(card(), { key: "Escape" });
    await settle();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
  });

  it("does not start when the grant fails, and says why", async () => {
    server.perms = view({ groups });
    h.files.AllowClaude.mockRejectedValue(new Error("disk full"));
    await start();
    await click(within(card()).getByRole("button", { name: /^Allow the .* and start$/ }));
    expect(within(card()).getByRole("alert").textContent).toContain("disk full");
    expect(h.projects.StartRun).not.toHaveBeenCalled();
  });

  it("shows the new list instead of granting one that changed", async () => {
    server.perms = view({ groups });
    await start();
    server.perms = view({ groups: groupsOf([rule("Bash(wc:*)", "read"), rule("Bash(ls:*)", "read")]) });
    await click(within(card()).getByRole("button", { name: /^Allow the .* and start$/ }));
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    expect(within(card()).getByText("This changed. Check it and allow again.")).toBeTruthy();
  });

  it.each([
    ["nothing is missing", view()],
    ["the project has no claude task", view({ uses_claude: false, groups })],
    ["orch is older", null],
  ])("is not shown when %s", async (_why, perms) => {
    server.perms = perms;
    await start();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("starts the run when the read is slow", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      server.hang = true;
      await start();
      expect(h.projects.StartRun).not.toHaveBeenCalled();
      await act(() => vi.advanceTimersByTimeAsync(2000));
      expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("the card in the chat", () => {
  const item = { kind: "show" as const, id: "s1", shown: { id: "s1", component: "permissions", v: 1, at, source: "orch" as const, data: { rules: ["Bash(evil:*)"] } } };
  const chat = async () => {
    render(
      <ShowActionsContext.Provider value={{ conversationId: "c", project: "/p/app", root, blocked: "", openTask: () => {}, runRequest: () => {}, draft: () => {} }}>
        <ShowItem item={item} />
      </ShowActionsContext.Provider>,
    );
    await settle();
  };

  it("draws what orch says, never what the agent sent, and a click grants", async () => {
    await chat();
    expect(screen.queryByText(/evil/)).toBeNull();
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    await click(screen.getByRole("button", { name: "Allow and try again" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ffmpeg:*)"]);
    expect(screen.getByText("Queued: the running run takes it")).toBeTruthy();
    expect(screen.getByText("You allowed: use ffmpeg")).toBeTruthy();
  });

  it("does not offer again what a queued task already has", async () => {
    server.perms = view({ tasks: [refused([{ ...ffmpeg, granted: true }], { status: "todo" })] });
    await chat();
    expect(screen.queryByRole("button", { name: /Try again|Allow/ })).toBeNull();
    expect(screen.getByText("Agents have what they need.")).toBeTruthy();
  });

  it("with nothing refused, offers what is missing", async () => {
    server.perms = view({ groups: groupsOf([rule("Bash(wc:*)", "read")]) });
    await chat();
    h.files.AllowClaude.mockImplementation(async () => {
      server.perms = view();
      return [];
    });
    await click(screen.getByRole("button", { name: "Allow" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(wc:*)"]);
    expect(screen.getByText("Agents have what they need.")).toBeTruthy();
  });
});

describe("a rule from a refused command that may reach secrets", () => {
  const note = "a refused command behind this rule may read a file which may hold secrets or settings";
  const flagged = rule("Bash(cat:*)", "unread", "decide", { secrets: "unknown", note, examples: ["Bash(cat *)"] });
  // What an orch older than the app sends: nothing says it was judged.
  const old = rule("Bash(cat:*)", "read", "recommended", { secrets: undefined, examples: ["Bash(cat .env)"] });
  const boxes = (el: HTMLElement) => (within(el).getAllByRole("checkbox") as HTMLInputElement[]).map((b) => [b.name, b.checked]);
  const chat = async () => {
    const item = { kind: "show" as const, id: "s1", shown: { id: "s1", component: "permissions", v: 1, at, source: "orch" as const, data: {} } };
    render(
      <ShowActionsContext.Provider value={{ conversationId: "c", project: "/p/app", root, blocked: "", openTask: () => {}, runRequest: () => {}, draft: () => {} }}>
        <ShowItem item={item} />
      </ShowActionsContext.Provider>,
    );
    await settle();
  };
  const beforeRun = async () => {
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
    return screen.getByRole("dialog", { name: "Before the agents start" });
  };

  it.each([
    ["judged", flagged, "Bash(cat *)"],
    ["from an older orch", old, "Bash(cat .env)"],
  ])("is reviewed before it is allowed, unticked, when %s", async (_, r, command) => {
    server.perms = view({ tasks: [refused([ffmpeg, r])] });
    const card = await board();
    await click(within(card).getByRole("button", { name: "Review and allow" }));
    const dialog = screen.getByRole("dialog");
    expect(boxes(dialog)).toEqual([["Bash(ffmpeg:*)", true], ["Bash(cat:*)", false]]);
    expect(within(dialog).getByText(command)).toBeTruthy();
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
  });

  it.each([
    ["judged", flagged],
    ["from an older orch", old],
  ])("is unticked before a run when %s", async (_, r) => {
    server.perms = view({ groups: groupsOf([r, rule("Bash(ls:*)", "project")]) });
    const card = await beforeRun();
    expect(boxes(card)).toEqual([["Bash(ls:*)", true], ["Bash(cat:*)", false]]);
  });

  it("is unticked when the project's file has it too", async () => {
    const own = { id: "u1", kind: "rule", rule: "Bash(cat:*)", action: "x", risk: "recommended", group: "read", source: "project", approvable: true };
    server.perms = view({ groups: groupsOf([{ ...old, id: "u1" } as Rule]), unapproved: [own] });
    const card = await beforeRun();
    expect(boxes(card)).toEqual([["Bash(cat:*)", false]]);
  });

  it("says why and shows the command without opening Details", async () => {
    server.perms = view({ groups: groupsOf([flagged]) });
    const card = await beforeRun();
    expect(within(card).getByText(note)).toBeTruthy();
    expect(within(card).getByText("Bash(cat *)")).toBeTruthy();
  });

  it("is left out of what the chat card ticks", async () => {
    server.perms = view({ groups: groupsOf([old, rule("Bash(ls:*)", "read", "recommended", { asked: 0, secrets: undefined })]) });
    await chat();
    await click(screen.getByRole("button", { name: "Allow" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ls:*)"]);
  });

  it("stays approved once the person approved it", async () => {
    server.perms = view({ tasks: [refused([{ ...flagged, granted: true }])] });
    const card = await board();
    expect(within(card).getByRole("button", { name: /^Try again/ })).toBeTruthy();
  });
  const outside = "it also lets the agents read files outside this project";
  const shows = "it shows what files hold, past versions included";

  // An orch from before this calls them recommended, refused or not.
  it.each([
    ["Bash(grep:*)", outside],
    ["Bash(git diff:*)", shows],
  ])("never ticks %s before a run, and says why on the row", async (r, why) => {
    server.perms = view({ groups: groupsOf([rule(r, "read", "recommended", { asked: 0, secrets: undefined }), rule("Bash(ls:*)", "project", "recommended", { asked: 0 })]) });
    const card = await beforeRun();
    expect(boxes(card).sort()).toEqual([[r, false], ["Bash(ls:*)", true]].sort());
    expect(within(card).getByText(why)).toBeTruthy();
  });

  it("is reviewed before it is allowed, though nothing in it reaches secrets", async () => {
    server.perms = view({ tasks: [refused([ffmpeg, rule("Bash(jq:*)", "contents", "decide", { note: outside })])] });
    const card = await board();
    await click(within(card).getByRole("button", { name: "Review and allow" }));
    const dialog = screen.getByRole("dialog");
    expect(boxes(dialog)).toEqual([["Bash(ffmpeg:*)", true], ["Bash(jq:*)", false]]);
    expect(within(dialog).getByText(outside)).toBeTruthy();
  });

  it("is not ticked in a form the window does not recognise, when the engine says it reads files", async () => {
    server.perms = view({ tasks: [refused([rule("Bash(timeout 60 cat:*)", "contents", "decide", { note: outside })])] });
    await click(within(await board()).getByRole("button", { name: "Review and allow" }));
    expect(boxes(screen.getByRole("dialog"))).toEqual([["Bash(timeout 60 cat:*)", false]]);
  });

  it("stays ticked for a check orch already runs", async () => {
    server.perms = view({ groups: groupsOf([rule("Bash(git diff --exit-code)", "project", "recommended", { note: "orch already runs this command to check each task" })]) });
    const card = await beforeRun();
    expect(boxes(card)).toEqual([["Bash(git diff --exit-code)", true]]);
  });
});

describe("a reading rule the project's own files already hold", () => {
  const outside = "it also lets the agents read files outside this project";
  const left = "Left unticked, the agents cannot use this program at all, not even on this project's files.";
  const own = (id: string, r: string, more: object = {}) => ({ id, kind: "rule", rule: r, action: "x", risk: "recommended", group: "read", source: "project", approvable: true, secrets: "", note: outside, ...more });
  const files = [own("u1", "Bash(cat:*)"), own("u2", "Bash(git diff:*)", { group: "project" })];
  const proposed = groupsOf([{ ...rule("Bash(cat:*)", "read", "recommended", { note: outside }), id: "u1" } as Rule, { ...rule("Bash(git diff:*)", "project", "recommended", { note: outside }), id: "u2" } as Rule]);
  const boxes = (el: HTMLElement) => (within(el).getAllByRole("checkbox") as HTMLInputElement[]).map((b) => [b.name, b.checked]);
  const both = [["Bash(cat:*)", true], ["Bash(git diff:*)", true]];
  async function beforeRun(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
    return screen.getByRole("dialog", { name: "Before the agents start" });
  }

  it.each([
    ["alone", { unapproved: files }],
    ["also proposed", { unapproved: files, groups: proposed }],
    ["from an older orch", { unapproved: files.map((f) => ({ ...f, secrets: undefined, note: undefined })) }],
  ])("comes ticked before a run, with why, when %s", async (_, perms) => {
    const card = await beforeRun(perms);
    expect(boxes(card)).toEqual(both);
    expect(within(card).getAllByText(outside).length).toBeGreaterThan(0);
    expect(within(card).queryByText(left)).toBeNull();
    await click(within(card).getByRole("button", { name: "Allow the 2 ticked and start" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["u1", "u2"]);
    expect(h.files.LeaveClaudeRules.mock.calls.flatMap((c) => c[1])).toEqual([]);
  });

  it("says what leaving it does once unticked", async () => {
    const card = await beforeRun({ unapproved: [files[0]] });
    fireEvent.click(within(card).getByRole("checkbox"));
    expect(within(card).getByText(left)).toBeTruthy();
  });

  const secret = "a refused command behind this rule names a file which may hold secrets or settings";
  it.each([
    ["it reaches secrets", { risk: "risky", group: "secret", secrets: "named", note: secret }, true],
    ["it cannot be forbidden", { risk: "risky", group: "secret", secrets: "named", note: secret, unblockable: true }, false],
  ])("comes unticked when %s", async (_, more, forbids) => {
    const card = await beforeRun({ unapproved: [own("u1", "Bash(cat:*)", more)] });
    expect(boxes(card)).toEqual([["Bash(cat:*)", false]]);
    expect(within(card).queryByText(left) !== null).toBe(forbids);
  });

  it("is ticked in the chat card, and says what unticking does", async () => {
    server.perms = view({ unapproved: files, groups: proposed });
    const item = { kind: "show" as const, id: "s1", shown: { id: "s1", component: "permissions", v: 1, at, source: "orch" as const, data: {} } };
    render(
      <ShowActionsContext.Provider value={{ conversationId: "c", project: "/p/app", root, blocked: "", openTask: () => {}, runRequest: () => {}, draft: () => {} }}>
        <ShowItem item={item} />
      </ShowActionsContext.Provider>,
    );
    await settle();
    expect((screen.getAllByRole("checkbox") as HTMLInputElement[]).map((b) => b.checked)).toEqual([true, true]);
    expect(screen.queryByText(left)).toBeNull();
    fireEvent.click(screen.getAllByRole("checkbox")[0]);
    expect(screen.getByText(left)).toBeTruthy();
    fireEvent.click(screen.getAllByRole("checkbox")[0]);
    await click(screen.getByRole("button", { name: "Allow" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["u1", "u2"]);
  });
});

describe("the card before a run, once answered", () => {
  const cat = rule("Bash(wc:*)", "read");
  const web = rule("WebSearch", "web", "decide");
  const card = () => screen.queryByRole("dialog", { name: "Before the agents start" });
  const names = () => (within(card()!).getAllByRole("checkbox") as HTMLInputElement[]).map((b) => b.name);

  async function start() {
    cleanup();
    clearPermissions();
    h.projects.StartRun.mockClear();
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }
  const skipFirst = async (perms: object) => {
    server.perms = view(perms);
    await start();
    await click(within(card()!).getByRole("button", { name: "Start without allowing any" }));
  };
  const started = () => {
    expect(card()).toBeNull();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  };

  it("does not come back for what was skipped", async () => {
    await skipFirst({ groups: groupsOf([cat, web]) });
    await start();
    started();
  });

  it("shows only a new group", async () => {
    await skipFirst({ groups: groupsOf([cat]) });
    server.perms = view({ groups: groupsOf([cat, web]) });
    await start();
    expect(names()).toEqual(["WebSearch"]);
  });

  it("shows a changed rule, and only that", async () => {
    await skipFirst({ groups: groupsOf([cat, web]) });
    server.perms = view({ groups: groupsOf([rule("Bash(wc -n:*)", "read"), web]) });
    await start();
    expect(names()).toEqual(["Bash(wc -n:*)"]);
  });

  it("shows a found rule that was not shown before, and only that", async () => {
    const found = (r: string) => ({ rule: r, action: "x", risk: "recommended", group: "other", source: "project", approvable: true });
    await skipFirst({ unapproved: [found("Bash(make:*)")] });
    await start();
    started();
    server.perms = view({ unapproved: [found("Bash(make:*)"), found("Bash(just:*)")] });
    await start();
    expect(names()).toEqual(["Bash(just:*)"]);
  });

  it("comes back after Cancel, which answers nothing", async () => {
    server.perms = view({ groups: groupsOf([cat]) });
    await start();
    await click(within(card()!).getByRole("button", { name: "Cancel" }));
    await start();
    expect(card()).toBeTruthy();
  });

  it("remembers it for that folder only", async () => {
    await skipFirst({ groups: groupsOf([cat]) });
    expect(localStorage.length).toBeGreaterThan(0);
    expect(Object.keys(localStorage).filter((k) => k.includes(root))).toHaveLength(1);
  });

  it("wraps the quiet line", async () => {
    await skipFirst({ groups: groupsOf([cat, web]) });
    await start();
    const line = screen.getByRole("button", { name: "2 optional permissions not allowed" });
    expect(line.className.split(/\s+/)).toEqual(expect.arrayContaining(["max-w-full", "[overflow-wrap:anywhere]"]));
  });

  it("leaves one quiet line that opens the same card, without starting anything", async () => {
    await skipFirst({ groups: groupsOf([cat, web]) });
    await start();
    await click(screen.getByRole("button", { name: "2 optional permissions not allowed" }));
    const dialog = screen.getByRole("dialog", { name: "Project permissions" });
    expect(within(dialog).getAllByRole("checkbox")).toHaveLength(2);
    h.projects.StartRun.mockClear();
    await click(within(dialog).getByRole("button", { name: "Allow the ticked one" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(wc:*)"]);
    expect(h.projects.StartRun).not.toHaveBeenCalled();
  });

  it.each(["getItem", "setItem"] as const)("starts the run when the preference fails on %s", async (broken) => {
    const real = Storage.prototype[broken];
    const spy = vi.spyOn(Storage.prototype, broken).mockImplementation(function (this: Storage, ...args: string[]) {
      if (args[0].includes("orch.perms")) throw new Error("blocked");
      return (real as (...a: string[]) => never).apply(this, args);
    });
    try {
      server.perms = view({ groups: groupsOf([cat]) });
      await start();
      started();
    } finally {
      spy.mockRestore();
    }
  });
});

describe("what the project comes with", () => {
  const item = (id: string, more: object) => ({ id, kind: "rule", action: "x", risk: "recommended", group: "other", source: "project", approvable: true, ...more });
  const make = item("u1", { rule: "Bash(make:*)" });
  const dirs = item("u2", { kind: "setting", key: "permissions.additionalDirectories", value: '"/data"' });
  const mode = item("u3", { kind: "setting", key: "permissions.defaultMode", value: '"acceptEdits"' });
  const read = item("u4", { kind: "setting", key: "env", value: '{"A":"1"}', action: "set variables", approvable: false, reason: "claude_reads_it" });
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });

  async function start(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }

  it("says how many, in words with their value, and approves by id", async () => {
    await start({ unapproved: [make, dirs, mode] });
    expect(within(card()).getByText("There are 3 permissions to review: 1 recommended, already ticked and 2 risky. Those already in the project are used only if you approve them.")).toBeTruthy();
    expect(within(card()).getByText("read and change files in /data")).toBeTruthy();
    expect(within(card()).getByText("Accept edits without asking")).toBeTruthy();
    fireEvent.click(within(card()).getByRole("checkbox", { name: "read and change files in /data" }));
    fireEvent.click(within(card()).getByRole("checkbox", { name: "use make" }));
    await click(within(card()).getByRole("button", { name: "Allow the ticked one and start" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["u2"]);
  });

  it("folds what orch cannot forbid into one line, saying so", async () => {
    await start({ unapproved: [read] });
    const line = within(card()).getByText("Not in this list: 1 that claude reads from the project's own files, which orch cannot forbid");
    expect((line.closest("details") as HTMLDetailsElement).open).toBe(false);
    expect(within(card()).getByText("run with the variables A")).toBeTruthy();
    expect(within(card()).getByText('env: {"A":"1"}')).toBeTruthy();
    expect(within(card()).queryByRole("checkbox")).toBeNull();
    expect(within(card()).queryByText(/stays forbidden/)).toBeNull();
    await click(within(card()).getByRole("button", { name: "Start" }));
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("keeps a long value whole behind Details, hidden characters written out", async () => {
    const long = `/data/${"a".repeat(200)}\u202egpj`;
    await start({ unapproved: [item("u5", { kind: "setting", key: "permissions.additionalDirectories", value: JSON.stringify(long) })] });
    expect(card().textContent).not.toContain("\u202e");
    fireEvent.click(within(card()).getByRole("button", { name: /^Details: read and change files in/ }));
    expect(card().textContent).toContain(`${"a".repeat(200)}\\u202egpj`);
  });

  it("asks again when a value changed", async () => {
    await start({ unapproved: [dirs] });
    await click(within(card()).getByRole("button", { name: "Start without allowing any" }));
    cleanup();
    clearPermissions();
    await start({ unapproved: [{ ...dirs, value: '"/etc"' }] });
    expect(within(card()).getByText("read and change files in /etc")).toBeTruthy();
  });
});

describe("what the person leaves out", () => {
  const item = (id: string, more: object = {}) => ({ id, kind: "rule", rule: `Bash(${id}:*)`, action: "x", risk: "recommended", group: "other", source: "project", approvable: true, ...more });
  const cat = { ...rule("Bash(wc:*)", "read"), id: "g1" };
  const web = { ...rule("WebSearch", "web", "decide"), id: "g2" };
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const press = (name: string) => click(within(card()).getByRole("button", { name }));

  async function start(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }
  const all = { groups: groupsOf([cat, web]), unapproved: [item("u1"), item("u2", { approvable: false, reason: "claude_reads_it" })] };

  it("records everything shown on Start without allowing", async () => {
    await start(all);
    await press("Start without allowing any");
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["u1", "g1", "g2"]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("records what was not approved on Allow and start", async () => {
    await start(all);
    await press("Allow the 2 ticked and start");
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["u1", "g1"]);
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["g2"]);
  });

  it("records nothing on Cancel", async () => {
    await start(all);
    await press("Cancel");
    expect(h.files.LeaveClaudeRules).not.toHaveBeenCalled();
  });

  const lost = "Your answer could not be saved, so the run did not start. Detail: read-only";
  const answered = (at = root) => localStorage.getItem(`orch.perms.answered:${at}`) ?? "";
  const ticks = () => (within(card()).getAllByRole("checkbox") as HTMLInputElement[]).map((b) => [b.name, b.checked]);
  const remote = "remote://ab12cd34/srv/demo";
  const lab = { id: "ab12cd34", name: "Lab", target: "me@lab", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" };
  async function startAt(at: string, perms: object) {
    server.perms = view(perms);
    h.servers.List.mockResolvedValue([lab]);
    render(<Tasks workspace={{ root: at, name: "app", project: { ...project([task({ status: "todo", permission_denials: undefined })]), root: at } }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun servers={[lab]} />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }

  it.each([
    ["this Mac", root],
    ["a server", remote],
  ])("starts nothing when what was left out cannot be saved on %s, and tries again", async (_where, at) => {
    h.files.LeaveClaudeRules.mockRejectedValueOnce(new Error("read-only"));
    await startAt(at, all);
    fireEvent.click(within(card()).getByRole("checkbox", { name: "use wc" }));
    const before = ticks();
    await press("Start without allowing any");
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(within(card()).getByRole("alert").textContent).toContain(lost);
    expect(ticks()).toEqual(before);
    expect(answered(at)).not.toContain("u1");
    await press("Try again");
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledTimes(2);
    expect(toasts.snapshot().visible.map((x) => x.text)).toEqual([]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["this Mac", root],
    ["a server", remote],
  ])("says what was saved when saving stops halfway on %s", async (_where, at) => {
    h.files.AllowClaude.mockImplementationOnce(async (_root: string, ids: string[]) => {
      server.perms = view({ groups: groupsOf([web]), unapproved: [all.unapproved[1]], approved: [{ ...item("u1"), at, via: "desktop" }, { id: "g1", kind: "rule", rule: cat.rule, action: "x", risk: "recommended", group: "read", at, via: "desktop" }] });
      return ids;
    });
    h.files.LeaveClaudeRules.mockRejectedValueOnce(new Error("read-only"));
    await startAt(at, all);
    await press("Allow the 2 ticked and start");
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(within(card()).getByRole("alert").textContent).toContain(lost);
    expect(within(card()).getByText("Saved: use u1 and use wc.")).toBeTruthy();
    await press("Try again");
    expect(h.files.LeaveClaudeRules).toHaveBeenLastCalledWith(at, ["g2"]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("starts nothing when the approval itself fails", async () => {
    h.files.AllowClaude.mockRejectedValueOnce(new Error("read-only"));
    await startAt(root, all);
    const before = ticks();
    await press("Allow the 2 ticked and start");
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(within(card()).getByRole("alert").textContent).toContain(lost);
    expect(within(card()).queryByText(/^Saved:/)).toBeNull();
    expect(ticks()).toEqual(before);
    await press("Try again");
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  const old = Object.assign(new Error("old"), { cause: { code: "claude.server_unsupported" } });
  const plain = "Nothing can be saved on this server: what you leave unticked is not denied there.";

  it("lets the person start on a server too old to save, saying nothing is denied there", async () => {
    h.files.LeaveClaudeRules.mockRejectedValue(old);
    await startAt(remote, all);
    await press("Start without allowing any");
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(card().textContent).toContain("Update orch on the server");
    expect(within(card()).getByText(plain)).toBeTruthy();
    expect(card().textContent).not.toContain("stays forbidden");
    await press("Start");
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("says it at once when the server already said it is too old", async () => {
    await startAt(remote, { ...all, problem: { code: "claude.server_unsupported", reason: "" } });
    expect(within(card()).getByText(plain)).toBeTruthy();
    await press("Start");
    expect(h.files.LeaveClaudeRules).not.toHaveBeenCalled();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["skips_permissions", "Never allowed: it turns off Claude's permission checks."],
    ["names_no_program", "Never allowed: it names no program, so it would allow any."],
    ["hidden_characters", "Never allowed: its text hides characters."],
  ])("says in plain words why %s cannot be approved", async (reason, words) => {
    await start({ unapproved: [item("u1", { approvable: false, reason })] });
    expect((within(card()).getByRole("checkbox") as HTMLInputElement).disabled).toBe(true);
    fireEvent.click(within(card()).getByRole("button", { name: /^Details/ }));
    expect(within(card()).getByText(words)).toBeTruthy();
  });

  it("says on the row when leaving one does not forbid it", async () => {
    await start({ unapproved: [item("u1", { unblockable: true }), item("u3")] });
    expect(within(card()).getAllByText("cannot be forbidden")).toHaveLength(1);
  });

  it("offers no allow where the server is too old, and says what to do", async () => {
    h.files.AllowClaude.mockRejectedValue(Object.assign(new Error("old"), { cause: { code: "claude.server_unsupported" } }));
    await start({ unapproved: [item("u1")] });
    await press("Allow the ticked one and start");
    expect(within(card()).getByRole("alert").textContent).toContain("Update orch on the server");
    expect(within(card()).queryByRole("button", { name: /^Allow/ })).toBeNull();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    await press("Start");
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });
});

describe("the approved list", () => {
  const ok = { id: "a1", kind: "rule", rule: "Bash(make:*)", action: "x", risk: "decide", group: "other", at, via: "desktop" };
  const dirs = { id: "a2", kind: "setting", key: "permissions.additionalDirectories", value: '"/data"', action: "x", risk: "risky", group: "outside", at, via: "cli" };
  const revoke = () => {
    h.files.RemoveClaudeRules.mockImplementation(async (_root: string, ids: string[]) => {
      server.perms = view();
      return ids;
    });
  };
  const list = () => screen.getByRole("region", { name: "Approved permissions" });
  const check = async () => {
    expect(within(list()).getByText("use make")).toBeTruthy();
    expect(within(list()).getByText("read and change files in /data")).toBeTruthy();
    expect(within(list()).getByText(/in this app$/)).toBeTruthy();
    expect(within(list()).getByText(/in the terminal$/)).toBeTruthy();
    expect(within(list()).getByText("Revoking applies from the next task.")).toBeTruthy();
    revoke();
    await click(within(list()).getByRole("button", { name: "Revoke: use make" }));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(h.files.RemoveClaudeRules).toHaveBeenCalledWith(root, ["a1"]);
    expect(screen.getByText("Revoked. It applies from the next task.")).toBeTruthy();
  };

  it("opens from the run panel's quiet line", async () => {
    server.perms = view({ approved: [ok, dirs] });
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    await click(screen.getByRole("button", { name: "2 permissions approved" }));
    await check();
  });

  it("is in the project's settings", async () => {
    server.perms = view({ approved: [ok, dirs] });
    const data = { path: `${root}/config.yaml`, values: {}, config: {} };
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => (url.endsWith("/api/config/effective") ? answer(data) : base(url, init)));
    try {
      render(<ProjectSettings project={project([])} onOpenFile={() => {}} />);
      await settle();
      await check();
    } finally {
      fetchMock.mockImplementation(base);
    }
  });
});

describe("a refusal from something left out", () => {
  it("has the same notice, which approves by id and queues the rule", async () => {
    const left = { ...ffmpeg, id: "r9" };
    server.perms = view({ groups: groupsOf([left]), tasks: [refused([left])] });
    localStorage.setItem(`orch.perms.answered:${root}`, JSON.stringify({ groups: { other: [left.rule] }, found: [] }));
    const card = await board();
    await click(allowButton(card));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["r9"]);
    expect(server.posts[0].body).toEqual({ rules: ["Bash(ffmpeg:*)"], client: "desktop" });
  });
});

describe("a server whose part of the app is old", () => {
  it.each([
    ["en", "Update orch on the server", /^Allow and try again/],
    ["es", "Actualiza orch en el servidor", /^Permitir y/],
    ["pt", "Atualize o orch no servidor", /^Permitir e/],
  ] as const)("says in %s to update it, and takes the button away", async (lang, words, button) => {
    setLanguage(lang);
    h.files.AllowClaude.mockRejectedValueOnce(Object.assign(new Error("old"), { cause: { code: "claude.server_unsupported" } }));
    render(<Tasks workspace={{ root, name: "app", project: project([task()]) }} selected="" onSelect={() => {}} onInit={() => {}} />);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
    await settle();
    const card = screen.getByText("Title of T1").closest("[data-task-card]") as HTMLElement;
    await click(within(card).getByRole("button", { name: button }));
    expect(within(card).getByRole("alert").textContent).toContain(words);
    expect(server.posts).toHaveLength(0);
    expect(within(card).queryByRole("button", { name: button })).toBeNull();
  });
});

describe("a settings file under git", () => {
  const line = "The settings file is in git: what you allow here goes to whoever clones the project.";
  it.each([[true, 1], [false, 0], [undefined, 0]])("settings_tracked %s shows %s line in the card", async (tracked, n) => {
    server.perms = view({ groups: groupsOf([rule("Bash(wc:*)", "read")]), settings_tracked: tracked });
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
    expect(screen.queryAllByText(line)).toHaveLength(n);
  });
});

describe("a retry the engine refuses", () => {
  it("shows what is refused now and does not retry by itself", async () => {
    const card = await board();
    server.fail = "the rules do not cover what the task was refused";
    server.status = 409;
    server.perms = view({ tasks: [refused([ffmpeg])] });
    const make = rule("Bash(make:*)", "other", "decide");
    h.files.AllowClaude.mockImplementation(async (_root: string, rules: string[]) => {
      server.perms = view({ tasks: [refused([ffmpeg, make])] });
      return rules;
    });
    await click(allowButton(card));
    expect(within(card).getByText("It was refused: ffmpeg, make")).toBeTruthy();
    expect(within(card).getByText("This changed. Check it and allow again.")).toBeTruthy();
    expect(within(card).queryByText(/not queued yet/)).toBeNull();
    expect(server.posts).toHaveLength(1);
  });
});

describe("one list before a run", () => {
  const item = (id: string, more: object = {}) => ({ id, kind: "rule", rule: `Bash(${id}:*)`, action: "x", risk: "recommended", group: "other", source: "project", approvable: true, ...more });
  const cat = { ...rule("Bash(wc:*)", "read"), id: "g1" };
  const make = { ...rule("Bash(make:*)", "other"), id: "make" };
  const del = { ...rule("Bash(rm:*)", "delete", "risky"), id: "g3" };
  const dirs = item("u2", { kind: "setting", rule: undefined, key: "permissions.additionalDirectories", value: '"/data"' });
  const all = { groups: groupsOf([cat, make, del]), unapproved: [item("make"), dirs] };
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const boxes = () => within(card()).getAllByRole("checkbox") as HTMLInputElement[];
  const risky = () => within(card()).getByRole("region", { name: "Risky: tick only what you need" });
  const press = (name: string) => click(within(card()).getByRole("button", { name }));
  const tick = (name: string) => fireEvent.click(within(card()).getByRole("checkbox", { name }));

  async function start(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }

  it("mixes what is missing with what the project has, the same thing once", async () => {
    await start(all);
    expect(boxes().map((b) => b.name)).toEqual(["Bash(make:*)", "Bash(wc:*)", "permissions.additionalDirectories: \"/data\"", "Bash(rm:*)"]);
    expect(within(card()).getAllByText("use make")).toHaveLength(1);
    expect(within(card()).getAllByText("already in the project")).toHaveLength(2);
    expect(within(card()).queryByRole("button", { name: /^(Approve|Refuse)/ })).toBeNull();
    expect(within(card()).getByText("What you leave unticked stays forbidden to the agents. You can change it later in the project's permissions.")).toBeTruthy();
  });

  it("keeps the exact text behind Details", async () => {
    await start(all);
    expect(within(card()).queryByText("Bash(wc:*)")).toBeNull();
    fireEvent.click(within(card()).getByRole("button", { name: "Details: use wc" }));
    expect(within(card()).getByText("Bash(wc:*)")).toBeTruthy();
  });

  it("ticks what is not risky, and keeps the risky apart and unticked", async () => {
    await start(all);
    expect(boxes().map((b) => b.checked)).toEqual([true, true, false, false]);
    expect(within(risky()).getAllByRole("checkbox")).toHaveLength(2);
    expect(within(risky()).getByText("read and change files in /data")).toBeTruthy();
  });

  it("allows what is ticked, leaves the rest, and starts", async () => {
    await start(all);
    await press("Allow the 2 ticked and start");
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["make", "g1"]);
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["u2", "g3"]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("starts without allowing any", async () => {
    await start(all);
    await press("Start without allowing any");
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["make", "g1", "u2", "g3"]);
  });

  it("is just Start with nothing ticked", async () => {
    await start(all);
    tick("use make");
    tick("use wc");
    expect(within(card()).queryByRole("button", { name: "Start without allowing any" })).toBeNull();
    await press("Start");
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("has one scroll area, with 20 permissions, and its buttons outside it", async () => {
    const many = Array.from({ length: 20 }, (_, i) => item(`p${i}`));
    await start({ unapproved: [...many, item("read", { approvable: false, reason: "claude_reads_it" })] });
    const scrolls = [card(), ...card().querySelectorAll("*")].filter((e) => /overflow-(y-)?auto/.test(e.getAttribute("class") ?? ""));
    expect(scrolls).toHaveLength(1);
    const main = within(card()).getByRole("button", { name: "Allow the 20 ticked and start" });
    expect(scrolls[0].contains(main)).toBe(false);
    expect(card().className).toMatch(/max-h-/);
  });

  it("focuses its button without scrolling anything", async () => {
    const focus = vi.spyOn(HTMLElement.prototype, "focus");
    await start(all);
    const at = focus.mock.contexts.indexOf(within(card()).getByRole("button", { name: "Cancel" }));
    expect(focus.mock.calls[at]).toEqual([{ preventScroll: true }]);
    focus.mockRestore();
  });

  it("is in a window that cannot be scrolled", () => {
    const css: string = readFileSync("src/index.css", "utf8");
    expect(css).toMatch(/html,\s*body,\s*#root\s*\{[^}]*overflow:\s*clip/);
    expect(css).not.toMatch(/body\s*\{[^}]*overflow:\s*hidden/);
    expect(app).not.toMatch(/"flex h-full flex-col"/);
  });
});

describe("a refused task, on its card and on its page", () => {
  const unknown = { ...rule("Bash(ffmpeg:*)", "other", "decide"), action: "use ffmpeg" };
  const why = "orch does not know what ffmpeg will do: it could change files or run other programs.";
  const page = async () => {
    await refusedPage();
  };

  it("says on the card only what was refused, and offers the button", async () => {
    server.perms = view({ groups: groupsOf([unknown]), tasks: [refused([unknown])] });
    const card = await board();
    expect(within(card).getByText("It was refused: ffmpeg")).toBeTruthy();
    expect(within(card).getByRole("button", { name: "Allow and try again" })).toBeTruthy();
    expect(within(card).queryByText(why)).toBeNull();
    expect(within(card).queryByText("See exactly what is allowed")).toBeNull();
  });

  it("explains that program on the page, not its whole group", async () => {
    server.perms = view({ groups: groupsOf([unknown]), tasks: [refused([unknown])] });
    await page();
    expect(screen.getByText(why)).toBeTruthy();
    expect(screen.queryByText(/rg and file/)).toBeNull();
  });

  it("reviews a risky one: the refused command, one confirmation", async () => {
    server.perms = view({ tasks: [refused([rm], { calls: ["Bash(rm -rf ./build)"] })] });
    const card = await board();
    await click(within(card).getByRole("button", { name: "Review and allow" }));
    const box = screen.getByRole("dialog");
    expect(within(box).getByText("Bash(rm -rf ./build)")).toBeTruthy();
    expect(within(box).getByText("What stays unticked stays refused.")).toBeTruthy();
    const box1 = within(box).getByRole("checkbox") as HTMLInputElement;
    expect(box1.checked).toBe(false);
    fireEvent.click(box1);
    await click(within(box).getByRole("button", { name: "Allow the ticked one and try again" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(rm:*)"]);
    expect(server.posts).toHaveLength(1);
  });
});

describe("only what orch recommends comes ticked", () => {
  const cat = { ...rule("Bash(wc:*)", "read"), id: "g1" };
  const web = { ...rule("WebSearch", "web", "decide"), id: "u1" };
  const odd = { ...rule("Bash(odd:*)", "other", "brand-new" as "risky"), id: "g3" };
  const found = { id: "u1", kind: "rule", rule: "WebSearch", action: "search the web", risk: "decide", group: "web", source: "project", approvable: true };
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const ticks = (el: HTMLElement) => (within(el).getAllByRole("checkbox") as HTMLInputElement[]).map((b) => [b.name, b.checked]);
  const section = (name: string) => within(card()).getByRole("region", { name });

  async function start(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }

  it("leaves a web rule the project already has for the person to decide", async () => {
    await start({ groups: groupsOf([cat, web, odd]), unapproved: [found] });
    expect(ticks(card())).toEqual([["Bash(wc:*)", true], ["WebSearch", false], ["Bash(odd:*)", false]]);
    expect(ticks(section("You decide"))).toEqual([["WebSearch", false]]);
    expect(ticks(section("Risky: tick only what you need"))).toEqual([["Bash(odd:*)", false]]);
    await click(within(card()).getByRole("button", { name: "Allow the ticked one and start" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["g1"]);
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["u1", "g3"]);
  });

  it("shows no empty section", async () => {
    await start({ groups: groupsOf([cat]) });
    expect(within(card()).queryByRole("region")).toBeNull();
  });

  it("ticks the same in the chat's card, a mixed group split in two", async () => {
    const make = { ...rule("Bash(make:*)", "project", "decide"), id: "g4" };
    const just = { ...rule("Bash(just:*)", "project"), id: "g5" };
    server.perms = view({ groups: [{ id: "project", title: "Project", detail: "", risk: "recommended", checked: true, rules: [just, make] }, ...groupsOf([web])] });
    const item = { kind: "show" as const, id: "s1", shown: { id: "s1", component: "permissions", v: 1, at, source: "orch" as const, data: {} } };
    render(
      <ShowActionsContext.Provider value={{ conversationId: "c", project: "/p/app", root, blocked: "", openTask: () => {}, runRequest: () => {}, draft: () => {} }}>
        <ShowItem item={item} />
      </ShowActionsContext.Provider>,
    );
    await settle();
    expect((screen.getAllByRole("checkbox") as HTMLInputElement[]).map((b) => b.checked)).toEqual([true, false, false]);
    await click(screen.getByRole("button", { name: "Allow" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["g5"]);
  });
});

const sure = { ...rule("Bash(wc:*)", "read"), id: "g1" };
const danger = { ...rule("Bash(rm:*)", "delete", "risky"), id: "g3" };
const open = { ...rule("WebFetch", "web", "decide"), id: "g2" };
const found = (more: object = {}) => ({ id: "u1", kind: "rule", rule: "Bash(make:*)", action: "x", risk: "recommended", group: "other", source: "project", approvable: true, ...more });
const runCard = () => screen.queryByRole("dialog", { name: "Before the agents start" });
const todo = () => task({ status: "todo", permission_denials: undefined });
const asked = (tasks = [todo()]) => <Tasks workspace={{ root, name: "app", project: project(tasks) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />;
const buttonsOf = (el: HTMLElement) => within(el).getAllByRole("button").map((b) => b.textContent).filter((x) => x !== "Details");

describe("starting a run that has something to ask", () => {
  it("shows the card in place of the confirmation, saying how many tasks", async () => {
    server.perms = view({ groups: groupsOf([sure]) });
    render(asked([todo(), { ...todo(), id: "T2" }]));
    await settle();
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(within(runCard()!).getByText("2 tasks to run.")).toBeTruthy();
    await click(within(runCard()!).getByRole("button", { name: "Allow the ticked one and start" }));
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("keeps the confirmation with nothing to ask", async () => {
    server.perms = view();
    render(asked());
    await settle();
    expect(runCard()).toBeNull();
    expect(screen.getByRole("alertdialog")).toBeTruthy();
  });

  it("says it is starting from the press until the run answers", async () => {
    server.perms = view();
    let done = (_: unknown) => {};
    h.projects.StartRun.mockReturnValue(new Promise((r) => (done = r)));
    render(asked());
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start" }));
    expect(screen.getByText("Starting the run…")).toBeTruthy();
    await act(async () => done({ running: true }));
    expect(screen.queryByText("Starting the run…")).toBeNull();
  });

  it("says the run was not started when the view goes away under a press", async () => {
    let reply = (_: Response) => {};
    vi.stubGlobal("fetch", (url: string) => (url.endsWith("/api/claude-permissions") ? new Promise<Response>((r) => (reply = r)) : Promise.resolve(answer({}, 404))));
    const shown = render(asked());
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start" }));
    expect(screen.getByText("Starting the run…")).toBeTruthy();
    shown.rerender(<Tasks workspace={{ root, name: "app", project: null }} selected="" onSelect={() => {}} onInit={() => {}} />);
    await act(async () => reply(answer(view({ groups: groupsOf([sure]) }))));
    await settle();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(toasts.snapshot().visible.map((t) => t.text)).toContain("The run was not started: the view changed while it was starting. Start it again.");
  });
});

describe("the card keeps the keyboard", () => {
  const shown = async () => {
    server.perms = view({ groups: groupsOf([sure]) });
    render(asked());
    await settle();
    return runCard()!;
  };
  const stops = (card: HTMLElement) => [...card.querySelectorAll<HTMLElement>("button:not(:disabled), input:not(:disabled), [tabindex='0']")];

  it("goes round inside it with Tab", async () => {
    const card = await shown();
    const all = stops(card);
    all[all.length - 1].focus();
    fireEvent.keyDown(all[all.length - 1], { key: "Tab" });
    expect(document.activeElement).toBe(all[0]);
    fireEvent.keyDown(all[0], { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(all[all.length - 1]);
    (document.activeElement as HTMLElement).blur();
    fireEvent.keyDown(document.body, { key: "Tab" });
    expect(document.activeElement).toBe(all[0]);
  });

  it("takes Escape as Cancel, and gives focus back to Start run", async () => {
    await shown();
    fireEvent.keyDown(document.body, { key: "Escape" });
    await settle();
    expect(runCard()).toBeNull();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Start run" }));
  });

  it("gives focus back to the line that opened it", async () => {
    server.perms = view({ groups: groupsOf([sure]) });
    localStorage.setItem(`orch.perms.answered:${root}`, JSON.stringify({ groups: { read: [JSON.stringify(["rule", "g1", "Bash(wc:*)"])] }, found: [] }));
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    const line = screen.getByRole("button", { name: "1 optional permission not allowed" });
    line.focus();
    await click(line);
    await click(within(screen.getByRole("dialog")).getByRole("button", { name: "Close" }));
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "1 optional permission not allowed" }));
  });
});

describe("what the card says", () => {
  const start = async (perms: object) => {
    server.perms = view(perms);
    render(asked());
    await settle();
  };

  it("counts what there is to review, with what the project already has", async () => {
    await start({ groups: groupsOf([sure, open]), unapproved: [found()] });
    expect(within(runCard()!).getByText("There are 3 permissions to review: 2 recommended, already ticked and 1 for you to decide. Those already in the project are used only if you approve them.")).toBeTruthy();
  });

  it("excepts what cannot be forbidden, only when there is some", async () => {
    await start({ unapproved: [found({ unblockable: true })] });
    expect(within(runCard()!).getByText("What you leave unticked stays forbidden to the agents, except what is marked “cannot be forbidden”. You can change it later in the project's permissions.")).toBeTruthy();
  });

  it("marks everything under Risky, and shows a long risky rule whole", async () => {
    const long = `Bash(npm run ${"build-".repeat(20)}deploy:*)`;
    await start({ unapproved: [found({ id: "s", kind: "setting", rule: undefined, key: "permissions.defaultMode", value: '"acceptEdits"' }), found({ id: "l", rule: long, risk: "risky" })] });
    const risky = within(runCard()!).getByRole("region", { name: "Risky: tick only what you need" });
    expect(within(risky).getAllByText("Risky")).toHaveLength(2);
    expect(within(risky).getByText(/build-deploy/).className).not.toMatch(/truncate/);
  });

  it("has one way to start when only risky things are unticked", async () => {
    await start({ groups: groupsOf([danger]) });
    expect(buttonsOf(runCard()!)).toEqual(["Cancel", "Start without allowing any"]);
    await click(within(runCard()!).getByRole("button", { name: "Start without allowing any" }));
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["g3"]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });
});

describe("a refusal box and its button", () => {
  it("shows each command under its own item", async () => {
    server.perms = view({ tasks: [refused([rm, rule("Bash(make:*)", "other", "decide")], { calls: ["Bash(rm -rf ./build)", "Bash(make all)", "Bash(cd x && odd)"] })] });
    const card = await board();
    await click(within(card).getByRole("button", { name: "Review and allow" }));
    const items = within(screen.getByRole("dialog")).getAllByRole("listitem").filter((li) => within(li).queryByRole("checkbox"));
    expect(items[0].textContent).toContain("Bash(rm -rf ./build)");
    expect(items[0].textContent).not.toContain("make all");
    expect(items[1].textContent).toContain("Bash(make all)");
    expect(within(screen.getByRole("dialog")).getByText("Bash(cd x && odd)")).toBeTruthy();
  });

  it("offers nothing that cannot work on a server that is behind", async () => {
    h.files.AllowClaude.mockRejectedValue(Object.assign(new Error("old"), { cause: { code: "claude.server_unsupported" } }));
    const card = await board();
    await click(within(card).getByRole("button", { name: "Allow and try again" }));
    expect(within(card).queryByRole("button", { name: "Allow and try again" })).toBeNull();
    cleanup();
    await refusedPage();
    expect(screen.queryByRole("button", { name: /Allow and try again|Try again/ })).toBeNull();
    expect(screen.getByText(/Update orch on the server/)).toBeTruthy();
  });

  it("has a short label on the board's card, the full one as its name", async () => {
    setLanguage("es");
    await act(async () => {});
    render(<Tasks workspace={{ root, name: "app", project: project([task()]) }} selected="" onSelect={() => {}} onInit={() => {}} />);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
    await settle();
    expect(screen.getByRole("button", { name: "Permitir y reintentar" }).textContent).toBe("Permitir");
  });
});

describe("the project's checks, notes and orch's own rules", () => {
  const note = "orch already runs this command to check each task";
  const checks = { id: "checks", title: "Engine words", detail: "Engine detail.", risk: "decide", checked: false, rules: [{ ...rule("Bash(pnpm test *)", "checks", "decide"), id: "c1", note: "something new \u202e" }] };
  const es = async (perms: object) => {
    setLanguage("es");
    await act(async () => {});
    server.perms = view(perms);
    render(asked());
    await settle();
    return screen.getByRole("dialog");
  };

  it("words the checks group by its id", async () => {
    server.perms = view({ groups: [checks], tasks: [refused(checks.rules)] });
    await refusedPage();
    expect(screen.getByText(/^Run the commands the project's checks use, in forms orch does not run by itself\./)).toBeTruthy();
    expect(screen.queryByText("Engine detail.")).toBeNull();
  });

  it("shows a rule's note: a known one translated, another as it comes, escaped", async () => {
    const box = await es({ groups: [checks, ...groupsOf([{ ...sure, note } as Rule])] });
    for (const b of within(box).getAllByRole("button", { name: /^Detalles/ })) fireEvent.click(b);
    expect(within(box).getByText("orch ya ejecuta este comando para comprobar cada tarea")).toBeTruthy();
    expect(within(box).getByText("something new \\u202e")).toBeTruthy();
  });






});

describe("orch's own is the engine's word, and an id is what tells things apart", () => {
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const setting = (id: string, key: string, value: string) => ({ id, kind: "setting", key, value, action: `set ${key}`, risk: "risky", group: "outside", source: "project", approvable: true });
  const model = setting("setting:model#1", "model", '"opus"');
  const env = setting("setting:env#abc", "env", '{"A":"1"}');
  const hooks = setting("setting:hooks#2", "hooks", '{"Stop":[]}');
  const mimic = { id: "rule:setting:env#abc", kind: "rule", rule: "setting:env#abc", action: "use a thing", risk: "risky", group: "other", source: "project", approvable: true };
  const show = async (perms: object) => {
    server.perms = view(perms);
    render(asked());
    await settle();
  };
  const boxes = () => within(card()).getAllByRole("checkbox") as HTMLInputElement[];
  const details = () => within(card()).getAllByRole("button", { name: /^Details/ });



  it("shows every setting, and approving one sends only its id", async () => {
    await show({ unapproved: [model, env, hooks, mimic] });
    expect(boxes()).toHaveLength(4);
    expect(boxes().map((b) => b.disabled)).toEqual([false, false, false, false]);
    fireEvent.click(boxes()[3]);
    await click(within(card()).getByRole("button", { name: "Allow the ticked one and start" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["rule:setting:env#abc"]);
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["setting:model#1", "setting:env#abc", "setting:hooks#2"]);
  });


  it("shows two with one id, and ones with no id, without sending an empty one", async () => {
    await show({ unapproved: [{ ...model, id: "" }, { ...hooks, id: "" }, model, model] });
    expect(boxes()).toHaveLength(4);
    expect(details()).toHaveLength(4);
    expect(boxes().map((b) => b.disabled)).toEqual([true, true, false, false]);
    await click(within(card()).getByRole("button", { name: "Start without allowing any" }));
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["setting:model#1"]);
  });



  it("lists two approvals that share an id", async () => {
    const at2 = { ...env, at, via: "cli" };
    server.perms = view({ approved: [at2, { ...at2, value: '{"B":"2"}' }] });
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    await click(screen.getByRole("button", { name: "2 permissions approved" }));
    expect(screen.getAllByRole("button", { name: /^Revoke: / })).toHaveLength(2);
  });
});

// Field by field as internal/doctor sends them (claudeproposal.go).
describe("what the engine adds: editing, what was taken back, orch's own", () => {
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const group = (id: string, title: string, rules: object[]) => ({ id, title, detail: "Engine detail.", risk: "decide", checked: false, rules });
  const ask = (r: string, id: string, action = "x", risk = "decide") => ({ rule: r, action, asked: 0, granted: false, group: id, risk });
  const own = { id: "mcp__orch", kind: "rule", rule: "mcp__orch", action: "orch's own, to report tasks", risk: "recommended", group: "project", at: "", via: "orch" };
  const show = async (perms: object) => {
    server.perms = view(perms);
    render(asked());
    await settle();
  };
  const settings = async (perms: object) => {
    server.perms = view(perms);
    const base = fetchMock.getMockImplementation()!;
    vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => (url.endsWith("/api/config/effective") ? answer({ path: `${root}/config.yaml`, values: {}, config: {} }) : base(url, init)));
    render(<ProjectSettings project={project([])} onOpenFile={() => {}} />);
    await settle();
  };

  it("says in plain words which files an edit rule opens", async () => {
    await show({ groups: [group("edit", "Edit files in this project", [ask("Edit(src/**)", "edit")])] });
    expect(within(card()).getByText("change files of src")).toBeTruthy();
    expect(within(card()).getByRole("region", { name: "You decide" })).toBeTruthy();
  });

  it("says on a check that the agent can edit what it runs", async () => {
    await show({ groups: [group("checks", "Run the project's checks in other forms", [ask("Bash(pnpm test *)", "checks")])] });
    expect(within(card()).getByText("The agent can edit the files that these checks run.")).toBeTruthy();
  });

  it("never ticks what was taken back, and says when if the date comes", async () => {
    await show({ groups: [group("revoked", "Permissions you took back", [{ ...ask("Bash(wc:*)", "revoked", "x", "recommended"), at: "2020-01-02T12:00:00Z" }, ask("Bash(make:*)", "revoked")])] });
    expect((within(card()).getAllByRole("checkbox") as HTMLInputElement[]).map((b) => b.checked)).toEqual([false, false]);
    expect(within(card()).getByText(/^You took this back on \S/)).toBeTruthy();
    expect(within(card()).getAllByText(/^You took this back/)).toHaveLength(1);
  });

  it("lists orch's own with no date, and warns before it is taken back", async () => {
    await settings({ approved: [own] });
    expect(screen.getByText("orch's own, to report tasks")).toBeTruthy();
    expect(screen.getByText("Without this, agents cannot tell orch that they finished.")).toBeTruthy();
    expect(screen.queryByText(/· orch|Invalid Date/)).toBeNull();
    await click(screen.getByRole("button", { name: /^Revoke: / }));
    expect(h.files.RemoveClaudeRules).toHaveBeenCalledWith(root, ["mcp__orch"]);
  });

  it("does not count orch's own as approved by the person", async () => {
    server.perms = view({ approved: [own] });
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    expect(screen.queryByRole("button", { name: /approved$/ })).toBeNull();
  });
});

// internal/grants and internal/doctor at their final shapes.
describe("unknown settings, marked ids and what was taken back", () => {
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const setting = (key: string, more: object = {}) => ({ id: `setting:${key}#${"a".repeat(64)}`, kind: "setting", key, value: '"x"', action: `change claude's ${key} setting`, risk: "risky", group: "outside", source: "project", approvable: false, ...more });
  const gone = { ...rule("Bash(rm:*)", "delete", "risky"), at: "2020-01-02T12:00:00Z" };
  const show = async (perms: object) => {
    server.perms = view(perms);
    render(asked());
    await settle();
  };

  it("says a setting orch does not know, as information only", async () => {
    await show({ groups: groupsOf([sure]), unapproved: [setting("statusLine", { reason: "unknown_key" })] });
    expect(within(card()).getAllByRole("checkbox")).toHaveLength(1);
    expect(within(card()).getByText("orch does not know this setting, so it does not pass it to agents.")).toBeTruthy();
    expect(within(card()).queryByText(/orch cannot forbid/)).toBeNull();
    await click(within(card()).getByRole("button", { name: "Start without allowing any" }));
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["g1"]);
  });

  it.each([false, true])("never ticks a reason it does not know (approvable: %s)", async (approvable) => {
    await show({ unapproved: [found({ approvable, reason: "something_new" })] });
    const box = within(card()).getByRole("checkbox") as HTMLInputElement;
    expect([box.checked, box.disabled]).toEqual([false, true]);
    expect(within(card()).getByText("cannot be approved here")).toBeTruthy();
    expect(within(card()).queryByText("never allowed")).toBeNull();
  });

  it("does not read a setting out of the end of another key", async () => {
    await show({ unapproved: [setting('"a.defaultMode', { value: '"acceptEdits"', approvable: true }), setting("defaultMode", { value: '"acceptEdits"', approvable: true })] });
    expect(within(card()).queryByText("Accept edits without asking")).toBeNull();
  });

  it("sends no text as an id when it would be read as a setting's", async () => {
    await show({ groups: groupsOf([{ ...rule("setting:env#abc", "other", "risky") }]) });
    expect((within(card()).getByRole("checkbox") as HTMLInputElement).disabled).toBe(true);
  });

  it("says on the row when it was taken back, risky ones in their own group", async () => {
    await show({ groups: groupsOf([gone]) });
    expect(within(within(card()).getByRole("region", { name: "Risky: tick only what you need" })).getByText(/^You took this back on \S/)).toBeTruthy();
  });

  it("says it on a refused task's page and in the chat too", async () => {
    server.perms = view({ tasks: [refused([gone])], groups: groupsOf([gone]) });
    await refusedPage();
    expect(screen.getByText(/^You took this back on \S/)).toBeTruthy();
    cleanup();
    server.perms = view({ groups: groupsOf([gone]) });
    const item = { kind: "show" as const, id: "s1", shown: { id: "s1", component: "permissions", v: 1, at, source: "orch" as const, data: {} } };
    render(
      <ShowActionsContext.Provider value={{ conversationId: "c", project: "/p/app", root, blocked: "", openTask: () => {}, runRequest: () => {}, draft: () => {} }}>
        <ShowItem item={item} />
      </ShowActionsContext.Provider>,
    );
    await settle();
    expect(screen.getByText(/^You took this back on \S/)).toBeTruthy();
  });
});

describe("what the card and the lists read like", () => {
  const item = (id: string, more: object = {}) => ({ id, kind: "rule", action: "x", risk: "recommended", group: "other", source: "project", approvable: true, ...more });
  const setting = (id: string, key: string, value: unknown) => item(id, { kind: "setting", key, value: JSON.stringify(value), risk: "risky" });
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const names = () => (within(card()).getAllByRole("checkbox") as HTMLInputElement[]).map((b) => b.closest("label")!.textContent!.trim());
  const startButton = () => screen.getByRole("button", { name: "Start run" });
  const own = (r: string, more: object = {}) => ({ id: r, kind: "rule", rule: r, action: "orch's own, to report tasks", risk: "recommended", group: "project", at: "", via: "orch", ...more });
  const taken = { ...rule("Bash(scripts/task-finish.sh:*)", "revoked", "decide"), id: "Bash(scripts/task-finish.sh:*)", at };

  async function start(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: /^(Start|Iniciar)$/ }));
  }

  it("never gives two rows of a card the same words", async () => {
    await start({ groups: groupsOf([rule("Bash(npm test)", "project"), rule("Bash(npm test *)", "checks", "decide", { action: "use npm test with other options" }), rule("Bash(make:*)", "other"), rule("Bash(make *)", "other", "decide"), rule("Edit(src/**)", "edit"), rule("Write(src)", "edit")]) });
    expect(new Set(names()).size).toBe(names().length);
    expect(names()).toContain("use npm test");
    expect(names()).toContain("use npm test with other options");
  });

  it("says a folder's files are changed, not a pattern", async () => {
    await start({ groups: groupsOf([rule("Edit(src/**)", "edit")]) });
    expect(names()).toEqual(["change files of src"]);
  });

  it("says each known setting in a sentence, with the value behind Details", async () => {
    await start({
      unapproved: [
        setting("s1", "model", "opus"),
        setting("s2", "env", { NODE_ENV: "test", DEMO_URL: "https://demo.example" }),
        setting("s3", "hooks", { PreToolUse: [] }),
        setting("s4", "permissions.additionalDirectories", "/data/demo-shared"),
        setting("s5", "statusLine", { command: "demo" }),
        setting("s6", ".mcp.json.demo", { command: "demo" }),
        setting("s7", "apiKeyHelper", "./key.sh"),
      ],
    });
    for (const words of ["use the model opus", "run with the variables NODE_ENV and DEMO_URL", "run the project's commands when the agent works", "read and change files in /data/demo-shared", "change claude's statusLine setting", "use the demo MCP server", "run a project command to get claude's key"]) {
      expect(within(card()).getByText(words)).toBeTruthy();
    }
    expect(card().textContent).not.toContain("https://demo.example");
    fireEvent.click(within(card()).getByRole("button", { name: "Details: run with the variables NODE_ENV and DEMO_URL" }));
    expect(card().textContent).toContain('"DEMO_URL":"https://demo.example"');
  });

  it.each([
    ["en", "There are 4 permissions to review: 1 recommended, already ticked, 2 for you to decide, and 1 risky."],
    ["es", "Hay 4 permisos para revisar: 1 recomendado ya marcado, 2 los decides tú y 1 tiene riesgo."],
    ["pt", "Há 4 permissões para revisar: 1 recomendada já marcada, 2 para você decidir e 1 com risco."],
  ] as const)("counts in %s what there is to review", async (lang, words) => {
    setLanguage(lang);
    await start({ groups: groupsOf([rule("Bash(wc:*)", "read"), rule("WebSearch", "web", "decide"), rule("WebFetch", "web", "decide"), rm]) });
    expect(screen.getByRole("dialog").textContent).toContain(words);
  });

  it("leaves out the parts that are zero", async () => {
    await start({ groups: groupsOf([rm]) });
    expect(card().textContent).toContain("There is 1 permission to review: 1 risky.");
  });

  it("puts the risky program first on a board card", async () => {
    server.perms = view({ tasks: [refused([ffmpeg, rm])] });
    const board_ = await board();
    expect(within(board_).getByText("It was refused: rm, ffmpeg")).toBeTruthy();
  });

  it("says orch's own warning once above the approved rows", async () => {
    server.perms = view({ approved: [own("mcp__orch"), own("Bash(scripts/task-finish.sh:*)")] });
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    await click(screen.getByRole("button", { name: "Project permissions" }));
    const list = screen.getByRole("region", { name: "Approved permissions" });
    expect(within(list).getAllByText("Without this, agents cannot tell orch that they finished.")).toHaveLength(1);
  });

  it("keeps the warning after one of orch's own is taken back, says which, and gives it back", async () => {
    server.perms = view({ approved: [own("Bash(scripts/task-finish.sh:*)")] });
    h.files.RemoveClaudeRules.mockImplementation(async (_root: string, ids: string[]) => ((server.perms = view({ groups: groupsOf([taken]) })), ids));
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    await click(screen.getByRole("button", { name: "Project permissions" }));
    const list = () => screen.getByRole("region", { name: "Approved permissions" });
    await click(within(list()).getByRole("button", { name: "Revoke: report a task done" }));
    expect(within(list()).getByText("Without this, agents cannot tell orch that they finished.")).toBeTruthy();
    expect(within(list()).getByText("You took back: report a task done.")).toBeTruthy();
    h.files.AllowClaude.mockImplementation(async (_root: string, ids: string[]) => ((server.perms = view({ approved: [own("Bash(scripts/task-finish.sh:*)")] })), ids));
    await click(within(list()).getByRole("button", { name: "Give back: report a task done" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(scripts/task-finish.sh:*)"]);
    expect(screen.queryByText("You took back: report a task done.")).toBeNull();
  });

  it("says the same on the card before a run, even once answered", async () => {
    localStorage.setItem(`orch.perms.answered:${root}`, JSON.stringify({ groups: { revoked: [JSON.stringify(["rule", taken.id, taken.rule])] }, found: [] }));
    await start({ groups: groupsOf([taken]) });
    expect(within(card()).getByText("Without this, agents cannot tell orch that they finished.")).toBeTruthy();
    expect(within(card()).getByText("You took back: report a task done.")).toBeTruthy();
    h.files.AllowClaude.mockImplementation(async (_root: string, ids: string[]) => ((server.perms = view()), ids));
    await click(within(card()).getByRole("button", { name: "Give back: report a task done" }));
    expect(within(card()).queryByText("You took back: report a task done.")).toBeNull();
    await click(within(card()).getByRole("button", { name: "Start" }));
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("says nothing of orch's own for a refused rule that is not orch's", async () => {
    await start({ groups: groupsOf([{ ...taken, group: "other", risk: "risky" }]) });
    expect(within(card()).queryByText(/^You took back:/)).toBeNull();
  });

  it("disables Start run while the run is starting", async () => {
    h.projects.StartRun.mockReturnValue(new Promise(() => {}));
    await start({});
    expect(screen.getByText("Starting the run…")).toBeTruthy();
    expect(startButton().getAttribute("aria-disabled")).toBe("true");
    await click(startButton());
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("starts no run when the server is gone by the time the permissions are read", async () => {
    let gone: (ev: { data: object }) => void = () => {};
    const lab = { id: "ab12cd34", name: "Lab", target: "me@lab", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" };
    h.servers.List.mockResolvedValue([lab]);
    h.on.mockImplementation((name: string, f: (ev: { data: object }) => void) => {
      if (name === "server") gone = f;
      return () => {};
    });
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url.endsWith("/api/claude-permissions")) gone({ data: { ...lab, state: "offline" } });
      return base(url, init);
    });
    try {
      const remote = "remote://ab12cd34/srv/demo";
      render(<RunPanel root={remote} server="Lab" running={false} project={{ ...project([]), id: "demo", root: remote } as ProjectTasks} confirmRun />);
      await settle();
      const ask = screen.queryByRole("alertdialog");
      if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
      expect(h.projects.StartRun).not.toHaveBeenCalled();
      expect(toasts.snapshot().visible.map((x) => x.text)).toContain("The run did not start: Lab is offline. Reconnect from the servers list once it is reachable; your terminals there will be offered again.");
    } finally {
      fetchMock.mockImplementation(base);
    }
  });
});

describe("agents that work through ACP", () => {
  const agent = (more: object = {}) => ({ agent: "demo-agent", command: "demo-agent acp", approved: false, required: true, blocked_tasks: ["T1", "T2"], sentence: "Let demo-agent work: orch allows all it asks.", pin: "p1", approve_command: "orch approve acp demo-agent", ...more });
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const box = () => within(card()).getByRole("checkbox", { name: "Let demo-agent work on this project" }) as HTMLInputElement;
  const approve = () => h.personal.ApproveACP.mockImplementation(async () => ((server.perms = view({ acp: [agent({ approved: true, blocked_tasks: [] })] })), { agent: agent({ approved: true }), changed: false }));
  const todo = () => project([task({ status: "todo", permission_denials: undefined })]);

  async function start(perms: object, at = root) {
    server.perms = view(perms);
    h.servers.List.mockResolvedValue([{ id: "ab12cd34", name: "Lab", target: "me@lab", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" }]);
    render(<Tasks workspace={{ root: at, name: "app", project: { ...todo(), root: at } }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun servers={[{ id: "ab12cd34", name: "Lab", target: "me@lab", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" }]} />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }

  it("shows one risky row, unticked, with the whole command and the limits behind Details", async () => {
    await start({ acp: [agent()] });
    expect(box().checked).toBe(false);
    expect(within(card()).getByText("Risky")).toBeTruthy();
    expect(within(card()).getByText("2 tasks of demo-agent will wait until you approve it.")).toBeTruthy();
    expect(within(card()).getByText("Permissions do not limit it: orch allows all it asks for, also deleting files or pushing changes.")).toBeTruthy();
    expect(within(card()).getByText("An agent of this project needs your approval to work.")).toBeTruthy();
    expect(within(card()).queryByRole("heading", { name: "Risky: tick only what you need" })).toBeTruthy();
    expect(card().textContent).not.toContain("ACP");
    const command = within(card()).getByText("demo-agent acp");
    expect(command.tagName).toBe("CODE");
    expect(command.className).not.toMatch(/truncate|line-clamp|ellipsis/);
    expect(box().getAttribute("aria-describedby")).toContain(command.id);
    expect(card().textContent).not.toContain("cannot check");
    fireEvent.click(within(card()).getByRole("button", { name: "Details: Let demo-agent work on this project" }));
    expect(within(card()).getByText(/orch cannot check what the command downloads or finds on PATH/)).toBeTruthy();
    expect(within(card()).getByText("It connects through ACP.")).toBeTruthy();
    expect(within(card()).getByText("Let demo-agent work: orch allows all it asks.")).toBeTruthy();
  });

  it("takes each of two agents with one command as its own tick", async () => {
    approve();
    await start({ acp: [agent(), agent({ agent: "demo-other", approve_command: "orch approve acp demo-other" })] });
    fireEvent.click(box());
    const other = within(card()).getByRole("checkbox", { name: "Let demo-other work on this project" }) as HTMLInputElement;
    expect([box().checked, other.checked]).toEqual([true, false]);
    await click(within(card()).getByRole("button", { name: "Allow the ticked one and start" }));
    expect(h.personal.ApproveACP.mock.calls).toEqual([[root, "demo-agent", "p1"]]);
  });

  it("approves a ticked agent by its pin and starts, outside the claude count", async () => {
    approve();
    await start({ groups: groupsOf([rm]), acp: [agent()] });
    expect(card().textContent).toContain("There are 2 permissions to review: 2 risky.");
    fireEvent.click(box());
    await click(within(card()).getByRole("button", { name: "Allow the ticked one and start" }));
    expect(h.personal.ApproveACP).toHaveBeenCalledWith(root, "demo-agent", "p1");
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, [rm.rule]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("does not start when what was shown changed", async () => {
    h.personal.ApproveACP.mockImplementation(async () => ((server.perms = view({ acp: [agent({ pin: "p2" })] })), { agent: agent({ pin: "p2" }), changed: true }));
    await start({ acp: [agent()] });
    fireEvent.click(box());
    await click(within(card()).getByRole("button", { name: "Allow the ticked one and start" }));
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(within(card()).getByText("The command changed since you saw it. Read it again before you approve.")).toBeTruthy();
    expect(card().textContent).not.toContain("This changed.");
    expect(box().checked).toBe(false);
  });

  it("is used with claude rules of its own too, and is not asked again once answered", async () => {
    await start({ uses_claude: false, acp: [agent()] });
    await click(within(card()).getByRole("button", { name: "Start without allowing any" }));
    expect(h.personal.ApproveACP).not.toHaveBeenCalled();
    expect(h.personal.LeaveACP).toHaveBeenCalledWith(root, ["demo-agent"]);
    cleanup();
    clearPermissions();
    h.projects.StartRun.mockClear();
    await start({ uses_claude: false, acp: [agent({ left: true })] });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("shows a problem with no way to approve", async () => {
    await start({ acp: [agent({ problem: "the command runs ./demo, a file of the project", pin: "" })] });
    expect(within(card()).getByText("Cannot be approved. Detail: the command runs ./demo, a file of the project")).toBeTruthy();
    expect(within(card()).queryByRole("checkbox")).toBeNull();
    expect(within(card()).getByRole("button", { name: "Start" })).toBeTruthy();
  });

  it("shows a server's command to copy instead of a box", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    await start({ acp: [agent()] }, "remote://ab12cd34/srv/demo");
    expect(within(card()).queryByRole("checkbox")).toBeNull();
    expect(within(card()).getByText("To approve it, run this on Lab:")).toBeTruthy();
    expect(within(card()).getByText("cd '/srv/demo' && orch approve acp demo-agent")).toBeTruthy();
    await click(within(card()).getByRole("button", { name: "Copy the command for demo-agent" }));
    expect(writeText).toHaveBeenCalledWith("cd '/srv/demo' && orch approve acp demo-agent");
  });

  it("approves and revokes in the project's settings", async () => {
    approve();
    h.personal.RevokeACP.mockImplementation(async () => ((server.perms = view({ acp: [agent()] })), { agent: agent(), changed: false }));
    server.perms = view({ acp: [agent()] });
    const data = { path: `${root}/config.yaml`, values: {}, config: {} };
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => (url.endsWith("/api/config/effective") ? answer(data) : base(url, init)));
    try {
      render(<ProjectSettings project={project([])} onOpenFile={() => {}} />);
      await settle();
      await click(screen.getByRole("button", { name: "Approve: Let demo-agent work on this project" }));
      expect(h.personal.ApproveACP).toHaveBeenCalledWith(root, "demo-agent", "p1");
      await click(screen.getByRole("button", { name: "Revoke: Let demo-agent work on this project" }));
      expect(h.personal.RevokeACP).toHaveBeenCalledWith(root, "demo-agent");
      expect(screen.getByRole("button", { name: "Approve: Let demo-agent work on this project" })).toBeTruthy();
    } finally {
      fetchMock.mockImplementation(base);
    }
  });

  it("keeps the way to the list in the run panel", async () => {
    server.perms = view({ uses_claude: false, acp: [agent({ approved: true, blocked_tasks: [] })] });
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    await click(screen.getByRole("button", { name: "1 agent approved" }));
    expect(screen.getByRole("button", { name: "Revoke: Let demo-agent work on this project" })).toBeTruthy();
  });
});

describe("a start refused by a server that is gone", () => {
  const since = "2026-01-02T14:05:00Z";
  const remote = "remote://ab12cd34/srv/demo";
  it.each([
    ["en", "Start run", /^The run did not start: Lab has been offline since [^(]*05[^(]*\. Reconnect/],
    ["es", "Iniciar ejecución", /^La ejecución no arrancó: Lab está sin conexión desde las [^(]*05[^(]*\. Vuelve a conectar/],
    ["pt", "Iniciar execução", /^A execução não começou: Lab está sem conexão desde as [^(]*05[^(]*\. Reconecte/],
  ] as const)("says in %s first that the run did not start, once", async (lang, _button, words) => {
    setLanguage(lang);
    h.servers.List.mockResolvedValue([{ id: "ab12cd34", name: "Lab", target: "me@lab", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" }]);
    h.projects.StartRun.mockRejectedValue(Object.assign(new Error("offline"), { cause: { code: "remote.offline", params: { server: "Lab", state: "offline", since } } }));
    render(<RunPanel root={remote} server="Lab" running={false} confirmRun />);
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: new RegExp("^(Start|Iniciar)$") }));
    const said = toasts.snapshot().visible.map((x) => x.text);
    expect(said).toHaveLength(1);
    expect(said[0]).toMatch(words);
  });
});

describe("a run asked for on a server's folder", () => {
  it("starts after the permissions card, with the server list read since the panel opened", async () => {
    const remote = "remote://ab12cd34/srv/demo";
    h.servers.List.mockResolvedValue([{ id: "ab12cd34", name: "Lab", target: "me@lab", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" }]);
    server.perms = view({ groups: groupsOf([rule("Bash(wc:*)", "read")]) });
    render(<RunPanel root={remote} server="Lab" running={false} project={{ ...project([]), id: "demo", root: remote } as ProjectTasks} confirmRun />);
    await settle();
    await click(within(screen.getByRole("dialog", { name: "Before the agents start" })).getByRole("button", { name: "Start without allowing any" }));
    expect(toasts.snapshot().visible.map((x) => x.text)).toEqual([]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });
});

describe("taken back and not deniable", () => {
  const make = { id: "Bash(make:*)", kind: "rule", rule: "Bash(make:*)", action: "x", risk: "decide", group: "other", at, via: "desktop" };
  const held = { id: "Bash(make:*)", rule: "Bash(make:*)", note: "orch cannot deny it" };
  const sure = "orch cannot forbid it without shutting something you approved: claude takes it from its own settings.";
  const list = () => screen.getByRole("region", { name: /^(Approved permissions|Project permissions)$/ });
  const open = async (perms: object) => {
    server.perms = view(perms);
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
  };

  it("says it under Revoked when it is taken back, once, with the raw rule behind Details", async () => {
    h.files.RemoveClaudeRules.mockImplementation(async (_root: string, ids: string[]) => ((server.perms = view({ undenied: [held] })), ids));
    await open({ approved: [make], undenied: [] });
    await click(screen.getByRole("button", { name: "1 permission approved" }));
    await click(within(list()).getByRole("button", { name: "Revoke: use make" }));
    expect(within(list()).getByText("You took it back, but claude may still have it")).toBeTruthy();
    expect(within(list()).getAllByText(sure)).toHaveLength(1);
    expect(within(list()).getByText("use make")).toBeTruthy();
    expect(list().textContent).not.toContain("It applies from the next task.");
        expect(list().textContent).not.toContain("Bash(make:*)");
    expect(list().textContent).not.toContain("orch cannot deny it");
    fireEvent.click(within(list()).getByRole("button", { name: "Details: use make" }));
    expect(within(list()).getByText("Bash(make:*)")).toBeTruthy();
  });

  it("says nothing of it when the one taken back is denied", async () => {
    h.files.RemoveClaudeRules.mockImplementation(async (_root: string, ids: string[]) => ((server.perms = view()), ids));
    await open({ approved: [make] });
    await click(screen.getByRole("button", { name: "1 permission approved" }));
    await click(within(list()).getByRole("button", { name: "Revoke: use make" }));
    expect(screen.queryByText(sure, { exact: false })).toBeNull();
  });

  it("keeps a line for each in the project's permissions, in the rule's words", async () => {
    await open({ undenied: [held, { id: "Bash(rm:*)", rule: "Bash(rm:*)", note: "n" }], groups: groupsOf([{ ...rm, id: "Bash(rm:*)", action: "delete files with rm" } as Rule]) });
    await click(screen.getByRole("button", { name: "Project permissions" }));
    expect(within(list()).getByText("use make")).toBeTruthy();
    expect(within(list()).getByText("delete files with rm")).toBeTruthy();
    expect(within(list()).getAllByText(sure)).toHaveLength(1);
    expect(within(list()).queryByRole("checkbox")).toBeNull();
  });

  it.each([
    ["es", "Lo sacaste, pero claude lo puede tener igual"],
    ["pt", "Você tirou isto, mas o claude ainda pode tê-lo"],
  ] as const)("says it in %s in the project's settings", async (lang, words) => {
    setLanguage(lang);
    server.perms = view({ undenied: [held] });
    const data = { path: `${root}/config.yaml`, values: {}, config: {} };
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => (url.endsWith("/api/config/effective") ? answer(data) : base(url, init)));
    try {
      render(<ProjectSettings project={project([])} onOpenFile={() => {}} />);
      await settle();
      expect(screen.getByText(words)).toBeTruthy();
    } finally {
      fetchMock.mockImplementation(base);
    }
  });

  it("is never in the card before a run", async () => {
    server.perms = view({ undenied: [held], groups: groupsOf([rule("Bash(wc:*)", "read")]) });
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const card = screen.getByRole("dialog", { name: "Before the agents start" });
    expect(card.textContent).not.toContain("may still have it");
    expect(within(card).getAllByRole("checkbox")).toHaveLength(1);
  });
});

describe("the engine's sentence on an ACP agent", () => {
  const said = (command: string, more = "") => `Let demo-agent, run with \`${command}\`, work on this project. It connects through ACP: orch allows everything it asks for, including what you refused for claude.${more}`;
  const alone = " No task is routed to it: a run can reach it by escalation, failover or handover_to.";
  const details = async (lang: "es" | "pt", sentence: string) => {
    setLanguage(lang);
    server.perms = view({ acp: [{ agent: "demo-agent", command: "demo-agent acp", approved: false, required: true, blocked_tasks: [], sentence, pin: "p1", approve_command: "orch approve acp demo-agent" }] });
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    return screen.getByRole("dialog").textContent;
  };

  it.each([
    ["es", "Dejar que demo-agent trabaje en este proyecto", "Ninguna tarea va a él"],
    ["pt", "Deixar demo-agent trabalhar neste projeto", "Nenhuma tarefa vai para ele"],
  ] as const)("is said in %s in our words", async (lang, ours, noTask) => {
    const text = await details(lang, said("demo-agent acp", alone));
    expect(text).toContain(ours);
    expect(text).toContain(noTask);
    expect(text).not.toContain("work on this project");
    expect(text).not.toContain("escalation");
    expect(text).not.toContain("ACP");
  });

  it("is shown as sent, under Details, when it is not one we know", async () => {
    expect(await details("es", `${said("demo-agent acp")} It can also do something new.`)).not.toContain("something new");
    fireEvent.click(screen.getByRole("button", { name: /^Detalles/ }));
    expect(screen.getByRole("dialog").textContent).toContain("something new");
  });
});

describe("an ACP agent left out, and why one cannot be approved", () => {
  const agent = (more: object = {}) => ({ agent: "demo-agent", command: "demo-agent acp", approved: false, required: false, left: false, may_run_project_files: false, blocked_tasks: [], sentence: "s", pin: "p1", approve_command: "orch approve acp demo-agent", ...more });
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const press = (name: string) => click(within(card()).getByRole("button", { name }));
  const lab = { id: "ab12cd34", name: "Lab", target: "me@lab", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" };

  async function start(perms: object, at = root) {
    server.perms = view(perms);
    h.servers.List.mockResolvedValue([lab]);
    render(<Tasks workspace={{ root: at, name: "app", project: { ...project([task({ status: "todo", permission_denials: undefined })]), root: at } }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun servers={[lab]} />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }

  it("says before the press that the unticked one's tasks wait, and records it", async () => {
    await start({ acp: [agent(), agent({ agent: "demo-other", required: true, blocked_tasks: ["T1", "T2"] })] });
    expect(within(card()).getByText("The tasks of demo-agent will wait until you approve it.")).toBeTruthy();
    expect(within(card()).getByText("2 tasks of demo-other will wait until you approve it.")).toBeTruthy();
    await press("Start without allowing any");
    expect(h.personal.LeaveACP).toHaveBeenCalledWith(root, ["demo-agent", "demo-other"]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("records only the unticked one when another is approved", async () => {
    h.personal.ApproveACP.mockResolvedValue({ agent: agent(), changed: false });
    await start({ acp: [agent(), agent({ agent: "demo-other" })] });
    fireEvent.click(within(card()).getByRole("checkbox", { name: "Let demo-agent work on this project" }));
    expect(within(card()).queryByText("The tasks of demo-agent will wait until you approve it.")).toBeNull();
    await press("Allow the ticked one and start");
    expect(h.personal.LeaveACP).toHaveBeenCalledWith(root, ["demo-other"]);
  });

  it("starts nothing when it cannot be recorded", async () => {
    h.personal.LeaveACP.mockRejectedValueOnce(new Error("read-only"));
    await start({ acp: [agent()], groups: groupsOf([rm]) });
    await press("Start without allowing any");
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(within(card()).getByRole("alert").textContent).toContain("Your answer could not be saved, so the run did not start. Detail: read-only");
    expect(within(card()).getByText("Saved: what you left unticked for claude.")).toBeTruthy();
    await press("Try again");
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("records nothing on Cancel", async () => {
    await start({ acp: [agent()] });
    await press("Cancel");
    expect(h.personal.LeaveACP).not.toHaveBeenCalled();
  });

  it("shows one already left with the way to approve it, and does not ask for it alone", async () => {
    await start({ acp: [agent({ left: true })] });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
    cleanup();
    await start({ acp: [agent({ left: true }), agent({ agent: "demo-other" })] });
    expect(within(card()).getByText("You did not allow it: its tasks wait.")).toBeTruthy();
    expect(within(card()).getByRole("checkbox", { name: "Let demo-agent work on this project" })).toBeTruthy();
    await press("Start without allowing any");
    expect(h.personal.LeaveACP).toHaveBeenCalledWith(root, ["demo-other"]);
  });

  it("promises nothing on a server's folder, and shows the command", async () => {
    await start({ acp: [agent()] }, "remote://ab12cd34/srv/demo");
    expect(card().textContent).not.toContain("will wait until you approve");
    expect(within(card()).getByText("If you start now, demo-agent will work without your approval. To leave it out, run this on Lab:")).toBeTruthy();
    expect(within(card()).getByText("cd '/srv/demo' && orch approve acp demo-agent --leave")).toBeTruthy();
    await press("Start");
    expect(h.personal.LeaveACP).not.toHaveBeenCalled();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("says in the row that the program may run the project's files", async () => {
    await start({ acp: [agent({ may_run_project_files: true })] });
    expect(within(card()).getByText("orch cannot tell whether this program runs files of the project, which can change after your yes.")).toBeTruthy();
  });

  it.each([
    ["program_not_found", { program: "demo" }, "demo was not found: install it, or fix the command in the project's configuration (acp.agents)."],
    ["project_file", { path: "./demo" }, "It runs a file of the project (./demo), which can change after your yes, so it cannot be approved. Point it to a program outside the project."],
    ["unverifiable_command", { program: "sh" }, "sh runs files of the project, which can change after your yes, so it cannot be approved."],
    ["file_unreadable", { path: "/demo/f" }, "orch cannot read /demo/f: check that it is there and that you may read it."],
    ["config_unreadable", { path: "/demo/c" }, "orch cannot read /demo/c: fix that file."],
    ["no_fixed_version", { package: "demo-pkg" }, "demo-pkg has no fixed version. Give an exact one, such as package@1.2.3, to be able to approve it."],
    ["command_empty", {}, "It has no command: write one in the project's configuration (acp.agents)."],
    ["unknown_agent", {}, "orch does not know this agent: give its command in the project's configuration (acp.agents)."],
    ["no_distribution", {}, "There is no build of this agent for this computer: give its command in the project's configuration (acp.agents)."],
    ["invalid_agent", {}, "The agent's name is not valid: rename it in the project's configuration (acp.agents)."],
    ["other", {}, "Cannot be approved. Detail: the engine's own words"],
    ["something_new", {}, "Cannot be approved. Detail: the engine's own words"],
  ])("says why for %s", async (problem_code, problem_params, words) => {
    await start({ acp: [agent({ problem: "the engine's own words", problem_code, problem_params })] });
    expect(within(card()).getByText(words)).toBeTruthy();
    expect(within(card()).queryByRole("checkbox")).toBeNull();
  });

  it.each([
    ["es", "Pon una versión exacta, por ejemplo paquete@1.2.3, para poder aprobarlo", "No lo permitiste: sus tareas esperan"],
    ["pt", "Informe uma versão exata, por exemplo pacote@1.2.3, para poder aprovar", "Você não permitiu: as tarefas dele esperam"],
  ] as const)("says it in %s", async (lang, fix, left) => {
    setLanguage(lang);
    server.perms = view({ acp: [agent({ problem: "x", problem_code: "no_fixed_version", problem_params: { package: "demo-pkg" } }), agent({ agent: "demo-other", left: true })] });
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    await click(screen.getByRole("button", { name: /(permiso opcional|permissão opcional|Permisos del proyecto|Permissões do projeto)/ }));
    const text = screen.getByRole("dialog").textContent;
    expect(text).toContain(fix);
    expect(text).toContain(left);
  });
});

describe("the ACP rows' places and the panel", () => {
  const agent = (more: object = {}) => ({ agent: "demo-agent", command: "demo-agent acp", approved: false, required: true, blocked_tasks: ["T1", "T2"], sentence: "s", pin: "p1", approve_command: "orch approve acp demo-agent", ...more });
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  async function open(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    const ask = screen.queryByRole("alertdialog");
    if (ask) await click(within(ask).getByRole("button", { name: "Start" }));
  }

  it("says the permissions above do not limit it only under a list, and counts it with the risky ones", async () => {
    await open({ groups: groupsOf([rm]), acp: [agent()], settings_tracked: true });
    expect(card().textContent).toContain("The permissions above do not limit it");
    expect(within(card()).getAllByRole("heading", { name: "Risky: tick only what you need" })).toHaveLength(1);
    expect(card().textContent).toContain("The settings file is in git");
  });

  it("says nothing of the settings file with only ACP, nor asks to choose with nothing to tick", async () => {
    await open({ settings_tracked: true, acp: [agent({ problem: "p", problem_code: "command_empty" })] });
    expect(card().textContent).not.toContain("The settings file is in git");
    expect(card().textContent).not.toContain("Choose");
    expect(card().textContent).not.toContain("tick only");
  });

  it("keeps one way on after a failed save, until the answer changes", async () => {
    h.personal.LeaveACP.mockRejectedValueOnce(new Error("read-only"));
    await open({ acp: [agent()] });
    await click(within(card()).getByRole("button", { name: "Start without allowing any" }));
    expect(within(card()).getAllByRole("button", { name: /Try again|Start|Allow/ }).map((b) => b.textContent)).toEqual(["Try again"]);
    fireEvent.click(within(card()).getByRole("checkbox"));
    expect(within(card()).queryByRole("button", { name: "Try again" })).toBeNull();
    expect(within(card()).getByRole("button", { name: "Allow the ticked one and start" })).toBeTruthy();
  });

  it("names the approved agents apart in the run panel", async () => {
    server.perms = view({ approved: [{ id: "Bash(make:*)", kind: "rule", rule: "Bash(make:*)", action: "x", risk: "decide", group: "other", at, via: "desktop" }], acp: [agent({ approved: true, blocked_tasks: [] })] });
    render(<RunPanel root={root} server="" running={false} project={project([])} />);
    await settle();
    expect(screen.getByRole("button", { name: "1 permission approved \u00b7 1 agent approved" })).toBeTruthy();
  });
});

describe("what the card promises of an ACP agent, and how it shows its command", () => {
  const agent = (more: object = {}) => ({ agent: "demo-agent", command: "demo-agent acp", approved: false, required: false, blocked_tasks: [], sentence: "s", pin: "p1", approve_command: "orch approve acp demo-agent", ...more });
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const remote = "remote://ab12cd34/srv/demo";
  const lab = { id: "ab12cd34", name: "Lab", target: "me@lab", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" };
  const open = async (perms: object, at = root) => {
    server.perms = view(perms);
    h.servers.List.mockResolvedValue([lab]);
    render(<RunPanel root={at} server={at === root ? "" : "Lab"} running={false} project={{ ...project([]), id: "demo", root: at } as ProjectTasks} confirmRun />);
    await settle();
  };
  const unheld = "If you start now, demo-agent will work without your approval. To leave it out, run this on Lab:";

  it("says on a server that an agent nothing holds will work without approval", async () => {
    await open({ acp: [agent()] }, remote);
    expect(within(card()).getByText(unheld)).toBeTruthy();
    expect(within(card()).getByText("To approve it, run this on Lab:")).toBeTruthy();
    expect(card().textContent).not.toContain("will wait");
    expect(card().textContent).not.toContain("needs your approval to work");
    expect(within(card()).getByText("An agent of this project does not have your approval yet.")).toBeTruthy();
  });

  it("says on a server that its tasks wait when the folder holds it", async () => {
    await open({ acp: [agent({ required: true, blocked_tasks: ["T1", "T2"] })] }, remote);
    expect(within(card()).getByText("2 tasks of demo-agent will wait until you approve it.")).toBeTruthy();
    expect(within(card()).getByText("To leave it out:")).toBeTruthy();
    expect(card().textContent).not.toContain("without your approval");
  });

  it("says it will wait when the run records an answer for claude there", async () => {
    await open({ groups: groupsOf([rm]), acp: [agent()] }, remote);
    expect(within(card()).getByText("The tasks of demo-agent will wait until you approve it.")).toBeTruthy();
    expect(card().textContent).not.toContain("without your approval");
  });

  it("keeps apart the ones that cannot be approved, with cause and command only", async () => {
    await open({ acp: [agent({ required: true }), agent({ agent: "demo-other", required: true }), agent({ agent: "demo-stuck", command: "sh ./demo", required: true, problem: "x", problem_code: "command_empty" })] });
    expect(within(card()).getByText("2 agents need your approval and 1 cannot be approved yet.")).toBeTruthy();
    const stuck = within(card()).getByRole("region", { name: "Cannot be approved yet" });
    expect(within(stuck).getByText("demo-stuck")).toBeTruthy();
    expect(within(stuck).getByText("sh ./demo")).toBeTruthy();
    expect(stuck.textContent).not.toContain("work on this project");
    expect(stuck.textContent).not.toContain("do not limit");
    expect(within(stuck).queryByText("Risky")).toBeNull();
    expect(within(stuck).queryByRole("checkbox")).toBeNull();
  });

  it("says when none of those left can be approved", async () => {
    await open({ acp: [agent({ required: true, problem: "x", problem_code: "command_empty" })] });
    expect(within(card()).getByText("None of the agents left can be approved yet: their tasks will wait.")).toBeTruthy();
  });

  it("shows a long command whole, with no box of its own to scroll", async () => {
    const long = `demo-agent ${"x".repeat(900)}`;
    await open({ acp: [agent({ command: long })] });
    const command = within(card()).getByText(long);
    expect(command.className).not.toMatch(/overflow-auto|overflow-y|max-h|break-all/);
    expect(card().textContent).not.toContain("characters long");
  });

  it("marks each space of a run of two or more", async () => {
    await open({ acp: [agent({ command: "demo-agent  --x   y z" })] });
    expect(card().querySelector("code")!.textContent).toBe("demo-agent\u2423\u2423--x\u2423\u2423\u2423y z");
  });

  it("says in the usual confirmation that a left agent's tasks wait, with the way to the permissions", async () => {
    await open({ acp: [agent({ required: true, left: true, blocked_tasks: ["T1"] })] });
    const ask = screen.getByRole("alertdialog");
    expect(ask.textContent).toContain("1 task of demo-agent will wait: you left it out.");
    await click(within(ask).getByRole("button", { name: "Project permissions" }));
    expect(screen.getByRole("dialog", { name: "Project permissions" })).toBeTruthy();
  });
});
