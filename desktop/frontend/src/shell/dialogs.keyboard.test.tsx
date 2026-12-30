// @vitest-environment jsdom
// Every dialog keeps the keyboard: Tab goes round inside it, Escape is its safe
// answer from wherever the focus is, closing gives the focus back, and of two
// only the top one answers.
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  files: { ClaudeAllowProposal: vi.fn(), AllowClaude: vi.fn() },
  servers: { Browse: vi.fn(), AddFolder: vi.fn(), AnswerUpgrade: vi.fn() },
  findings: { Send: vi.fn(), Dismiss: vi.fn(), SetAutoSend: vi.fn() },
  projects: { InitOrch: vi.fn(), RecipeModels: vi.fn() },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: h.files, Servers: h.servers, Findings: h.findings, Tunnels: { List: () => Promise.resolve([]) },
  Projects: h.projects,
  ChatService: { ConnectedAgents: () => Promise.resolve([]) },
  Browser: { Listening: () => Promise.resolve([]) },
  Git: {},
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() }, Clipboard: {} }));

import { setLanguage } from "../i18n";
import { AgentTrustPrompt } from "./AgentTrustPrompt";
import { RepoDialog } from "./AddProject";
import { AllowClaudeDialog } from "./AllowClaudeDialog";
import { ConfirmDiscard } from "./Files";
import { InitOrchDialog } from "./InitOrch";
import { PortsButton } from "./ProjectPanels";
import { Artifacts } from "./TaskEvidence";
import { FindingsDialog } from "./FindingsDialog";
import { RemoteFolderPicker } from "./RemoteFolderPicker";
import { RunTrustPrompt } from "./RunTrustPrompt";
import { ServerDialog } from "./ServerDialog";
import { ShareDialog } from "./Shares";
import { UpgradeConfirm } from "./UpgradeConfirm";
import { useModal } from "./useModal";

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  document.body.replaceChildren();
  setLanguage("en");
});

const settle = () => act(async () => new Promise((r) => setTimeout(r, 0)));
const press = (key: string, more: object = {}) => fireEvent.keyDown(document.activeElement ?? document.body, { key, ...more });
const opener = () => {
  const b = document.body.appendChild(document.createElement("button"));
  b.focus();
  return b;
};
const modal = () => document.querySelector('[aria-modal="true"]') as HTMLElement;
const stops = () => [...modal().querySelectorAll<HTMLElement>("button:not(:disabled), input:not(:disabled), [tabindex='0']")];

// The dialog is closed by what `close` is given; what Escape and Tab do is the
// same for all of them.
async function keepsTheKeyboard(draw: () => ReturnType<typeof render>, answered: () => void) {
  const from = opener();
  const view = draw();
  await settle();
  expect(modal().contains(document.activeElement)).toBe(true);

  stops().pop()!.focus();
  press("Tab");
  expect(modal().contains(document.activeElement)).toBe(true);
  stops()[0].focus();
  press("Tab", { shiftKey: true });
  expect(modal().contains(document.activeElement)).toBe(true);

  (document.activeElement as HTMLElement).blur(); // a click on its text, a button gone disabled
  press("Escape");
  answered();

  view.unmount();
  expect(document.activeElement).toBe(from);
}

const server = { id: "s1", name: "demo", target: "demo" };

