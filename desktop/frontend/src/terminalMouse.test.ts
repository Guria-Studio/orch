// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { installTerminalMouse } from "./terminalMouse";

// What reaches xterm.js (its listeners are on the element and, once a press is
// its, on the document) for what the person does. Whether xterm then selects
// is proven in the app itself, not here.
let off = () => {};
afterEach(() => {
  off();
  document.body.innerHTML = "";
});

function setup(mode: string, selected = false) {
  const box = document.createElement("div");
  const screen = document.createElement("div");
  box.append(screen);
  document.body.append(box);
  const seen: string[] = [];
  const log = (e: Event) => {
    const m = e as MouseEvent;
    seen.push(`${m.type}${m.altKey ? " alt" : ""}@${m.clientX}${m.detail > 1 ? ` x${m.detail}` : ""}`);
  };
  for (const type of ["mousedown", "mousemove", "mouseup"]) screen.addEventListener(type, log);
  const term = { modes: { mouseTrackingMode: mode }, hasSelection: () => selected, focus: () => {} };
  off = installTerminalMouse(box, term, true);
  const fire = (type: string, x: number, init: MouseEventInit = {}) =>
    screen.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, button: 0, buttons: type === "mouseup" ? 0 : 1, detail: 1, ...init }));
  return { seen, fire };
}

describe("a program that has the mouse", () => {
  it("leaves a drag to the selection: the press is replayed as a forced one", () => {
    const { seen, fire } = setup("drag");
    fire("mousedown", 10);
    fire("mousemove", 12);
    expect(seen).toEqual([]);
    fire("mousemove", 40);
    fire("mouseup", 40);
    expect(seen).toEqual(["mousedown alt@10", "mousemove@40", "mouseup@40"]);
  });
  it("gets a click whole, press and release, on release", () => {
    const { seen, fire } = setup("vt200");
    fire("mousedown", 10);
    expect(seen).toEqual([]);
    fire("mouseup", 11);
    expect(seen).toEqual(["mousedown@10", "mouseup@11"]);
  });
  it("gets a drag with ⌥, without the ⌥", () => {
    const { seen, fire } = setup("drag");
    fire("mousedown", 10, { altKey: true });
    fire("mousemove", 40, { altKey: true });
    fire("mouseup", 40, { altKey: true });
    expect(seen).toEqual(["mousedown@10", "mousemove@40", "mouseup@40"]);
  });
  it("does not get a double click, which selects the word", () => {
    const { seen, fire } = setup("any");
    fire("mousedown", 10, { detail: 2 });
    fire("mouseup", 10, { detail: 2 });
    expect(seen).toEqual(["mousedown alt@10 x2", "mouseup@10 x2"]);
  });
  it("hears no pointer moves while something is selected", () => {
    const { seen, fire } = setup("any", true);
    fire("mousemove", 30, { buttons: 0 });
    expect(seen).toEqual([]);
  });
  it("drops a press whose release never came: the next move drags nothing", () => {
    const { seen, fire } = setup("drag");
    fire("mousedown", 10);
    fire("mousemove", 60, { buttons: 0 });
    fire("mousemove", 90, { buttons: 0 });
    fire("mouseup", 90);
    expect(seen).toEqual(["mousemove@60", "mousemove@90", "mouseup@90"]);
  });
  it("gets the release of an ⌥ press whose own never came", () => {
    const { seen, fire } = setup("drag");
    fire("mousedown", 10, { altKey: true });
    fire("mousemove", 60, { buttons: 0 });
    expect(seen).toEqual(["mousedown@10", "mouseup@60", "mousemove@60"]);
  });
  it("keeps the other buttons", () => {
    const { seen, fire } = setup("drag");
    fire("mousedown", 10, { button: 2 });
    expect(seen).toEqual(["mousedown@10"]);
  });
});

it("with no program on the mouse, nothing is touched", () => {
  const { seen, fire } = setup("none");
  fire("mousedown", 10);
  fire("mousemove", 40);
  fire("mouseup", 40);
  expect(seen).toEqual(["mousedown@10", "mousemove@40", "mouseup@40"]);
});
