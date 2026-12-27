// @vitest-environment jsdom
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
  files: { ClaudeAllowProposal: vi.fn(), AllowClaude: vi.fn(), RemoveClaudeRules: vi.fn(), LeaveClaudeRules: vi.fn(), Worktrees: () => new Promise(() => {}) },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers, Files: h.files, ChatService: {}, Git: { TaskSource: () => new Promise(() => {}) } }));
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

type Rule = { rule: string; action: string; asked: number; granted: boolean; group: string; risk: string; blocked_by?: string };
const rule = (r: string, group: string, risk = "recommended", more: Partial<Rule> = {}): Rule => ({ rule: r, action: "x", asked: 1, granted: false, group, risk, ...more });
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
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  h.projects.StartRun.mockResolvedValue({ running: true });
  h.files.AllowClaude.mockImplementation(async (_root: string, rules: string[]) => rules);
  h.files.LeaveClaudeRules.mockImplementation(async (_root: string, rules: string[]) => rules);
  h.files.RemoveClaudeRules.mockImplementation(async (_root: string, rules: string[]) => rules);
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

describe("a refused task's notice", () => {
  it("says what was refused in plain words and allows it in one click", async () => {
    const card = await board();
    expect(within(card).getByText("use ffmpeg")).toBeTruthy();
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

  it("asks which groups when something is risky, unchecked, and grants only those checked", async () => {
    server.perms = view({ tasks: [refused([ffmpeg, rm])] });
    const card = await board();
    await click(within(card).getByRole("button", { name: "Allow and try again…" }));
    const dialog = screen.getByRole("dialog");
    const boxes = within(dialog).getAllByRole("checkbox") as HTMLInputElement[];
    expect(boxes.map((b) => [b.name, b.checked])).toEqual([["other", true], ["delete", false]]);
    expect(within(dialog).getByText("Risky")).toBeTruthy();
    expect(within(dialog).getByText("Bash(rm:*)")).toBeTruthy(); // under "See exactly what is allowed"
    await click(within(dialog).getByRole("button", { name: "Allow and try again" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ffmpeg:*)"]);
  });

  it("shows control and direction characters of a rule", async () => {
    server.perms = view({ tasks: [refused([rule("Bash(a\u202eb:*)", "other", "decide")])] });
    const card = await board();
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
    server.perms = view({ tasks: [refused([ffmpeg, rule("Bash(jq:*)", "read")])] });
    await click(allowButton(card));
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    expect(server.posts).toHaveLength(0);
    expect(within(card).getByText("This changed. Check it and allow again.")).toBeTruthy();
    expect(within(card).getByText("use jq")).toBeTruthy();
    await click(allowButton(card));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(ffmpeg:*)", "Bash(jq:*)"]);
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
    const card = await board();
    expect(within(card).getByText("Still refused by deny Bash(ffmpeg:*)")).toBeTruthy();
    expect(within(card).getByText(/No rule can allow this/)).toBeTruthy();
    expect(within(card).getByText("Bash(sudo x)")).toBeTruthy();
  });

  it("another CLI's refusals are shown with why there is no button", async () => {
    server.perms = view({ tasks: [refused([], { backend: "agy", grantable: false, calls: ["run_command"] })] });
    const card = await board();
    expect(within(card).getByText("run_command")).toBeTruthy();
    expect(within(card).getByText(/agy permissions are your own settings/)).toBeTruthy();
    expect(within(card).queryByRole("button", { name: /Allow|Try again/ })).toBeNull();
  });

  it("disables Allow with the reason when the settings cannot be written", async () => {
    server.perms = view({ problem: { code: "claude.settings_readonly", reason: ".claude/settings.json is read-only" }, tasks: [refused([ffmpeg])] });
    const card = await board();
    expect((allowButton(card) as HTMLButtonElement).disabled).toBe(true);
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
    const card = await board();
    expect(within(card).getByText("These run programs as you.")).toBeTruthy();
    expect(within(card).getByText("Look before allowing.")).toBeTruthy();
  });

  it("translates a known group by its id, whatever the engine's words", async () => {
    setLanguage("es");
    server.perms = view({ groups: worded("other", "Reworded detail.", "Reworded warning."), tasks: [refused([ffmpeg])] });
    render(<Tasks workspace={{ root, name: "app", project: project([task()]) }} selected="" onSelect={() => {}} onInit={() => {}} />);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
    await settle();
    expect(screen.queryByText(/Reworded/)).toBeNull();
    expect(screen.getByText(/^Programas que pueden cambiar archivos o ejecutar otros/)).toBeTruthy();
    expect(screen.getByText(/pueden hacer todo lo que tu usuario puede/)).toBeTruthy();
  });

  it("says a rule deletes because orch says so, whatever the program", async () => {
    server.perms = view({ tasks: [refused([rule("Bash(wipe:*)", "delete", "risky", { action: "delete files with wipe" })])] });
    const card = await board();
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
    const notice = within(card).getByText("use ffmpeg").closest("div") as HTMLElement;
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
  const groups = groupsOf([rule("Bash(cat:*)", "read"), rule("WebSearch", "web", "decide"), rm]);
  async function start() {
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start" }));
  }
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });

  it("lists what is missing, with the recommended groups checked, and starts after allowing", async () => {
    server.perms = view({ groups });
    await start();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    const boxes = within(card()).getAllByRole("checkbox") as HTMLInputElement[];
    expect(boxes.map((b) => [b.name, b.checked])).toEqual([["read", true], ["web", false], ["delete", false]]);
    expect(within(card()).getByText("You decide")).toBeTruthy();
    await click(within(card()).getByRole("button", { name: "Allow and start" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(cat:*)"]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("starts without allowing, writing nothing", async () => {
    server.perms = view({ groups });
    await start();
    await click(within(card()).getByRole("button", { name: "Start without allowing" }));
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
    await click(within(card()).getByRole("button", { name: "Allow and start" }));
    expect(within(card()).getByRole("alert").textContent).toContain("disk full");
    expect(h.projects.StartRun).not.toHaveBeenCalled();
  });

  it("shows the new list instead of granting one that changed", async () => {
    server.perms = view({ groups });
    await start();
    server.perms = view({ groups: groupsOf([rule("Bash(cat:*)", "read"), rule("Bash(ls:*)", "read")]) });
    await click(within(card()).getByRole("button", { name: "Allow and start" }));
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
    server.perms = view({ groups: groupsOf([rule("Bash(cat:*)", "read")]) });
    await chat();
    h.files.AllowClaude.mockImplementation(async () => {
      server.perms = view();
      return [];
    });
    await click(screen.getByRole("button", { name: "Allow" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(cat:*)"]);
    expect(screen.getByText("Agents have what they need.")).toBeTruthy();
  });
});

describe("rules found in the project that nobody approved", () => {
  const found = (r: string, risk = "decide", more = {}) => ({ rule: r, action: "x", risk, group: "other", source: "project", approvable: true, ...more });
  const make = found("Bash(make:*)");
  const just = found("Bash(just:*)");

  // The card before a run is where they are first shown.
  async function panel() {
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start" }));
  }
  const list = () => screen.getByRole("region", { name: /^This project already comes with/ });
  const button = (name: string) => within(list()).getByRole("button", { name });

  it("lists them once in plain words, and approving one grants exactly it", async () => {
    server.perms = view({ unapproved: [make, just] });
    await panel();
    expect(within(list()).getByText("use make")).toBeTruthy();
    await click(button("Approve: use make"));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(make:*)"]);
  });

  it("refuses one", async () => {
    server.perms = view({ unapproved: [make] });
    await panel();
    await click(button("Refuse: use make"));
    expect(h.files.RemoveClaudeRules).toHaveBeenCalledWith(root, ["Bash(make:*)"]);
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
  });

  it("approves all at once what is not risky", async () => {
    server.perms = view({ unapproved: [make, just] });
    await panel();
    await click(button("Approve all"));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(make:*)", "Bash(just:*)"]);
    cleanup();
    clearPermissions();
    server.perms = view({ unapproved: [make, just, found("Bash(rm:*)", "risky")] });
    await panel();
    h.files.AllowClaude.mockClear();
    await click(button("Approve all"));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(make:*)", "Bash(just:*)"]);
  });

  it("offers only Refuse for one that is never allowed", async () => {
    server.perms = view({ unapproved: [found("Bash(*)", "risky", { approvable: false })] });
    await panel();
    expect(within(list()).queryByRole("button", { name: /^Approve/ })).toBeNull();
    expect(within(list()).getByRole("button", { name: /^Refuse/ })).toBeTruthy();
  });

  it("shows the new list instead of approving one that changed", async () => {
    server.perms = view({ unapproved: [make] });
    await panel();
    server.perms = view({ unapproved: [just] });
    await click(button("Approve: use make"));
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
    expect(within(list()).getByText("use just")).toBeTruthy();
    expect(within(list()).getByText("This changed. Check it and allow again.")).toBeTruthy();
  });

  it("says why when it cannot be removed, and keeps the list", async () => {
    h.files.RemoveClaudeRules.mockRejectedValue(new Error("update orch on the server"));
    server.perms = view({ unapproved: [make] });
    await panel();
    await click(button("Refuse: use make"));
    expect(within(list()).getByRole("alert").textContent).toContain("update orch on the server");
    expect(within(list()).getByText("use make")).toBeTruthy();
  });

  it("is shown before a run, which starts without them", async () => {
    server.perms = view({ unapproved: [make] });
    await panel();
    const dialog = screen.getByRole("dialog", { name: "Before the agents start" });
    expect(screen.getAllByRole("region", { name: /^This project already comes with/ })).toHaveLength(1);
    expect(dialog.contains(list())).toBe(true);
    expect(within(dialog).queryByRole("button", { name: "Allow and start" })).toBeNull();
    await click(within(dialog).getByRole("button", { name: "Start without allowing" }));
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
    expect(h.files.AllowClaude).not.toHaveBeenCalled();
  });
});

describe("the card before a run, once answered", () => {
  const cat = rule("Bash(cat:*)", "read");
  const web = rule("WebSearch", "web", "decide");
  const card = () => screen.queryByRole("dialog", { name: "Before the agents start" });
  const names = () => (within(card()!).getAllByRole("checkbox") as HTMLInputElement[]).map((b) => b.name);

  async function start() {
    cleanup();
    clearPermissions();
    h.projects.StartRun.mockClear();
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start" }));
  }
  const skipFirst = async (perms: object) => {
    server.perms = view(perms);
    await start();
    await click(within(card()!).getByRole("button", { name: "Start without allowing" }));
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
    expect(names()).toEqual(["web"]);
  });

  it("shows a changed rule, and only that", async () => {
    await skipFirst({ groups: groupsOf([cat, web]) });
    server.perms = view({ groups: groupsOf([rule("Bash(cat -n:*)", "read"), web]) });
    await start();
    expect(names()).toEqual(["read"]);
    expect(within(card()!).queryByText("WebSearch")).toBeNull();
    expect(within(card()!).getByText("Bash(cat -n:*)")).toBeTruthy();
  });

  it("shows a found rule that was not shown before, and only that", async () => {
    const found = (r: string) => ({ rule: r, action: "x", risk: "decide", group: "other", source: "project", approvable: true });
    await skipFirst({ unapproved: [found("Bash(make:*)")] });
    await start();
    started();
    server.perms = view({ unapproved: [found("Bash(make:*)"), found("Bash(just:*)")] });
    await start();
    expect(within(card()!).getByRole("button", { name: "Approve: use just" })).toBeTruthy();
    expect(within(card()!).queryByRole("button", { name: "Approve: use make" })).toBeNull();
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
    await click(within(dialog).getByRole("button", { name: "Allow" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(cat:*)"]);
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
  const item = (id: string, more: object) => ({ id, kind: "rule", action: "x", risk: "decide", group: "other", source: "project", approvable: true, ...more });
  const make = item("u1", { rule: "Bash(make:*)" });
  const dirs = item("u2", { kind: "setting", key: "permissions.additionalDirectories", value: '["/data"]' });
  const mode = item("u3", { kind: "setting", key: "permissions.defaultMode", value: '"acceptEdits"' });
  const read = item("u4", { kind: "setting", key: "env", value: '{"A":"1"}', action: "set variables", approvable: false, reason: "claude_reads_it" });
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });

  async function start(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start" }));
  }

  it("says how many, in words with their value, and approves by id", async () => {
    await start({ unapproved: [make, dirs, mode] });
    expect(within(card()).getByText("This project already comes with 3 permissions.")).toBeTruthy();
    expect(within(card()).getByText("orch uses them only if you approve them.")).toBeTruthy();
    expect(within(card()).getByText("Read and write in /data")).toBeTruthy();
    expect(within(card()).getByText("Accept edits without asking")).toBeTruthy();
    expect(within(card()).queryByRole("checkbox")).toBeNull();
    expect(within(card()).queryByRole("button", { name: "Approve all" })).toBeNull();
    expect(within(card()).getByText("What you leave out stays forbidden to the agents.")).toBeTruthy();
    await click(within(card()).getByRole("button", { name: "Approve: Read and write in /data" }));
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["u2"]);
  });

  it("refuses by id", async () => {
    await start({ unapproved: [mode] });
    await click(within(card()).getByRole("button", { name: "Refuse: Accept edits without asking" }));
    expect(h.files.RemoveClaudeRules).toHaveBeenCalledWith(root, ["u3"]);
  });

  it("shows apart, without buttons, what orch cannot stop", async () => {
    await start({ unapproved: [read] });
    const block = within(card()).getByRole("region", { name: "Claude reads these from the project's own files" });
    expect(within(block).queryByRole("button", { name: /Approve|Refuse/ })).toBeNull();
    expect(within(block).getByText('set variables: {"A":"1"}')).toBeTruthy();
    expect(within(card()).queryByText(/This project already comes with/)).toBeNull();
    await click(within(card()).getByRole("button", { name: "Start" }));
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("cuts a long value, with a way to see it whole, and writes out hidden characters", async () => {
    const long = `/data/${"a".repeat(200)}\u202egpj`;
    await start({ unapproved: [item("u5", { kind: "setting", key: "permissions.additionalDirectories", value: JSON.stringify([long]) })] });
    expect(card().textContent).not.toContain("\u202e");
    const more = within(card()).getByRole("button", { name: "Show all" });
    expect(more.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(more);
    expect(card().textContent).toContain(`${"a".repeat(200)}\\u202egpj`);
    expect(within(card()).getByRole("button", { name: "Show less" })).toBeTruthy();
  });

  it("asks again when a value changed", async () => {
    await start({ unapproved: [dirs] });
    await click(within(card()).getByRole("button", { name: "Start without allowing" }));
    cleanup();
    clearPermissions();
    await start({ unapproved: [{ ...dirs, value: '["/etc"]' }] });
    expect(within(card()).getByText("Read and write in /etc")).toBeTruthy();
  });
});

describe("what the person leaves out", () => {
  const item = (id: string, more: object = {}) => ({ id, kind: "rule", rule: `Bash(${id}:*)`, action: "x", risk: "decide", group: "other", source: "project", approvable: true, ...more });
  const cat = { ...rule("Bash(cat:*)", "read"), id: "g1" };
  const web = { ...rule("WebSearch", "web", "decide"), id: "g2" };
  const card = () => screen.getByRole("dialog", { name: "Before the agents start" });
  const press = (name: string) => click(within(card()).getByRole("button", { name }));

  async function start(perms: object) {
    server.perms = view(perms);
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start" }));
  }
  const all = { groups: groupsOf([cat, web]), unapproved: [item("u1"), item("u2", { approvable: false, reason: "claude_reads_it" })] };

  it("records everything shown on Start without allowing", async () => {
    await start(all);
    await press("Start without allowing");
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["g1", "g2", "u1"]);
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("records what was not approved on Allow and start", async () => {
    await start(all);
    await press("Allow and start");
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["g1"]);
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["g2", "u1"]);
  });

  it("never records as left out what was just approved, even if the list cannot be read again", async () => {
    await start({ unapproved: [item("u1"), item("u3")] });
    h.files.AllowClaude.mockImplementationOnce(async (_root: string, ids: string[]) => {
      server.hang = false;
      server.perms = null;
      return ids;
    });
    server.perms = view({ unapproved: [item("u1"), item("u3")] });
    await press("Approve: use u1");
    await press("Start without allowing");
    expect(h.files.LeaveClaudeRules).toHaveBeenCalledWith(root, ["u3"]);
  });

  it("records nothing on Cancel", async () => {
    await start(all);
    await press("Cancel");
    expect(h.files.LeaveClaudeRules).not.toHaveBeenCalled();
  });

  it("starts the run and says so when it cannot be recorded, and asks again", async () => {
    h.files.LeaveClaudeRules.mockRejectedValue(new Error("read-only"));
    await start(all);
    await press("Start without allowing");
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
    expect(toasts.snapshot().visible.map((x) => x.text).join()).toContain("What was left out could not be recorded: read-only");
    expect(localStorage.getItem(`orch.perms.answered:${root}`) ?? "").not.toContain("u1");
  });

  it.each([
    ["skips_permissions", "Never allowed: it turns off Claude's permission checks."],
    ["names_no_program", "Never allowed: it names no program, so it would allow any."],
    ["hidden_characters", "Never allowed: its text hides characters."],
  ])("says in plain words why %s cannot be approved", async (reason, words) => {
    await start({ unapproved: [item("u1", { approvable: false, reason })] });
    expect(within(card()).getByText(words)).toBeTruthy();
    expect(within(card()).queryByRole("button", { name: /^Approve/ })).toBeNull();
  });

  it("says when leaving one does not forbid it", async () => {
    await start({ unapproved: [item("u1", { unblockable: true }), item("u3")] });
    expect(within(card()).getAllByText("Claude reads this by itself: leaving it out does not forbid it.")).toHaveLength(1);
  });
});

describe("the approved list", () => {
  const ok = { id: "a1", kind: "rule", rule: "Bash(make:*)", action: "x", risk: "decide", group: "other", at, via: "desktop" };
  const dirs = { id: "a2", kind: "setting", key: "permissions.additionalDirectories", value: '["/data"]', action: "x", risk: "risky", group: "outside", at, via: "cli" };
  const revoke = () => {
    h.files.RemoveClaudeRules.mockImplementation(async (_root: string, ids: string[]) => {
      server.perms = view();
      return ids;
    });
  };
  const list = () => screen.getByRole("region", { name: "Approved permissions" });
  const check = async () => {
    expect(within(list()).getByText("use make")).toBeTruthy();
    expect(within(list()).getByText("Read and write in /data")).toBeTruthy();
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
    ["es", "Actualizá orch en el servidor", /^Permitir y/],
    ["pt", "Atualize o orch no servidor", /^Permitir e/],
  ] as const)("says in %s to update it, and leaves the notice to click again", async (lang, words, button) => {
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
    await click(within(card).getByRole("button", { name: button }));
    expect(server.posts).toHaveLength(1);
  });
});

describe("a settings file under git", () => {
  const line = "The settings file is in git: what you allow here goes to whoever clones the project.";
  it.each([[true, 1], [false, 0], [undefined, 0]])("settings_tracked %s shows %s line in the card", async (tracked, n) => {
    server.perms = view({ groups: groupsOf([rule("Bash(cat:*)", "read")]), settings_tracked: tracked });
    render(<Tasks workspace={{ root, name: "app", project: project([task({ status: "todo", permission_denials: undefined })]) }} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />);
    await settle();
    await click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start" }));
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
    expect(within(card).getByText("use make")).toBeTruthy();
    expect(within(card).getByText("This changed. Check it and allow again.")).toBeTruthy();
    expect(within(card).queryByText(/not queued yet/)).toBeNull();
    expect(server.posts).toHaveLength(1);
  });
});