describe("dialogs and the keyboard", () => {
  it("Allow…", async () => {
    h.files.ClaudeAllowProposal.mockResolvedValue(["Bash(demo:*)"]);
    const close = vi.fn();
    await keepsTheKeyboard(
      () => render(<AllowClaudeDialog root="/demo" taskId="T1" calls={["demo"]} onClose={close} />),
      () => {
        expect(close).toHaveBeenCalledTimes(1);
        expect(h.files.AllowClaude).not.toHaveBeenCalled();
      },
    );
  });

  it("the folder's agent", async () => {
    const answer = vi.fn();
    const q = { folder: "/demo", agent: "demo", command: "demo --acp", files: [], shadows: "" };
    const store = { subscribe: () => () => {}, snapshot: () => q, mounted: () => () => {}, answer };
    await keepsTheKeyboard(
      () => render(<AgentTrustPrompt store={store as never} />),
      () => expect(answer.mock.calls).toEqual([[false]]),
    );
  });

  it("the project's commands", async () => {
    const answer = vi.fn();
    await keepsTheKeyboard(
      () => render(<RunTrustPrompt question={{ folder: "/demo", commands: [] } as never} where="here" onAnswer={answer} />),
      () => expect(answer.mock.calls).toEqual([[false]]),
    );
  });

  it("a report about orch", async () => {
    const drop = vi.fn();
    const queue = [{ key: "k", id: "f1", projectId: "p", projectName: "demo", title: "t", body: "b", repo: "example/demo" }];
    const store = { subscribe: () => () => {}, snapshot: () => queue, drop };
    await keepsTheKeyboard(
      () => render(<FindingsDialog store={store as never} />),
      () => {
        expect(drop.mock.calls).toEqual([["k"]]);
        expect(h.findings.Send).not.toHaveBeenCalled();
        expect(h.findings.Dismiss).not.toHaveBeenCalled();
      },
    );
  });

  it("adding a server, and Escape waits while it is being added", async () => {
    const close = vi.fn();
    await keepsTheKeyboard(
      () => render(<ServerDialog onAdd={() => new Promise(() => {})} onClose={close} />),
      () => expect(close).toHaveBeenCalledTimes(1),
    );
    cleanup();
    close.mockClear();
    render(<ServerDialog onAdd={() => new Promise(() => {})} onClose={close} />);
    fireEvent.change(screen.getAllByRole("textbox")[0], { target: { value: "demo" } });
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    press("Escape");
    expect(close).not.toHaveBeenCalled();
  });

  it("a server's folder picker", async () => {
    h.servers.Browse.mockResolvedValue({ path: "/home/demo", dirs: ["app"] });
    const close = vi.fn();
    await keepsTheKeyboard(
      () => render(<RemoteFolderPicker server={server} onClose={close} />),
      () => expect(close).toHaveBeenCalledTimes(1),
    );
  });

  it("sharing a port, and Escape waits while the address is made", async () => {
    const close = vi.fn();
    const cap = { available: false, reason: "binary_missing", guides: [] };
    await keepsTheKeyboard(
      () => render(<ShareDialog state={{ kind: "install", cap } as never} shares={[]} onClose={close} onChanged={() => {}} onStop={() => {}} />),
      () => expect(close).toHaveBeenCalledTimes(1),
    );
  });

  it("cloning a repository", async () => {
    const close = vi.fn();
    await keepsTheKeyboard(
      () => render(<RepoDialog mode="clone" target="" servers={[]} onClose={close} onDone={() => {}} />),
      () => expect(close).toHaveBeenCalledTimes(1),
    );
  });

  it("setting orch up, and Escape waits while it writes", async () => {
    h.projects.RecipeModels.mockResolvedValue({ opencode: [], pi: [], errors: [] });
    h.projects.InitOrch.mockReturnValue(new Promise(() => {}));
    const close = vi.fn();
    const workspace = { root: "/demo", name: "demo", project: null } as never;
    await keepsTheKeyboard(
      () => render(<InitOrchDialog workspace={workspace} onClose={close} onDone={() => {}} />),
      () => expect(close).toHaveBeenCalledTimes(1),
    );
    cleanup();
    close.mockClear();
    render(<InitOrchDialog workspace={workspace} onClose={close} onDone={() => {}} />);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Initialize orch" }));
    press("Escape");
    expect(close).not.toHaveBeenCalled();
  });

  it("discarding an editor's changes", async () => {
    const cancel = vi.fn();
    const confirm = vi.fn();
    await keepsTheKeyboard(
      () => render(<ConfirmDiscard name="a.txt" onConfirm={confirm} onCancel={cancel} />),
      () => {
        expect(cancel).toHaveBeenCalledTimes(1);
        expect(confirm).not.toHaveBeenCalled();
      },
    );
  });

  it("a screenshot of the evidence", async () => {
    render(<Artifacts project={{ project_id: "p", root: "/demo" } as never} run={{ run_id: "r", task_id: "T1", attempt: 1 }} items={[{ kind: "image", name: "s.png", path: "s.png" } as never]} title="demo" />);
    const from = screen.getAllByRole("button")[0];
    from.focus();
    fireEvent.click(from);
    expect(modal().contains(document.activeElement)).toBe(true);
    press("Tab");
    expect(modal().contains(document.activeElement)).toBe(true);
    press("Escape");
    expect(document.querySelector('[aria-modal="true"]')).toBeNull();
    expect(document.activeElement).toBe(from);
  });

  it("the folder's ports", async () => {
    render(<PortsButton root="/demo" onOpenURL={() => {}} />);
    await settle();
    const from = screen.getByRole("button", { expanded: undefined });
    from.focus();
    fireEvent.click(from);
    expect(modal().contains(document.activeElement)).toBe(true);
    press("Tab");
    expect(modal().contains(document.activeElement)).toBe(true);
    (document.activeElement as HTMLElement).blur();
    press("Escape");
    expect(document.querySelector('[aria-modal="true"]')).toBeNull();
    expect(document.activeElement).toBe(from);
  });

  it("an update's question is not modal: Escape in it is Later, and elsewhere is not", () => {
    h.servers.AnswerUpgrade.mockReturnValue(new Promise(() => {}));
    const from = opener();
    render(<UpgradeConfirm server={{ ...server, upgrade: { from: "1", to: "2", sessions: [] } } as never} />);
    from.focus();
    press("Escape");
    expect(h.servers.AnswerUpgrade).not.toHaveBeenCalled();
    screen.getByRole("button", { name: /update|end/i }).focus();
    press("Escape");
    expect(h.servers.AnswerUpgrade.mock.calls).toEqual([["s1", false]]);
  });
});

