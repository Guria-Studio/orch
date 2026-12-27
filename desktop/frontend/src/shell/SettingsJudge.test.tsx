// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import { setLanguage } from "../i18n";
import type { JudgeState } from "../judge";
import { JudgeSettings } from "./SettingsJudge";

const win = vi.hoisted(() => ({ read: vi.fn(), commands: vi.fn(), choose: vi.fn(), setOn: vi.fn(), approve: vi.fn(), revoke: vi.fn(), setKey: vi.fn(), removeKey: vi.fn(), setAddress: vi.fn(), test: vi.fn() }));
vi.mock("../judge", async (real) => ({ ...(await real<typeof import("../judge")>()), judgeWindow: win }));
const copied = vi.hoisted(() => vi.fn(() => Promise.resolve()));
vi.mock("../clipboard", () => ({ copyText: copied }));

const project: ProjectTasks = { project_id: "app", project_name: "app", root: "/work/app", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] };
const KEY = "sk-or-very-secret-123";

const destinations = [
  { id: "openrouter", keyRequired: true, editable: false, address: "https://openrouter.ai/api/v1/decisions", models: [{ id: "typesafe/jev-1.16", price: "jev" as const }, { id: "perplexity/pplx-decider-v1.3:free", price: "free" as const }] },
  { id: "typesafe", keyRequired: true, editable: false, address: "https://api.typesafe.ai/v1/systemone", models: [{ id: "jev-1.16.0", price: "jev" as const }] },
  { id: "own", keyRequired: false, editable: true, address: "", models: [{ id: "kev-latest" }] },
  { id: "9router", keyRequired: false, editable: true, address: "http://localhost:20128", models: [{ id: "openrouter/typesafe/jev-1.13" }, { id: "oc/jev-1.13-free" }] },
];
const state = (over: Partial<JudgeState> = {}): JudgeState => ({ server: false, folder: "/work/app", origin: "git@host:me/app", destination: "", model: "", on: false, suggested: false, approved: false, keys: {}, destinations, ...over });

// The project's dashboard: verify and /api/judge. Nothing is written to it.
let verify = "true";
let status: unknown;
// What the window reads.
let now: JudgeState;
const fetchFake = vi.fn((url: string, _init?: RequestInit) => {
  let code = 200;
  let body: unknown = {};
  if (url.endsWith("/api/config/effective")) body = { sections: [{ name: "verify", entries: [{ key: "verify.enabled", value: verify }] }] };
  else if (url.endsWith("/api/judge")) [code, body] = status ? [200, status] : [404, {}];
  return Promise.resolve({ ok: code < 300, status: code, json: () => Promise.resolve(body), text: () => Promise.resolve(JSON.stringify(body)) });
});
const chosen = () => win.choose.mock.calls.map(([, destination, model]) => [destination, model]);

beforeEach(() => {
  verify = "true";
  now = state();
  status = { configured: { destination: "", model: "", url: "", approved: false, key_set: false }, agreement: { compared: 0, agreed: 0, problems: 0, warned: 0, min: 20 } };
  vi.stubGlobal("fetch", fetchFake);
  win.read.mockImplementation(() => Promise.resolve(now));
  win.setKey.mockImplementation((_: string, d: string) => Promise.resolve((now = { ...now, keys: { ...now.keys, [d]: true } })));
  win.approve.mockImplementation((_: string, shown: { destination: string; model: string }) => Promise.resolve({ state: (now = { ...now, destination: shown.destination, model: shown.model, suggested: false, approved: true, on: true }), changed: false }));
  win.choose.mockImplementation((_: string, destination: string, model: string) => {
    const same = destination === now.destination && model === now.model;
    return Promise.resolve((now = { ...now, destination, model, suggested: false, approved: same && now.approved, on: same && now.on }));
  });
  win.revoke.mockImplementation(() => Promise.resolve((now = { ...now, approved: false })));
  win.setOn.mockImplementation((_: string, on: boolean) => Promise.resolve((now = { ...now, on })));
  win.commands.mockImplementation((_: string, destination: string, model: string, address: string) => Promise.resolve([`orch judge use ${destination} --model '${model}'${address ? ` --address '${address}'` : ""}`, "orch approve judge --project-root '/srv/app'"]));
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  setLanguage("en");
});

