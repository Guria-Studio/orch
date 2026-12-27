// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Conversation } from "../chat";

// Text typed and not sent stays with its conversation: the pane reuses the
// thread when another one is shown.
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  ChatService: {},
  Files: { List: vi.fn().mockResolvedValue([]), Machine: vi.fn().mockResolvedValue(""), Checkout: vi.fn().mockResolvedValue(null) },
}));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} }, Create: { Events: {} }, Call: { ByName: vi.fn() } }));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn(), attach: vi.fn(), detach: vi.fn() }));

import { Thread } from "./Thread";

afterEach(cleanup);

const conv = (id: string): Conversation => ({ id, projectId: "p", root: "/r", agent: "Claude", version: "1", options: [], title: id, items: [], busy: false, capabilities: { image: true, audio: false, embeddedContext: false, loadSession: false } });
const thread = (id: string) => <Thread conversation={conv(id)} onSend={async () => {}} onCancel={() => {}} onOpenFile={() => {}} />;
const box = () => screen.getByRole("textbox") as HTMLTextAreaElement;
const type = (value: string) => fireEvent.change(box(), { target: { value, selectionStart: value.length, selectionEnd: value.length } });

describe("unsent text", () => {
  it("is not shown in another conversation, and is there on coming back, even after the thread was closed", async () => {
    const view = render(thread("a"));
    type("for a");
    fireEvent.paste(box(), { clipboardData: { items: [{ kind: "file", type: "image/png", getAsFile: () => new File(["x"], "shot.png", { type: "image/png" }) }], types: [] } });
    await screen.findByAltText("shot.png");
    view.rerender(thread("b"));
    expect(box().value).toBe("");
    expect(screen.queryByAltText("shot.png")).toBeNull();
    type("for b");
    view.rerender(thread("a"));
    expect(box().value).toBe("for a");
    expect(screen.getByAltText("shot.png")).toBeTruthy();
    view.unmount(); // another kind of tab took the pane
    render(thread("b"));
    expect(box().value).toBe("for b");
  });
});