function Box({ name, escape }: { name: string; escape: () => void }) {
  const { box, first } = useModal(escape);
  return (
    <div ref={box} role="dialog" aria-modal="true" aria-label={name}>
      <button ref={first}>{`${name} first`}</button>
      <textarea aria-label={`${name} text`} />
    </div>
  );
}

describe("two dialogs, one over the other", () => {
  it("only the top one answers, and closing it goes back into the one below", () => {
    const below = vi.fn();
    const above = vi.fn();
    const view = render(<Box name="below" escape={below} />);
    view.rerender(
      <>
        <Box name="below" escape={below} />
        <Box name="above" escape={above} />
      </>,
    );
    expect(document.activeElement?.textContent).toBe("above first");
    press("Escape");
    expect(above).toHaveBeenCalledTimes(1);
    expect(below).not.toHaveBeenCalled();
    view.rerender(<Box name="below" escape={below} />);
    expect(document.activeElement?.textContent).toBe("below first");
    press("Escape");
    expect(below).toHaveBeenCalledTimes(1);
  });

  it("leaves a dialog drawn over it, with its own keys, to answer", () => {
    const below = vi.fn();
    render(<Box name="below" escape={below} />);
    const other = document.body.appendChild(document.createElement("div"));
    other.setAttribute("aria-modal", "true");
    const button = other.appendChild(document.createElement("button"));
    button.focus();
    press("Escape");
    expect(below).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(button);
  });

  it("leaves Escape of an input method's composition alone", () => {
    const escape = vi.fn();
    render(<Box name="one" escape={escape} />);
    press("Escape", { isComposing: true });
    expect(escape).not.toHaveBeenCalled();
  });
});
