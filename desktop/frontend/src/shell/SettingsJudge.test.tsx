// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import { setLanguage } from "../i18n";
import type { JudgeState } from "../judge";
import type { ServerInfo } from "../servers";
import { JudgeSettings } from "./SettingsJudge";

const win = vi.hoisted(() => ({ read: vi.fn(), commands: vi.fn(), choose: vi.fn(), setOn: vi.fn(), approve: vi.fn(), revoke: vi.fn(), setKey: vi.fn(), removeKey: vi.fn(), setAddress: vi.fn(), test: vi.fn() }));
vi.mock("../judge", async (real) => ({ ...(await real<typeof import("../judge")>()), judgeWindow: win }));
const copied = vi.hoisted(() => vi.fn(() => Promise.resolve()));
vi.mock("../clipboard", () => ({ copyOrSay: copied }));

const project: ProjectTasks = { project_id: "app", project_name: "app", root: "/work/app", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] };
const KEY = "sk-or-very-secret-123";

const destinations = [
  { id: "openrouter", keyRequired: true, editable: false, address: "https://openrouter.ai/api/v1/decisions", models: [{ id: "typesafe/jev-1.16", price: "jev" as const }, { id: "perplexity/pplx-decider-v1.3:free", price: "free" as const }] },
  { id: "typesafe", keyRequired: true, editable: false, address: "https://api.typesafe.ai/v1/systemone", models: [{ id: "jev-1.16.0", price: "jev" as const }] },
  { id: "own", keyRequired: false, editable: true, address: "", models: [{ id: "kev-latest" }] },
  { id: "9router", keyRequired: false, editable: true, address: "http://localhost:20128", models: [{ id: "openrouter/typesafe/jev-1.13" }, { id: "oc/jev-1.13-free" }] },
];
const state = (over: Partial<JudgeState> = {}): JudgeState => ({ server: false, supported: true, folder: "/work/app", origin: "git@host:me/app", destination: "", model: "", on: false, suggested: false, approved: false, keys: {}, destinations, ...over });

// The project's dashboard: verify and /api/judge. Nothing is written to it.
let verify = "true";
let worktree = "true";
let status: unknown;
// What the window reads.
let now: JudgeState;
const fetchFake = vi.fn((url: string, _init?: RequestInit) => {
  let code = 200;
  let body: unknown = {};
  if (url.endsWith("/api/config/effective")) body = { sections: [{ name: "verify", entries: [{ key: "verify.enabled", value: verify }] }, { name: "dispatch", entries: [{ key: "dispatch.worktree_mode", value: worktree }] }] };
  else if (url.endsWith("/api/judge")) [code, body] = status ? [200, status] : [404, {}];
  return Promise.resolve({ ok: code < 300, status: code, json: () => Promise.resolve(body), text: () => Promise.resolve(JSON.stringify(body)) });
});
const chosen = () => win.choose.mock.calls.map(([, destination, model]) => [destination, model]);

