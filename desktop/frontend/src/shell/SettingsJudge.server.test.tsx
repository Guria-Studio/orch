// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import { setLanguage } from "../i18n";
import type { JudgeState } from "../judge";
import type { ServerInfo } from "../servers";
import { JudgeSettings } from "./SettingsJudge";

// Settings > Judge for a project on a server that can be set up from here.

const win = vi.hoisted(() => ({ read: vi.fn(), commands: vi.fn(), choose: vi.fn(), setOn: vi.fn(), approve: vi.fn(), revoke: vi.fn(), setKey: vi.fn(), removeKey: vi.fn(), setAddress: vi.fn(), test: vi.fn() }));
vi.mock("../judge", async (real) => ({ ...(await real<typeof import("../judge")>()), judgeWindow: win }));

const remote = "remote://ab12/srv/demo";
const project: ProjectTasks = { project_id: "demo", project_name: "demo", root: remote, server: "ab12", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] };
const KEY = "sk-or-very-secret-123";
const destinations = [
  { id: "openrouter", keyRequired: true, editable: false, address: "https://openrouter.ai/api/v1/decisions", models: [{ id: "typesafe/jev-1.16", price: "jev" as const }] },
  { id: "own", keyRequired: false, editable: true, address: "http://localhost:8000", models: [{ id: "kev-latest" }] },
  { id: "9router", keyRequired: false, editable: true, address: "http://localhost:20128", models: [{ id: "openrouter/typesafe/jev-1.13" }] },
];
const state = (over: Partial<JudgeState> = {}): JudgeState => ({ server: true, supported: true, folder: "/srv/demo", origin: "git@host:demo", destination: "", model: "", on: false, suggested: false, approved: false, keys: {}, destinations, ...over });

let now: JudgeState;
const coded = (code: string, message = code, params: Record<string, string> = {}) => Object.assign(new Error(message), { cause: { code, params } });
const fetchFake = vi.fn((url: string) => {
  const body = url.endsWith("/api/judge") ? { configured: {}, agreement: { compared: 0, min: 20 } } : {};
  return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body), text: () => Promise.resolve("") });
});

beforeEach(() => {
  now = state();
  vi.stubGlobal("fetch", fetchFake);
  win.read.mockImplementation(() => Promise.resolve(now));
  win.commands.mockResolvedValue(["orch judge use openrouter", "orch judge off"]);
  win.choose.mockImplementation((_: string, destination: string, model: string) => Promise.resolve((now = { ...now, destination, model, approved: false, on: false })));
  win.setKey.mockImplementation((_: string, d: string) => Promise.resolve((now = { ...now, keys: { ...now.keys, [d]: true } })));
  win.setAddress.mockImplementation(() => Promise.resolve(now));
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  setLanguage("en");
});

const writes = () => [win.choose, win.setOn, win.revoke, win.setKey, win.removeKey, win.setAddress, win.approve].flatMap((f) => f.mock.calls);
const open = async () => {
  const view = render(<JudgeSettings folders={[{ root: remote, name: "demo", project }]} root={remote} servers={[{ id: "ab12", name: "Lab" } as ServerInfo]} />);
  await screen.findByRole("switch", { name: "Judge" });
  await act(async () => {});
  return view;
};
const toggle = () => screen.getByRole("switch", { name: "Judge" }) as HTMLButtonElement;
const card = (name: RegExp) => screen.getByRole("radio", { name });
const focusWindow = () => act(async () => void window.dispatchEvent(new Event("focus")));
const page = () => document.body.textContent ?? "";
const disabled = (el: Element) => el.matches(":disabled");

