// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  send: vi.fn(),
  dismiss: vi.fn(),
  setAutoSend: vi.fn(),
  handlers: new Map<string, (e: { data: unknown }) => void>(),
}));
vi.mock("@wailsio/runtime", () => ({
  Events: {
    On: (name: string, fn: (e: { data: unknown }) => void) => {
      h.handlers.set(name, fn);
      return () => h.handlers.delete(name);
    },
  },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Findings: { Send: h.send, Dismiss: h.dismiss, SetAutoSend: h.setAutoSend },
}));

import { createFindingsStore } from "../findings";
import { toasts } from "../toasts";
import { FindingsDialog } from "./FindingsDialog";

const notice = (id: number, over: Record<string, unknown> = {}) => ({
  key: `\u0000app\u0000${id}`,
  projectId: "app",
  projectName: "My app",
  id,
  title: `explain lists backlog as ready #${id}`,
  body: `## Summary\nexplain lists backlog as ready #${id}\n\n_Reported through orch_report_finding_`,
  queuedAt: "2026-12-22T10:00:00Z",
  repo: "Guria-Studio/orch",
  ...over,
});

const emit = (data: unknown) => act(() => h.handlers.get("findings")?.({ data }));

beforeEach(() => {
  h.send.mockImplementation(async (_s: string, _p: string, id: number) => `https://github.com/Guria-Studio/orch/issues/${id}`);
  h.dismiss.mockResolvedValue(undefined);
  h.setAutoSend.mockResolvedValue(undefined);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

describe("FindingsDialog", () => {
  it("shows nothing until an agent's report is waiting", () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("shows the issue exactly as it would be filed, where, and that it is public, with Later focused", () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3)] });
    const dialog = screen.getByRole("dialog");
    expect(dialog.textContent).toContain("explain lists backlog as ready #3");
    expect(screen.getByText(/_Reported through orch_report_finding_/).textContent).toBe(notice(3).body);
    expect(dialog.textContent).toContain("My app");
    expect(dialog.textContent).toContain("Guria-Studio/orch");
    expect(dialog.textContent).toMatch(/public/i);
    expect(document.activeElement?.textContent).toBe("Later");
    const auto = screen.getByRole("checkbox", { name: "Send the next ones automatically" }) as HTMLInputElement;
    expect(auto.checked).toBe(false);
  });

  it("names the server a server's report comes from", () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3, { serverId: "s1", server: "Dev box" })] });
    expect(screen.getByRole("dialog").textContent).toContain("Dev box");
  });

  it("sends with Send, says where it was filed, and shows the next one", async () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3), notice(4)] });
    expect(screen.getByRole("dialog").textContent).toContain("1 of 2");
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await vi.waitFor(() => expect(screen.getByRole("dialog").textContent).toContain("#4"));
    expect(h.send).toHaveBeenCalledWith("", "app", 3);
    expect(h.setAutoSend).not.toHaveBeenCalled();
    expect(toasts.snapshot().visible.some((t) => t.kind === "success" && t.text.includes("https://github.com/Guria-Studio/orch/issues/3"))).toBe(true);
  });

  it("dismisses with Dismiss, sending nothing", async () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3)] });
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    await vi.waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(h.dismiss).toHaveBeenCalledWith("", "app", 3);
    expect(h.send).not.toHaveBeenCalled();
  });

  it("leaves the report queued on Later or Escape: nothing is sent or dismissed", () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3), notice(4)] });
    fireEvent.click(screen.getByRole("button", { name: "Later" }));
    expect(screen.getByRole("dialog").textContent).toContain("#4");
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(h.send).not.toHaveBeenCalled();
    expect(h.dismiss).not.toHaveBeenCalled();
  });

  it("keeps the report up and says why when sending fails", async () => {
    h.send.mockRejectedValue(Object.assign(new Error("Could not send"), { cause: { code: "findings.send_failed", params: { project: "app", reason: "vcs: gh not found in PATH" } } }));
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3)] });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.some((t) => t.kind === "error" && t.text.includes("gh not found"))).toBe(true));
    expect(screen.getByRole("dialog").textContent).toContain("#3");
  });

  it("checked and sent, turns automatic sending on and sends the rest waiting without asking", async () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3), notice(4)] });
    fireEvent.click(screen.getByRole("checkbox", { name: "Send the next ones automatically" }));
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await vi.waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(h.setAutoSend).toHaveBeenCalledWith(true);
    expect(h.send.mock.calls).toEqual([
      ["", "app", 3],
      ["", "app", 4],
    ]);
  });

  it("checked and sent, keeps a report something was redacted from up to be read", async () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3), notice(4, { body: "deploy --token [redacted] fails" }), notice(5)] });
    fireEvent.click(screen.getByRole("checkbox", { name: "Send the next ones automatically" }));
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await vi.waitFor(() => expect(h.send).toHaveBeenCalledTimes(2));
    expect(h.send.mock.calls.map((c) => c[2])).toEqual([3, 5]);
    expect(screen.getByText("deploy --token [redacted] fails")).toBeTruthy();
  });

  it("checked then dismissed saves nothing", async () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3)] });
    fireEvent.click(screen.getByRole("checkbox", { name: "Send the next ones automatically" }));
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    await vi.waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(h.setAutoSend).not.toHaveBeenCalled();
  });

  it("shows no dialog for a report the app sent by itself, only a toast with the issue", () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ sent: [{ finding: notice(3), url: "https://github.com/Guria-Studio/orch/issues/3" }] });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(toasts.snapshot().visible.some((t) => t.kind === "success" && t.text.includes("https://github.com/Guria-Studio/orch/issues/3"))).toBe(true);
  });

  it("says when an automatic send failed, and asks about that report", () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({
      ask: [notice(3)],
      failed: { finding: notice(3), error: "Could not send", code: "findings.send_failed", params: { project: "app", reason: "vcs: gh not authenticated" } },
    });
    expect(toasts.snapshot().visible.some((t) => t.kind === "error" && t.text.includes("gh not authenticated"))).toBe(true);
    expect(screen.getByRole("dialog").textContent).toContain("#3");
  });

  it("does not queue the same report twice", () => {
    render(<FindingsDialog store={createFindingsStore()} />);
    emit({ ask: [notice(3)] });
    emit({ ask: [notice(3)] });
    expect(screen.getByRole("dialog").textContent).not.toContain("1 of 2");
  });
});
