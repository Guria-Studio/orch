import { beforeEach, expect, it, vi } from "vitest";

const toast = vi.hoisted(() => vi.fn());
vi.mock("./toasts", () => ({ toast }));

import { StartupInput } from "./terminalTyped";

let input: StartupInput;
let sent: string[];
let ready: boolean;
const open = () => input.open((d) => sent.push(d), () => ready);
const type = (keys: string) => [...keys].forEach((k) => input.key(k));
const said = () => toast.mock.calls.length;

beforeEach(() => {
  toast.mockReset();
  input = new StartupInput();
  sent = [];
  ready = false;
});

it("keeps keys and one line until the shell opens, then writes as they come", () => {
  type("ls");
  expect(input.text(" -la\n")).toBe(true); // its line's end is not an Enter
  open();
  type("\r");
  expect(sent.join("")).toBe("ls -la\r");
  expect(said()).toBe(0);
});

it.each(["a\nb", "a\r\nb", "a\rb"])("refuses several lines (%j) while the shell starts, open or not", (lines) => {
  expect(input.text(lines)).toBe(true);
  open();
  expect(input.text(lines)).toBe(true);
  expect(sent).toEqual([]);
  expect(said()).toBe(2); // once each time
  expect(toast.mock.calls[0]).toEqual(["warning", expect.stringMatching(/until the shell is ready.*typed meanwhile was dropped/)]);
});

it("leaves every paste to xterm once the shell is ready", () => {
  open();
  ready = true;
  expect(input.text("a\nb")).toBe(false);
  expect(said()).toBe(0);
});

it("clears the line the paste was made in, already sent", () => {
  open();
  type("rm ");
  input.text("a\nb");
  type("\r");
  ready = true;
  type("ls\r");
  expect(sent.join("")).toBe("rm \x15ls\r");
});

it("clears nothing when no line was begun", () => {
  open();
  type("ls\r");
  input.text("a\nb");
  expect(sent.join("")).toBe("ls\r");
});

it("drops a command begun before the shell was ready to its Enter, and says so", () => {
  input.text("a\nb");
  type("r");
  open();
  type("m");
  ready = true;
  type(" x\r");
  expect(sent).toEqual([]);
  expect(said()).toBe(2);
  type("ls\r");
  expect(sent.join("")).toBe("ls\r");
});

it("drops whole commands typed before the shell was ready", () => {
  input.text("cd tmp\nls");
  type("\rrm *\r");
  open();
  type("rm *\r");
  ready = true;
  type("ls\r");
  expect(sent.join("")).toBe("ls\r");
  expect(said()).toBe(1);
});

it("a paste into a line being dropped is refused too, and the next one is not", () => {
  input.text("a\nb");
  type("rm ");
  open();
  ready = true;
  expect(input.text("c\nd")).toBe(true);
  expect(said()).toBe(2);
  expect(input.text("c\nd")).toBe(false);
  type("\r");
  expect(sent).toEqual(["\r"]);
});

it("passes what xterm answers the shell, also while it drops the typing", () => {
  open();
  input.text("a\nb");
  const answers = ["\x1b[?1;2c", "\x1b[>0;276;0c", "\x1b[5;1R", "\x1b[?2026;2$y", "\x1b]11;rgb:0a0a/0a0a/0a0a\x1b\\", "\x1bP1$r0m\x1b\\", "\x1b[I", "\x1b[<0;3;4M"];
  answers.forEach((a) => input.key(a));
  ["\x1b[A", "\x1bOP", "\x1b[3~", "\x1b]", "\x1bP", "\x1bb"].forEach((k) => input.key(k)); // keys
  expect(sent).toEqual(answers);
  input = new StartupInput();
  open();
  sent = [];
  answers.forEach((a) => input.key(a));
  input.text("a\nb");
  expect(sent).toEqual(answers); // no line was begun to clear
});

it("starts clean after clear", () => {
  type("rm x");
  input.text("a\nb");
  type("y");
  input.clear();
  type("ls");
  open();
  expect(sent.join("")).toBe("ls");
});