describe("the same screen, on the server", () => {
  it("sets it up here, naming the server, with no commands", async () => {
    await open();
    expect(screen.getByRole("radiogroup", { name: "Where to use it" })).toBeTruthy();
    expect(page()).toContain("Saved on Lab, for your user on that server; it works for all its projects there.");
    expect(page()).toContain("Lab tests the connection.");
    expect(page()).toContain("People who sign in to Lab with your same user share this key and this configuration.");
    expect(page()).not.toContain("localhost is Lab");
    expect(win.commands).not.toHaveBeenCalled();
    fireEvent.click(card(/9router/));
    await vi.waitFor(() => expect(win.choose).toHaveBeenCalledWith(remote, "9router", "openrouter/typesafe/jev-1.13"));
    expect(page()).toContain("localhost is Lab, not your Mac.");
  });

  it("approves what the server shows, with the server's folder", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", keys: { openrouter: true } });
    win.approve.mockImplementation(() => Promise.resolve({ state: (now = { ...now, approved: true, on: true }), changed: false }));
    await open();
    vi.useFakeTimers();
    fireEvent.click(toggle());
    expect(page()).toContain("You approve this on Lab, and Lab sends the changes, not your Mac.");
    await act(async () => void vi.advanceTimersByTime(700));
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    await act(async () => {});
    expect(win.approve).toHaveBeenCalledWith(remote, { folder: "/srv/demo", origin: "git@host:demo", destination: "openrouter", model: "typesafe/jev-1.16", address: destinations[0].address });
    expect(toggle().getAttribute("aria-checked")).toBe("true");
  });

  it("shows a key already there as saved", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", keys: { openrouter: true } });
    await open();
    expect(screen.getByText("Saved")).toBeTruthy();
  });

  const typeKey = async () => {
    const add = screen.getAllByRole("button", { name: "Add key" });
    fireEvent.click(add[add.length - 1]);
    const field = screen.getByLabelText("Key for OpenRouter") as HTMLInputElement;
    expect(field.value).toBe("");
    fireEvent.change(field, { target: { value: KEY } });
    fireEvent.click(screen.getByRole("button", { name: "Save key" }));
    await act(async () => {});
    return field;
  };

  it.each([
    ["success", null],
    ["failure", new Error(`bad key ${KEY}`)],
  ])("empties the key field after %s and keeps the key nowhere", async (_, error) => {
    await open();
    if (error) win.setKey.mockRejectedValue(error);
    const field = await typeKey();
    expect(field.value).toBe("");
    expect(win.setKey).toHaveBeenCalledWith(remote, "openrouter", KEY, destinations[0].address);
    expect(document.body.innerHTML).not.toContain(KEY);
  });
});

describe("a new address", () => {
  const change = async (to: string) => {
    fireEvent.click(card(/Your own model/));
    const address = (await screen.findByRole("textbox", { name: "Address" })) as HTMLInputElement;
    address.focus();
    fireEvent.change(address, { target: { value: to } });
    fireEvent.blur(address);
    return address;
  };

  it("asks first, and Cancel puts the old one back", async () => {
    await open();
    await change("http://10.0.0.2:8000");
    expect(page()).toContain("The address becomes http://10.0.0.2:8000. This removes this destination's key");
    expect(win.setAddress).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect((screen.getByRole("textbox", { name: "Address" }) as HTMLInputElement).value).toBe("http://localhost:8000");
    expect(win.setAddress).not.toHaveBeenCalled();
  });

  it("is written once confirmed", async () => {
    await open();
    await change("http://10.0.0.2:8000");
    fireEvent.click(screen.getByRole("button", { name: "Change address" }));
    await vi.waitFor(() => expect(win.setAddress).toHaveBeenCalledWith(remote, "own", "http://10.0.0.2:8000"));
    expect(win.setAddress).toHaveBeenCalledTimes(1);
  });
});