const show = () => render(<JudgeSettings folders={[{ root: "/work/app", name: "app", project }]} root="/work/app" />);
const loaded = () => screen.findByRole("radiogroup", { name: "Where to use it" });
const card = (name: RegExp) => screen.getByRole("radio", { name });
const toggle = () => screen.getByRole("switch", { name: "Judge" }) as HTMLButtonElement;
const modelField = () => screen.getByRole("textbox", { name: "Model" }) as HTMLInputElement;
const wrote = () => [win.choose, win.setOn, win.revoke, win.setKey, win.removeKey, win.setAddress, win.approve, win.test].flatMap((f) => f.mock.calls);
const open = async () => {
  const view = show();
  await loaded();
  // The inputs' own effects, so none runs over what a test then types.
  await act(async () => {});
  return view;
};

describe("opening the screen", () => {
  it("is off, and saves and sends nothing", async () => {
    await open();
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    expect(screen.getByText("optional")).toBeTruthy();
    expect(screen.getByText(/answers yes or no questions about each finished task\. It only gives an opinion/)).toBeTruthy();
    expect(wrote()).toEqual([]);
    expect(fetchFake.mock.calls.every(([, init]) => !init?.method)).toBe(true);
  });

  it("opens the benefits and the limits with How it helps", async () => {
    await open();
    const how = screen.getByRole("button", { name: "How it helps" });
    expect(how.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText(/criterion by criterion/)).toBeNull();
    fireEvent.click(how);
    expect(how.getAttribute("aria-expanded")).toBe("true");
    for (const text of [/criterion by criterion/, /deleted, skipped or weakened/, /second look/, /how much to trust it/, /does not replace the reviewer.*does not approve or send back.*only the change.*can be wrong/])
      expect(screen.getByText(text)).toBeTruthy();
  });

  it("says when it runs, and that it has nothing to run on with verify off", async () => {
    await open();
    expect(screen.getByText(/at the same time as the reviewer, before the push/)).toBeTruthy();
    expect(screen.queryByText(/Verify is off/)).toBeNull();
    cleanup();
    verify = "false";
    await open();
    expect(await screen.findByText(/Verify is off.*nothing to run on.*Project settings/)).toBeTruthy();
  });

  it("says what there is to show without an orch project", () => {
    render(<JudgeSettings folders={[]} root="" />);
    expect(screen.getByText(/No project to show/)).toBeTruthy();
    expect(win.read).not.toHaveBeenCalled();
  });
});