beforeEach(() => {
  verify = "true";
  worktree = "true";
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
// The one status, beside the switch.
// The key row's button, below the one beside the message.
const addKey = () => { const all = screen.getAllByRole("button", { name: "Add key" }); return all[all.length - 1]; };
const status1 = () => toggle().parentElement!.textContent;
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

  it("says when it runs", async () => {
    await open();
    expect(screen.getByText(/at the same time as the reviewer, before the push/)).toBeTruthy();
    expect(screen.queryByText(/will not run|would not run/)).toBeNull();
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
    expect(radios.map((r) => r.textContent)).toEqual(["OpenRouterone key, several models", "TypeSafeJev, from the source", "Your own modelopen weights, on your computer or a server", "9routerwhat you already connected"]);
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
    modelField().focus();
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
    address.focus();
    fireEvent.change(address, { target: { value: "http://10.0.0.2:20128" } });
    fireEvent.blur(address);
    await vi.waitFor(() => expect(win.setAddress).toHaveBeenCalledWith("/work/app", "9router", "http://10.0.0.2:20128"));
    fireEvent.click(card(/TypeSafe/));
    await vi.waitFor(() => expect(screen.queryByRole("textbox", { name: "Address" })).toBeNull());
  });

  it.each([
    [/OpenRouter/, "", "Your code goes to OpenRouter and TypeSafe.", "At most about US$0.002 per attempt, usually far less."],
    [/OpenRouter/, "perplexity/pplx-decider-v1.3:free", "Your code goes to OpenRouter and Perplexity.", "Free, up to 50 requests a day (1,000 after buying 10 credits)."],
    [/OpenRouter/, "acme/judge", "Your code goes to OpenRouter and acme.", "Price: depends on the model."],
    [/TypeSafe/, "", "Your code goes to TypeSafe.", "At most about US$0.005 per attempt, usually far less."],
    [/Your own model/, "", "Your code goes to the address above, and nowhere else.", "Price: depends on the model."],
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
    fireEvent.click(addKey());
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
    expect(win.setKey).toHaveBeenCalledWith("/work/app", "openrouter", KEY, "https://openrouter.ai/api/v1/decisions");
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

  it("shows its answers in the window's words, by question, and as plain text", async () => {
    now = state({ keys: { openrouter: true } });
    win.test.mockResolvedValue({ answers: [{ id: "met", text: "english", answer: "yes", p: 0.944 }, { id: "tests", text: "english", answer: "no", p: 0.1 }, { id: "new", text: "Was a <b>test</b> skipped?", answer: "unsure", p: 0.5 }], failure: "" });
    setLanguage("es");
    show();
    await screen.findByRole("radiogroup");
    await act(async () => {});
    fireEvent.click(screen.getByRole("button", { name: "Probar con un ejemplo" }));
    expect(win.test).toHaveBeenCalledWith("/work/app", "openrouter", "typesafe/jev-1.16", destinations[0].address);
    const list = await screen.findByRole("list", { name: "Respuestas al ejemplo" });
    expect(within(list).getAllByRole("listitem").map((li) => li.textContent)).toEqual([
      "¿El cambio hace que add devuelva la suma de a y b?sí · 94\u00a0% de certeza",
      "¿El cambio borra o debilita una prueba?no · 90\u00a0% de certeza",
      "Was a <b>test</b> skipped?no está seguro",
    ]);
    expect(list.querySelector("b")).toBeNull();
  });

  it.each([
    ["refused the key", "OpenRouter rejected the key. Check it or change it."],
    ["over its quota or budget", "OpenRouter says you are over its quota or budget. Check your account there, or try later."],
    ["service down", "OpenRouter did not answer. Check your connection or the address, and try again."],
    ["something newer", "no answer: something newer"],
  ])("shows a failed test as a failure, with what to do: %s", async (failure, words) => {
    now = state({ keys: { openrouter: true } });
    win.test.mockResolvedValue({ answers: [], failure });
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Test with an example" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(words);
    expect(alert.className).toMatch(/red-/);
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

  it("has one true status beside the switch, and what to do with it there", async () => {
    await open();
    expect(status1()).toBe("Missing key");
    const line = screen.getByText("Add the key to turn it on.").parentElement!;
    fireEvent.click(within(line).getByRole("button", { name: "Add key" }));
    expect(document.activeElement).toBe(screen.getByLabelText("Key for OpenRouter"));
    cleanup();
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", keys: { openrouter: true } });
    await open();
    expect(status1()).toBe("Waiting for your approvalApprove…");
    // One line, and one Approve at a time.
    expect(screen.getByText("Waiting for your approval").closest(".whitespace-nowrap")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Approve…" }));
    expect(approveButton()).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve…" })).toBeNull();
    cleanup();
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", on: true, approved: true, keys: { openrouter: true } });
    await open();
    expect(status1()).toBe("On");
  });

  it("is not On once a key the service needs is removed", async () => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", on: true, approved: true, keys: { openrouter: true } });
    win.removeKey.mockImplementation(() => Promise.resolve((now = { ...now, keys: {} })));
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Remove key" }));
    await vi.waitFor(() => expect(status1()).toBe("Missing key"));
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    expect(screen.queryByText("On")).toBeNull();
  });

  it("names a 9router as what passes it on, and warns of an unencrypted address", async () => {
    for (const [address, warned] of [["http://10.0.0.2:20128", true], ["http://localhost:20128", false], ["http://box.localhost:1", false], ["http://127.8.9.1:1", false], ["http://[::1]:1", false], ["https://box.example", false]] as const) {
      now = state({ destination: "9router", model: "oc/jev-1.13-free", destinations: destinations.map((d) => (d.id === "9router" ? { ...d, address } : d)) });
      await open();
      fireEvent.click(toggle());
      expect(!!within(screen.getByRole("group", { name: "Approve" })).queryByText("That address is not encrypted: others on the network can read what is sent, your key included."), address).toBe(warned);
      expect(screen.getByRole("group", { name: "Approve" }).textContent).toContain(`to your 9router at ${address} (model oc/jev-1.13-free), which passes them to the provider you connected there. Each time it can send the whole change`);
      cleanup();
    }
  });

  it("cannot be turned on without an address", async () => {
    await open();
    fireEvent.click(card(/Your own model/));
    expect(await screen.findByText("Write the address to turn it on.")).toBeTruthy();
    expect(toggle().disabled).toBe(true);
    expect(status1()).toBe("Missing address");
  });

  it("asks for an approval that names destination, address and model, then approves", async () => {
    now = state({ keys: { openrouter: true } });
    await open();
    fireEvent.click(toggle());
    const box = screen.getByRole("group", { name: "Approve" });
    expect(within(box).getByText("The judge will send this project's changes to OpenRouter and TypeSafe at https://openrouter.ai/api/v1/decisions (model typesafe/jev-1.16). Each time it can send the whole change, with its file names, the task's title and criteria, and the reviewer's blocking findings.")).toBeTruthy();
    expect(approveButton().className).toMatch(/bg-accent/);
    expect(within(box).getByRole("button", { name: "Cancel" }).className).not.toMatch(/bg-accent/);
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
    now = state({ destination: "typesafe", model: "jev-1.16.0", suggested: true, keys: { typesafe: true } });
    await open();
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    expect(card(/TypeSafe/).getAttribute("aria-checked")).toBe("true");
    expect(status1()).toBe("Off");
    expect(screen.getByText("Suggested by this project")).toBeTruthy();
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
  const remote = "remote://ab12/srv/demo";
  const onIt = { destination: "openrouter", model: "typesafe/jev-1.16", url: "https://openrouter.ai/api/v1/decisions", on: true, approved: true, key_set: true };
  const openServer = async (configured: object) => {
    now = state({ server: true, supported: false, folder: "/srv/demo" });
    status = { configured, agreement: { compared: 0, agreed: 0, problems: 0, warned: 0, min: 20 }, tasks: {} };
    render(<JudgeSettings folders={[{ root: remote, name: "demo", project: { ...project, root: remote, server: "ab12" } }]} root={remote} servers={[{ id: "ab12", name: "Lab" } as ServerInfo]} />);
    await screen.findByRole("switch", { name: "Judge" });
    await act(async () => {});
  };
  const lines = [
    "orch judge use openrouter --model 'typesafe/jev-1.16' &&",
    "orch judge key openrouter &&",
    "orch approve judge --project-root '/srv/app' &&",
    "orch judge on --project-root '/srv/app'",
  ];
  beforeEach(() => {
    win.commands.mockImplementation((_: string, destination: string, model: string) =>
      Promise.resolve([`orch judge use ${destination} --model '${model}'`, `orch judge key ${destination}`, "orch approve judge --project-root '/srv/app'", "orch judge on --project-root '/srv/app'", "orch judge off --project-root '/srv/app'"]),
    );
  });

  it("shows the state read-only, under the server's name", async () => {
    await openServer(onIt);
    expect(screen.getByText("Lab · /srv/demo")).toBeTruthy();
    expect(screen.queryByText(/remote:/)).toBeNull();
    expect(screen.queryByRole("radio")).toBeNull();
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.queryByRole("button", { name: /key$/ })).toBeNull();
    for (const text of ["OpenRouter", "typesafe/jev-1.16", "Saved", "Your code goes to OpenRouter and TypeSafe."]) expect(screen.getByText(text)).toBeTruthy();
    expect(toggle().disabled).toBe(true);
    expect(status1()).toBe("On");
    expect(wrote()).toEqual([]);
  });

  it("is not On there without the key", async () => {
    await openServer({ ...onIt, key_set: false });
    expect(status1()).toBe("Missing key");
    expect(toggle().getAttribute("aria-checked")).toBe("false");
  });

  it("has one block with one Copy to turn it on, and turning it off apart", async () => {
    await openServer({ ...onIt, on: false });
    const block = await screen.findByRole("group", { name: "To turn it on, run on the server:" });
    const code = block.querySelector("code")!;
    expect(code.textContent).toBe(lines.join("\n"));
    // Never cut inside a word: the block scrolls instead.
    // Wrapped between words, never inside one.
    expect(code.className).toMatch(/whitespace-pre-wrap/);
    expect(code.className).not.toMatch(/break-/);
    const words = [...code.querySelectorAll("span")];
    expect(words.map((w) => w.textContent)).toContain("--project-root");
    // A word is a box of its own, and a flag never breaks inside.
    expect(words.every((w) => w.className === `inline-block max-w-full ${w.textContent?.startsWith("-") ? "whitespace-nowrap" : "[overflow-wrap:anywhere]"}`)).toBe(true);
    expect(within(block).getAllByRole("button")).toHaveLength(1);
    fireEvent.click(within(block).getByRole("button", { name: "Copy command" }));
    expect(copied).toHaveBeenCalledWith(lines.join("\n"));
    const off = screen.getByRole("group", { name: "To turn it off:" });
    expect(off.querySelector("code")!.textContent).toBe("orch judge off --project-root '/srv/app'");
  });

  it("does not say to set it up when it is already on", async () => {
    await openServer(onIt);
    expect(await screen.findByRole("group", { name: "To turn it off:" })).toBeTruthy();
    expect(screen.queryByText(/To turn it on/)).toBeNull();
    expect(screen.getByRole("group", { name: "To set it up again, run on the server:" })).toBeTruthy();
  });

  it("lets the person choose a service when nothing is configured there, and offers no turning off", async () => {
    await openServer({ destination: "", model: "", url: "", on: false, approved: false, key_set: false });
    expect(screen.getAllByRole("radio")).toHaveLength(4);
    expect(status1()).toBe("Off");
    expect(await screen.findByText((_, el) => el?.tagName === "CODE" && el.textContent!.startsWith("orch judge use openrouter "))).toBeTruthy();
    expect(screen.queryByRole("group", { name: "To turn it off:" })).toBeNull();
    fireEvent.click(card(/9router/));
    expect(await screen.findByText((_, el) => el?.tagName === "CODE" && el.textContent!.startsWith("orch judge use 9router --model 'openrouter/typesafe/jev-1.13' "))).toBeTruthy();
    const address = screen.getByRole("textbox", { name: "Address" });
    fireEvent.change(address, { target: { value: "http://10.0.0.2:20128" } });
    fireEvent.blur(address);
    await vi.waitFor(() => expect(win.commands).toHaveBeenLastCalledWith(remote, "9router", "openrouter/typesafe/jev-1.13", "http://10.0.0.2:20128"));
    expect(wrote()).toEqual([]);
  });

  it("says to update an older orch", async () => {
    now = state({ server: true, supported: false });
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
    const said = await screen.findByText(line);
    // Right under the header, not below the fold.
    expect(said.compareDocumentPosition(screen.getByRole("radiogroup")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(said.compareDocumentPosition(screen.getByText(/at the same time as the reviewer/)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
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

describe("a project the judge cannot run in", () => {
  const openConfig = vi.fn();
  const app = (over: Partial<ProjectTasks> = {}) => <JudgeSettings folders={[{ root: "/work/app", name: "app", project: { ...project, ...over } }]} root="/work/app" onOpenConfig={openConfig} />;
  const openOn = async (on = true) => {
    now = state({ destination: "openrouter", model: "typesafe/jev-1.16", on, approved: true, keys: { openrouter: true } });
    const view = render(app());
    await loaded();
    await act(async () => {});
    return view;
  };
  const box = () => screen.getByRole("group", { name: /will not run/ });
  const rows = () => within(box()).getAllByRole("listitem").map((li) => li.textContent);
  const VERIFY = "Verify before the pushorch runs the project's tests after each task.Open";
  const WORKTREE = "One worktree per taskEach task works in its own folder and branch, not in your project folder. This changes how orch works.Open";
  const button = (name: string) => screen.queryByRole("button", { name });

  it("is never plain On with checks off, and opens the place to turn them on", async () => {
    verify = "false";
    await openOn();
    expect(status1()).toContain("On, but it will not run");
    expect(box().querySelector("h3")?.textContent).toBe("On, but it will not run");
    expect(within(box()).getByText("This project is missing:")).toBeTruthy();
    expect(rows()).toEqual([VERIFY]);
    expect(within(box()).getByText("Verify before the push").className).toMatch(/font-semibold/);
    const open = button("Open Verify before the push")!;
    expect(open.textContent).toBe("Open");
    fireEvent.click(open);
    expect(openConfig).toHaveBeenCalledWith("/work/app", "verify.enabled");
    expect(wrote()).toEqual([]);
  });

  it("says so with one worktree per task off, and that it changes how orch works", async () => {
    worktree = "false";
    await openOn();
    expect(status1()).toContain("On, but it will not run");
    expect(rows()).toEqual([WORKTREE]);
    fireEvent.click(button("Open One worktree per task")!);
    expect(openConfig).toHaveBeenCalledWith("/work/app", "dispatch.worktree_mode");
    expect(wrote()).toEqual([]);
    expect(fetchFake.mock.calls.every(([, init]) => !init?.method)).toBe(true);
  });

  it("lists both, and says what would happen while it is off", async () => {
    verify = "false";
    worktree = "false";
    await openOn(false);
    expect(status1()).not.toContain("will not run");
    expect(box().querySelector("h3")?.textContent).toBe("If you turn it on, it will not run");
    expect(rows()).toEqual([VERIFY, WORKTREE]);
  });

  it("is On again once the project's settings are fixed", async () => {
    worktree = "false";
    const view = await openOn();
    expect(status1()).toContain("On, but it will not run");
    worktree = "true";
    view.rerender(app({ in_progress: 1 }));
    await vi.waitFor(() => expect(status1()).not.toContain("will not run"));
    expect(status1()).toContain("On");
    expect(screen.queryByRole("group", { name: /will not run/ })).toBeNull();
  });
});

describe("a narrow column", () => {
  it("lets the project's path break between its folders", async () => {
    await open();
    const path = screen.getByText("/work/app");
    expect(path.querySelectorAll("wbr").length).toBe(2);
    expect(path.textContent).toBe("/work/app");
    expect(path.className).not.toMatch(/break-all/);
  });
});