describe("what the fields show after a save", () => {
  const address = () => screen.getByRole("textbox", { name: "Address" }) as HTMLInputElement;
  const save = async (field: HTMLInputElement, text: string) => {
    field.focus();
    fireEvent.change(field, { target: { value: text } });
    await act(async () => field.blur());
  };
  const saved = (url: string) => (now = { ...now, destinations: destinations.map((d) => (d.id === "own" ? { ...d, address: url } : d)) });

  it.each([
    ["another address", "http://10.0.0.2:8000/", "http://10.0.0.2:8000"],
    ["the same one as before", "http://localhost:8000/", "http://localhost:8000"],
  ])("is the address as the server saved it: %s", async (_, typed, kept) => {
    now = state({ destination: "own", model: "kev-latest" });
    win.setAddress.mockImplementation(() => Promise.resolve(saved(kept)));
    await open();
    await save(address(), typed);
    fireEvent.click(screen.getByRole("button", { name: "Change address" }));
    await act(async () => {});
    expect(address().value).toBe(kept);
  });

  it("shows the address waiting to be confirmed, also after a read", async () => {
    now = state({ destination: "own", model: "kev-latest" });
    await open();
    await save(address(), "http://10.0.0.2:8000");
    await focusWindow();
    expect(address().value).toBe("http://10.0.0.2:8000");
  });

  it("is the model as the server saved it", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16" });
    win.choose.mockImplementation((_: string, destination: string) => Promise.resolve((now = { ...now, destination, model: "acme/judge" })));
    await open();
    const model = screen.getByRole("textbox", { name: "Model" }) as HTMLInputElement;
    await save(model, "Acme/Judge");
    expect(model.value).toBe("acme/judge");
  });

  it("is each destination's own after a refused save", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16" });
    await open();
    win.choose.mockRejectedValueOnce(new Error("no such model"));
    await save(screen.getByRole("textbox", { name: "Model" }) as HTMLInputElement, "acme/typo");
    fireEvent.click(card(/9router/));
    await act(async () => {});
    const model = screen.getByRole("textbox", { name: "Model" }) as HTMLInputElement;
    expect(model.value).toBe("openrouter/typesafe/jev-1.13");
    const writes = win.choose.mock.calls.length;
    model.focus();
    await act(async () => model.blur());
    expect(win.choose.mock.calls.length).toBe(writes);
  });
});

describe("a write that could not be confirmed", () => {
  it.each(["judge.unconfirmed", "remote.offline"])("%s: says so, reads again, and does not write again", async (code) => {
    await open();
    const reads = win.read.mock.calls.length;
    win.choose.mockRejectedValue(coded(code));
    fireEvent.click(card(/9router/));
    await act(async () => {});
    expect(page()).toContain("The connection to Lab dropped and we do not know whether it was saved.");
    expect(win.read.mock.calls.length).toBe(reads + 1);
    expect(win.choose).toHaveBeenCalledTimes(1);
    // What the server says is on screen.
    expect(card(/OpenRouter/).getAttribute("aria-checked")).toBe("true");
  });

  it("does the same for the key, which stays out of the page", async () => {
    await open();
    const reads = win.read.mock.calls.length;
    win.setKey.mockRejectedValue(coded("judge.unconfirmed", `no reply ${KEY}`));
    const add = screen.getAllByRole("button", { name: "Add key" });
    fireEvent.click(add[add.length - 1]);
    fireEvent.change(screen.getByLabelText("Key for OpenRouter"), { target: { value: KEY } });
    fireEvent.click(screen.getByRole("button", { name: "Save key" }));
    await act(async () => {});
    expect(page()).toContain("The connection to Lab dropped and we do not know whether it was saved.");
    expect(win.read.mock.calls.length).toBe(reads + 1);
    expect(win.setKey).toHaveBeenCalledTimes(1);
    expect(document.body.innerHTML).not.toContain(KEY);
  });

  it("words the server's other refusals too", async () => {
    await open();
    setLanguage("es");
    win.choose.mockRejectedValue(coded("files.not_added", "srv is not added", { root: "srv" }));
    fireEvent.click(card(/9router/));
    await act(async () => {});
    expect(page()).not.toContain("srv is not added");
  });

  it("says an old server wrote nothing", async () => {
    await open();
    win.choose.mockRejectedValue(coded("judge.server_unsupported"));
    fireEvent.click(card(/9router/));
    await act(async () => {});
    expect(page()).toContain("orch on Lab is too old to be set up from here. Nothing was written.");
  });
});