describe("choosing", () => {
  it("has four cards, moved with the arrow keys", async () => {
    await open();
    const radios = screen.getAllByRole("radio");
    expect(radios.map((r) => r.textContent)).toEqual(["OpenRouterone key, several models", "TypeSafeJev, from the source", "Your machineopen weights", "9routerwhat you already connected"]);
    expect(radios.map((r) => r.tabIndex)).toEqual([0, -1, -1, -1]);
    fireEvent.keyDown(radios[0], { key: "ArrowRight" });
    await vi.waitFor(() => expect(chosen()).toEqual([["typesafe", "jev-1.16.0"]]));
    expect(card(/TypeSafe/).getAttribute("aria-checked")).toBe("true");
    expect(document.activeElement).toBe(card(/TypeSafe/));
  });

  it("has a free model field, with the engine's suggestions as buttons", async () => {
    await open();
    expect(modelField().value).toBe("typesafe/jev-1.16");
    fireEvent.click(card(/9router/));
    await vi.waitFor(() => expect(modelField().value).toBe("openrouter/typesafe/jev-1.13"));
    const suggestions = screen.getByRole("group", { name: "Suggestions" });
    expect(within(suggestions).getAllByRole("button").map((b) => b.textContent)).toEqual(["openrouter/typesafe/jev-1.13", "oc/jev-1.13-free"]);
    fireEvent.click(within(suggestions).getByRole("button", { name: "oc/jev-1.13-free" }));
    await vi.waitFor(() => expect(chosen()[chosen().length - 1]).toEqual(["9router", "oc/jev-1.13-free"]));
    fireEvent.change(modelField(), { target: { value: " my/model " } });
    fireEvent.blur(modelField());
    await vi.waitFor(() => expect(chosen()[chosen().length - 1]).toEqual(["9router", "my/model"]));
  });

  it("asks for an address only on your machine and 9router", async () => {
    await open();
    expect(screen.queryByRole("textbox", { name: "Address" })).toBeNull();
    fireEvent.click(card(/9router/));
    const address = (await screen.findByRole("textbox", { name: "Address" })) as HTMLInputElement;
    expect(address.value).toBe("http://localhost:20128");
    win.setAddress.mockImplementation(() => Promise.resolve(now));
    fireEvent.change(address, { target: { value: "http://10.0.0.2:20128" } });
    fireEvent.blur(address);
    await vi.waitFor(() => expect(win.setAddress).toHaveBeenCalledWith("/work/app", "9router", "http://10.0.0.2:20128"));
    fireEvent.click(card(/TypeSafe/));
    await vi.waitFor(() => expect(screen.queryByRole("textbox", { name: "Address" })).toBeNull());
  });

  it.each([
    [/OpenRouter/, "", "Your code goes to OpenRouter and TypeSafe.", "About US$0.001 per task or less."],
    [/OpenRouter/, "perplexity/pplx-decider-v1.3:free", "Your code goes to OpenRouter and Perplexity.", "Free, up to 50 requests a day (1,000 after buying 10 credits)."],
    [/OpenRouter/, "acme/judge", "Your code goes to OpenRouter and acme.", "Price: depends on the model."],
    [/TypeSafe/, "", "Your code goes to TypeSafe.", "About US$0.001 per task or less."],
    [/Your machine/, "", "Your code goes to the address above, and nowhere else.", "Price: depends on the model."],
    [/9router/, "", "Your code goes to your 9router, which passes it to OpenRouter and TypeSafe.", "Price: depends on the model."],
    [/9router/, "oc/jev-1.13-free", "Your code goes to your 9router, which passes it to OpenCode.", "Price: depends on the model."],
    [/9router/, "mine", "Your code goes to your 9router, which passes it to the provider set there for this model.", "Price: depends on the model."],
  ])("%s with %s says who receives the code and the price", async (name, model, code, price) => {
    await open();
    fireEvent.click(card(name));
    if (model) {
      await vi.waitFor(() => expect(card(name).getAttribute("aria-checked")).toBe("true"));
      fireEvent.change(modelField(), { target: { value: model } });
      fireEvent.blur(modelField());
    }
    expect(await screen.findByText(code)).toBeTruthy();
    expect(screen.getByText(price)).toBeTruthy();
  });
});

