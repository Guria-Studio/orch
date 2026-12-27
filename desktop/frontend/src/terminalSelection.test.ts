// @vitest-environment jsdom
import { Terminal } from "@xterm/xterm";
import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { keepSelection } from "./terminalSelection";

// Against the real xterm.js: what it does with a selection when the program
// sends the mouse mode again, or writes over what was selected.
beforeAll(() => {
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
  HTMLCanvasElement.prototype.getContext = (() => null) as never;
});
let t: Terminal;
afterEach(() => t.dispose());

const write = (data: string) => new Promise<void>((done) => t.write(data, () => setTimeout(done)));

async function setup() {
  t = new Terminal({ cols: 40, rows: 5, allowProposedApi: true });
  const box = document.body.appendChild(document.createElement("div"));
  t.open(box);
  const keep = keepSelection(t);
  await write("\x1b[?1000h\x1b[?1006hALPHA-BRAVO\r\nsecond\r\n");
  t.select(0, 0, 11);
  await write("");
  return keep;
}

it("keeps the selection when the program sends the mouse mode again", async () => {
  await setup();
  await write("\x1b[?1000h\x1b[?1002h\x1b[?1003h\x1b[?1006h");
  expect(t.getSelection()).toBe("ALPHA-BRAVO");
});

it("keeps it through other output, and the same text written again", async () => {
  await setup();
  await write("more\r\n\x1b7\x1b[1;1HALPHA-BRAVO\x1b8");
  expect(t.getSelection()).toBe("ALPHA-BRAVO");
});

it("drops it when what was selected is written over: never other text", async () => {
  await setup();
  await write("\x1b7\x1b[1;1HZULU-YANKEE\x1b8");
  expect(t.hasSelection()).toBe(false);
});

// A drag fires xterm's selection event only when its range is not the last
// one's: the same words dragged twice are told by the button's release alone.
it("holds a selection to its text from the release, event or not", async () => {
  const keep = await setup();
  keep.forget(); // the press
  window.dispatchEvent(new MouseEvent("mouseup", { button: 0 }));
  await write("\x1b7\x1b[1;1HZULU-YANKEE\x1b8");
  expect(t.hasSelection()).toBe(false);
});

it("keeps a select-all as output arrives", async () => {
  const keep = await setup();
  keep.all();
  await write("more\r\n");
  expect(t.getSelection()).toContain("more");
});