describe("what the server screen says", () => {
  const configured = { destination: "openrouter", model: "typesafe/jev-1.16", keys: { openrouter: true } };

  it("says once that the server is offline, and since when", async () => {
    now = state({ ...configured, approved: true, on: true });
    await open();
    win.read.mockRejectedValue(coded("remote.offline", "remote: not connected", { server: "Lab", state: "offline", since: new Date(2026, 0, 5, 14, 5).toISOString() }));
    await focusWindow();
    expect(page()).toMatch(/Lab is offline since (14:05|02:05 PM)\. Reconnect it from the servers list\./);
    expect(page()).not.toContain("cannot be reached");
    expect(page()).not.toContain("terminals");
    expect(page()).toContain("On, as last read");
  });

  const unsure = async (readFails: boolean) => {
    now = state(configured);
    await open();
    win.choose.mockImplementation(() => {
      if (readFails) win.read.mockRejectedValue(coded("judge.no_answer"));
      return Promise.reject(coded("judge.unconfirmed"));
    });
    fireEvent.click(card(/9router/));
    await act(async () => {});
  };

  it("says a write may not be saved, and that this is what is there now", async () => {
    await unsure(false);
    expect(page()).toContain("The connection to Lab dropped and we do not know whether it was saved. This is what is there now");
    expect(page()).not.toContain("Could not save that");
  });

  it("does not say what is there now when the read fails too", async () => {
    await unsure(true);
    expect(page()).toContain("we do not know whether it was saved.");
    expect(page()).not.toContain("This is what is there now");
  });

  it("says what changed, before and now, and that nothing was approved", async () => {
    now = state(configured);
    win.approve.mockImplementation(() => Promise.resolve({ state: (now = { ...now, model: "other/model", origin: "git@host:moved" }), changed: true }));
    await open();
    vi.useFakeTimers();
    fireEvent.click(toggle());
    await act(async () => void vi.advanceTimersByTime(1000));
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    await act(async () => {});
    expect(page()).toContain("This changed on Lab, and nothing was approved:");
    expect(page()).toContain("Model: was typesafe/jev-1.16, now other/model");
    expect(page()).toContain("Origin: was git@host:demo, now git@host:moved");
    expect(page()).not.toContain("Folder: was");
  });

  it("shows the whole new address and what it removes before changing it", async () => {
    now = state({ destination: "own", model: "kev-latest" });
    await open();
    const address = screen.getByRole("textbox", { name: "Address" });
    address.focus();
    fireEvent.change(address, { target: { value: "https://a-rather-long-host.example.internal:8443/v1/systemone" } });
    await act(async () => void address.blur());
    const box = screen.getByRole("group", { name: "Change address" });
    expect(box.textContent).toContain("The address becomes https://a-rather-long-host.example.internal:8443/v1/systemone.");
    expect(box.textContent).toContain("the approvals of every project on Lab that uses it");
    // Neither button is stretched: a column would give Cancel the whole width.
    const row = within(box).getByRole("button", { name: "Cancel" }).parentElement!;
    expect(row.className.split(" ")).toEqual(expect.arrayContaining(["flex", "flex-wrap", "items-start"]));
    expect(row.className).not.toContain("flex-col");
    expect(win.setAddress).not.toHaveBeenCalled();
  });
});

describe("an address changed elsewhere", () => {
  const theirs = "http://10.0.0.9:8000";
  const movedOn = () => {
    now = { ...now, destinations: destinations.map((d) => (d.id === "own" ? { ...d, address: theirs } : d)) };
    return Promise.reject(coded("judge.address_changed", "changed", { address: theirs }));
  };
  const said = `The address changed: it is now ${theirs}. Nothing was saved or sent.`;

  beforeEach(() => void (now = state({ destination: "own", model: "kev-latest" })));

  it("sends the address shown with the key, and shows the new one when refused", async () => {
    win.setKey.mockImplementation(movedOn);
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Add key" }));
    fireEvent.change(screen.getByLabelText(/Key for/), { target: { value: KEY } });
    fireEvent.click(screen.getByRole("button", { name: "Save key" }));
    await act(async () => {});
    expect(win.setKey).toHaveBeenCalledWith(remote, "own", KEY, "http://localhost:8000");
    expect((screen.getByRole("textbox", { name: "Address" }) as HTMLInputElement).value).toBe(theirs);
    expect(page()).toContain(said);
    expect(document.body.innerHTML).not.toContain(KEY);
    fireEvent.click(screen.getByRole("button", { name: "Add key" }));
    expect((screen.getByLabelText(/Key for/) as HTMLInputElement).value).toBe("");
  });

  it("says it for a test too, on the Mac as on a server", async () => {
    now = { ...now, server: false, folder: "/work/app" };
    win.test.mockImplementation(movedOn);
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Test with an example" }));
    await act(async () => {});
    expect(win.test).toHaveBeenCalledWith(remote, "own", "kev-latest", "http://localhost:8000");
    expect((screen.getByRole("textbox", { name: "Address" }) as HTMLInputElement).value).toBe(theirs);
    expect(page()).toContain(said);
  });
});