describe("the key", () => {
  it("says missing, saved or optional", async () => {
    await open();
    expect(screen.getByText("Missing")).toBeTruthy();
    now = state({ destination: "openrouter", keys: { openrouter: true } });
    cleanup();
    await open();
    expect(screen.getByText("Saved")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Change key" })).toBeTruthy();
    now = state({ destination: "own" });
    cleanup();
    await open();
    expect(screen.getByText("Optional")).toBeTruthy();
  });

  const type = async (value: string) => {
    fireEvent.click(screen.getByRole("button", { name: "Add key" }));
    const field = screen.getByLabelText("Key for OpenRouter") as HTMLInputElement;
    expect(field.type).toBe("password");
    fireEvent.change(field, { target: { value } });
    fireEvent.click(screen.getByRole("button", { name: "Save key" }));
  };

  it("is written once, and is nowhere in the screen afterwards", async () => {
    const log = vi.spyOn(console, "log");
    const error = vi.spyOn(console, "error");
    const view = await open();
    await type(KEY);
    await vi.waitFor(() => expect(screen.getByText("Saved")).toBeTruthy());
    expect(win.setKey).toHaveBeenCalledWith("/work/app", "openrouter", KEY);
    expect(view.container.innerHTML).not.toContain(KEY);
    expect(screen.queryByLabelText("Key for OpenRouter")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Change key" }));
    expect((screen.getByLabelText("Key for OpenRouter") as HTMLInputElement).value).toBe("");
    expect(JSON.stringify([log.mock.calls, error.mock.calls, fetchFake.mock.calls])).not.toContain(KEY);
  });

  it("is not in the error that says the save failed", async () => {
    win.setKey.mockRejectedValue(new Error(`cannot write ${KEY}: disk full`));
    const view = await open();
    await type(KEY);
    expect((await screen.findByRole("alert")).textContent).toContain("disk full");
    expect(view.container.textContent).not.toContain(KEY);
  });
});

describe("test with an example", () => {
  const press = async (result: object) => {
    now = state({ destination: "openrouter", keys: { openrouter: true } });
    win.test.mockResolvedValue({ answers: [], failure: "", ...result });
    await open();
    expect(win.test).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Test with an example" }));
  };

  it("shows its answers as plain text", async () => {
    await press({ answers: [{ text: "Was a <b>test</b> skipped?", answer: "yes", p: 0.944 }, { text: "Does it build?", answer: "no", p: 0.1 }, { text: "Is it done?", answer: "unsure", p: 0.5 }] });
    const list = await screen.findByRole("list", { name: "Answers to the example" });
    expect(within(list).getAllByRole("listitem").map((li) => li.textContent)).toEqual(["Was a <b>test</b> skipped?yes · 94% sure", "Does it build?no · 90% sure", "Is it done?not sure"]);
    expect(list.querySelector("b")).toBeNull();
    expect(win.test).toHaveBeenCalledWith("/work/app", "openrouter", "typesafe/jev-1.16");
  });

  it.each([
    ["refused the key", "no answer: the key was refused"],
    ["no endpoint for this model", "no answer: no service offers this model there"],
    ["something newer", "no answer: something newer"],
  ])("says %s in plain words", async (failure, words) => {
    await press({ failure });
    expect(await screen.findByText(words)).toBeTruthy();
  });
});

describe("turning it on and off", () => {
  const approveButton = () => screen.getByRole("button", { name: "Approve" }) as HTMLButtonElement;
  const ready = () => vi.waitFor(() => expect(approveButton().disabled).toBe(false), { timeout: 3000 });

  it("cannot be turned on without a key where one is needed, or without a model", async () => {
    await open();
    expect(toggle().disabled).toBe(true);
    expect(screen.getByText("Add the key to turn it on.")).toBeTruthy();
    now = state({ keys: { openrouter: true } });
    cleanup();
    await open();
    expect(toggle().disabled).toBe(false);
    fireEvent.change(modelField(), { target: { value: "  " } });
    fireEvent.blur(modelField());
    expect(toggle().disabled).toBe(true);
    expect(screen.getByText("Choose a model to turn it on.")).toBeTruthy();
    expect(chosen()).toEqual([]);
  });

  it("cannot be turned on without an address", async () => {
    await open();
    fireEvent.click(card(/Your machine/));
    expect(await screen.findByText("Write the address to turn it on.")).toBeTruthy();
    expect(toggle().disabled).toBe(true);
  });

  it("asks for an approval that names destination, address and model, then approves", async () => {
    now = state({ keys: { openrouter: true } });
    await open();
    fireEvent.click(toggle());
    expect(screen.getByText("The judge will send parts of this project's changes to OpenRouter at https://openrouter.ai/api/v1/decisions (model typesafe/jev-1.16).")).toBeTruthy();
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    expect(win.approve).not.toHaveBeenCalled();
    // Not the second click of the one that opened it.
    expect(approveButton().disabled).toBe(true);
    await ready();
    fireEvent.click(approveButton());
    await vi.waitFor(() => expect(toggle().getAttribute("aria-checked")).toBe("true"));
    expect(chosen()).toEqual([]);
    expect(win.approve).toHaveBeenCalledWith("/work/app", { folder: "/work/app", origin: "git@host:me/app", destination: "openrouter", model: "typesafe/jev-1.16", address: "https://openrouter.ai/api/v1/decisions" });
  });

  it("says nothing was approved when what was shown changed", async () => {
    now = state({ keys: { openrouter: true } });
    win.approve.mockImplementation(() => Promise.resolve({ state: now, changed: true }));
    await open();
    fireEvent.click(toggle());
    await ready();
    fireEvent.click(approveButton());
    expect(await screen.findByText(/Nothing was approved/)).toBeTruthy();
    expect(toggle().getAttribute("aria-checked")).toBe("false");
  });

  const on = () => state({ destination: "openrouter", model: "typesafe/jev-1.16", on: true, approved: true, keys: { openrouter: true } });

  it("turns off keeping the choice, and on again without asking", async () => {
    now = on();
    await open();
    expect(toggle().getAttribute("aria-checked")).toBe("true");
    fireEvent.click(toggle());
    await vi.waitFor(() => expect(toggle().getAttribute("aria-checked")).toBe("false"));
    expect(win.setOn).toHaveBeenLastCalledWith("/work/app", false);
    expect(card(/OpenRouter/).getAttribute("aria-checked")).toBe("true");
    expect(screen.getByText("Off")).toBeTruthy();
    await vi.waitFor(() => expect(toggle().disabled).toBe(false));
    fireEvent.click(toggle());
    await vi.waitFor(() => expect(toggle().getAttribute("aria-checked")).toBe("true"));
    expect(win.setOn).toHaveBeenLastCalledWith("/work/app", true);
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  });

  it("is off, waiting, when it is on in the file but no longer approved", async () => {
    now = { ...on(), approved: false };
    await open();
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    expect(screen.getByText("Waiting for your approval")).toBeTruthy();
  });

  it("shows a project's suggestion as that, off", async () => {
    now = state({ destination: "typesafe", model: "jev-1.16.0", suggested: true });
    await open();
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    expect(card(/TypeSafe/).getAttribute("aria-checked")).toBe("true");
    expect(screen.getByText("Suggested by this project · off")).toBeTruthy();
    expect(wrote()).toEqual([]);
  });

  it("is off again after another model, until approved", async () => {
    now = on();
    await open();
    fireEvent.click(screen.getByRole("button", { name: "perplexity/pplx-decider-v1.3:free" }));
    await vi.waitFor(() => expect(toggle().getAttribute("aria-checked")).toBe("false"));
    expect(await screen.findByText("Waiting for your approval")).toBeTruthy();
  });

  it("is turned off by emptying the model", async () => {
    now = on();
    await open();
    fireEvent.change(modelField(), { target: { value: "" } });
    fireEvent.blur(modelField());
    await vi.waitFor(() => expect(win.setOn).toHaveBeenCalledWith("/work/app", false));
    expect(chosen()).toEqual([]);
  });
});

describe("a project on a server", () => {
  beforeEach(() => {
    now = state({ server: true });
    status = { configured: { destination: "openrouter", model: "typesafe/jev-1.16", url: "https://openrouter.ai/api/v1/decisions", on: true, approved: true, key_set: true }, agreement: { compared: 0, agreed: 0, problems: 0, warned: 0, min: 20 } };
  });

  it("has no key field, the commands to run there and its state, and writes nothing", async () => {
    await open();
    expect(screen.queryByRole("button", { name: /key$/ })).toBeNull();
    expect(screen.queryByRole("textbox", { name: "Address" })).toBeNull();
    const first = "orch judge use openrouter --model 'typesafe/jev-1.16'";
    expect(await screen.findByText(first)).toBeTruthy();
    fireEvent.click(screen.getAllByRole("button", { name: "Copy command" })[0]);
    expect(copied).toHaveBeenCalledWith(first);
    expect(toggle().getAttribute("aria-checked")).toBe("true");
    expect(toggle().disabled).toBe(true);
    expect(screen.getByText("On")).toBeTruthy();
    fireEvent.click(card(/9router/));
    const address = await screen.findByRole("textbox", { name: "Address" });
    fireEvent.change(address, { target: { value: "http://10.0.0.2:20128" } });
    fireEvent.blur(address);
    expect(await screen.findByText("orch judge use 9router --model 'openrouter/typesafe/jev-1.13' --address 'http://10.0.0.2:20128'")).toBeTruthy();
    expect(wrote()).toEqual([]);
  });

  it("says to update an older orch", async () => {
    status = null;
    show();
    expect(await screen.findByText(/older than the judge\. Update it there/)).toBeTruthy();
    expect(screen.queryByRole("switch")).toBeNull();
  });
});

describe("how it has done so far", () => {
  const counts = { compared: 0, agreed: 0, problems: 0, warned: 0, min: 20, warnings: 0, block_offer: false };
  const openWith = async (agreement: Partial<typeof counts>) => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", on: true, approved: true });
    status = { configured: { destination: "openrouter", model: "typesafe/jev-1.16" }, agreement: { ...counts, ...agreement }, tasks: {} };
    await open();
  };

  it.each([
    [{ compared: 3, agreed: 2, problems: 1, warned: 1 }, "Not enough yet to say how it has done: 3 of 20 tasks compared."],
    [{ compared: 50, agreed: 41, problems: 12, warned: 9 }, "So far it agreed with what happened in 41 of 50 tasks. Of 12 that had a problem, it had warned of 9."],
    [{ compared: 24, agreed: 24 }, "So far it agreed with what happened in 24 of 24 tasks."],
  ])("%o", async (agreement, line) => {
    await openWith(agreement);
    expect(await screen.findByText(line)).toBeTruthy();
  });

  it("says nothing with nothing compared, and never offers to let it block", async () => {
    await openWith({ block_offer: true });
    await screen.findByRole("switch");
    expect(screen.queryByText(/compared|agreed with|block it|let it block/i)).toBeNull();
  });
});

describe("the approval", () => {
  it("can be removed, and is then asked for again", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", on: true, approved: true, keys: { openrouter: true } });
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Remove approval" }));
    await vi.waitFor(() => expect(toggle().getAttribute("aria-checked")).toBe("false"));
    expect(win.revoke).toHaveBeenCalledWith("/work/app");
    expect(screen.queryByRole("button", { name: "Remove approval" })).toBeNull();
    expect(screen.getByText("Waiting for your approval")).toBeTruthy();
  });
});

describe("the languages", () => {
  it.each([
    ["es", "Juez", "Dónde usarlo", "Tu código va a OpenRouter y TypeSafe."],
    ["pt", "Juiz", "Onde usar", "Seu código vai para OpenRouter e TypeSafe."],
  ] as const)("speaks %s", async (lang, name, where, code) => {
    setLanguage(lang);
    show();
    expect(await screen.findByRole("radiogroup", { name: where })).toBeTruthy();
    expect(screen.getByRole("switch", { name })).toBeTruthy();
    expect(screen.getByText(code)).toBeTruthy();
  });
});