describe("reading again", () => {
  it("reads when the window gets the focus, without wiping what is being typed", async () => {
    now = state({ destination: "own", model: "kev-latest" });
    await open();
    const address = screen.getByRole("textbox", { name: "Address" }) as HTMLInputElement;
    address.focus();
    fireEvent.change(address, { target: { value: "http://10.0.0.9" } });
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", destinations: destinations.map((d) => (d.id === "own" ? { ...d, address: "http://elsewhere" } : d)) });
    const reads = win.read.mock.calls.length;
    await focusWindow();
    expect(win.read.mock.calls.length).toBe(reads + 1);
    expect((screen.getByRole("textbox", { name: "Address" }) as HTMLInputElement).value).toBe("http://10.0.0.9");
    expect(card(/Your own model/).getAttribute("aria-checked")).toBe("true");
    expect(writes()).toEqual([]);
  });

  it("follows a choice made elsewhere", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16" });
    await open();
    now = state({ destination: "own", model: "kev-latest" });
    await focusWindow();
    expect(card(/Your own model/).getAttribute("aria-checked")).toBe("true");
  });

  it("keeps the choice and disables the buttons when the server goes away, until it is back", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", keys: { openrouter: true }, approved: true, on: true });
    await open();
    win.read.mockRejectedValue(coded("judge.no_answer"));
    await focusWindow();
    expect(page()).toContain("Lab cannot be reached: Lab did not answer.");
    expect(card(/OpenRouter/).getAttribute("aria-checked")).toBe("true");
    for (const el of [toggle(), card(/OpenRouter/), screen.getByRole("button", { name: "Test with an example" }), screen.getByRole("button", { name: "Change key" }), screen.getByRole("button", { name: "Remove approval" }), screen.getByRole("textbox", { name: "Model" })]) expect(disabled(el)).toBe(true);
    win.read.mockImplementation(() => Promise.resolve(now));
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await act(async () => {});
    expect(page()).not.toContain("cannot be reached");
    expect(disabled(toggle())).toBe(false);
  });

  it("says the server did not answer the first read, and reads again on focus", async () => {
    win.read.mockRejectedValue(coded("judge.no_answer"));
    render(<JudgeSettings folders={[{ root: remote, name: "demo", project }]} root={remote} servers={[{ id: "ab12", name: "Lab" } as ServerInfo]} />);
    expect(await screen.findByText(/Lab did not answer\./)).toBeTruthy();
    win.read.mockImplementation(() => Promise.resolve(now));
    await focusWindow();
    expect(await screen.findByRole("switch", { name: "Judge" })).toBeTruthy();
  });

  it("says a test got no answer", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", keys: { openrouter: true } });
    win.test.mockRejectedValue(coded("judge.no_answer"));
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Test with an example" }));
    await act(async () => {});
    expect(within(screen.getByRole("alert")).getByText(/Lab did not answer\./)).toBeTruthy();
  });
});

describe("an older server", () => {
  it("keeps the commands, and says to update orch there", async () => {
    now = state({ supported: false });
    await open();
    expect(page()).toContain("Update orch on the server to set it up from here.");
    expect(await screen.findByRole("group", { name: "To turn it on, run on the server:" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add key" })).toBeNull();
    expect(toggle().disabled).toBe(true);
    expect(page()).not.toContain("Saved on Lab");
  });
});
