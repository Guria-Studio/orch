// The agent picker's logic, kept apart from its markup so it can be tested:
// which agents show, the search, the keys, and the models and efforts a past
// session offered.

// One agent the Go side found on this machine (ChatService.ConnectedAgents).
export type PickerAgent = {
  id: string;
  name: string;
  cli: string;
  via: string;
  launch: string;
  chatError: string;
  terminal: boolean;
};

// The Settings page opens on its Agents section on this window event.
export const OPEN_AGENT_SETTINGS_EVENT = "orch:open-agent-settings";

// An agent the picker can start something with: a chat (ACP) or a terminal.
export function usable(a: PickerAgent): boolean {
  return a.terminal || !a.chatError;
}

// The usable agents matching every word of q in their name, id or CLI.
export function filterAgents(agents: PickerAgent[], q: string): PickerAgent[] {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  return agents.filter((a) => {
    if (!usable(a)) return false;
    const hay = `${a.name} ${a.id} ${a.cli}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}

export type PickerState = { active: number; count: number; open: boolean; details: boolean };
export type PickerResult = { active: number; open: boolean; handled: boolean; action?: "chat" | "terminal" | "close" };

// What a key does in the picker: the arrows (and Home/End) move, → and ←
// open and close the submenu (only when it has something to show), Enter
// starts a chat, ⌘Enter a terminal, Escape closes the submenu then the menu.
// Any other key is the search box's.
export function pickerKey(e: { key: string; meta?: boolean }, s: PickerState): PickerResult {
  const same = { active: s.active, open: s.open, handled: true };
  if (e.key === "Escape") return s.open ? { ...same, open: false } : { ...same, action: "close" };
  if (s.count === 0) return { ...same, handled: ["ArrowDown", "ArrowUp", "Home", "End", "Enter", "ArrowRight", "ArrowLeft"].includes(e.key) };
  const move = (active: number) => ({ active, open: false, handled: true });
  switch (e.key) {
    case "ArrowDown":
      return move((s.active + 1) % s.count);
    case "ArrowUp":
      return move((s.active - 1 + s.count) % s.count);
    case "Home":
      return move(0);
    case "End":
      return move(s.count - 1);
    case "ArrowRight":
      return { ...same, open: s.details };
    case "ArrowLeft":
      return { ...same, open: false };
    case "Enter":
      return { ...same, action: e.meta ? "terminal" : "chat" };
  }
  return { ...same, handled: false };
}

// "<id>[/<model>]", as ChatService.Open takes it: split at the first slash
// (a model id may hold slashes) and joined back.
export function splitSpec(spec: string): { id: string; model: string } {
  const t = spec.trim();
  const i = t.indexOf("/");
  return i < 0 ? { id: t, model: "" } : { id: t.slice(0, i), model: t.slice(i + 1) };
}
export function specFor(id: string, model: string): string {
  return model ? `${id}/${model}` : id;
}

// The row of the default agent (its model aside), else the first.
export function defaultIndex(agents: PickerAgent[], defaultSpec: string): number {
  const { id } = splitSpec(defaultSpec);
  return Math.max(0, agents.findIndex((a) => a.id === id));
}

// A session's config option as ChatService reports it.
export type Option = { category: string; currentValue: unknown; options?: { value: string; name: string }[] | null };
export type Choice = { value: string; name: string };

// The models and efforts a session with an agent offered, kept (in this
// browser only, no secret in it) so the picker can show them before the next
// session starts. ACP reports them only once a session is open.
export type LastKnown = { at: number; models: Choice[]; efforts: Choice[] };

const choices = (opts: Option[], category: string): Choice[] => {
  const list = opts.find((o) => o.category === category)?.options ?? [];
  return list.length >= 2 ? list.map((o) => ({ value: o.value, name: o.name })) : [];
};

export function lastKnownFrom(opts: Option[], at: number): LastKnown | null {
  const models = choices(opts, "model");
  const efforts = choices(opts, "thought_level");
  return models.length || efforts.length ? { at, models, efforts } : null;
}

const isChoices = (v: unknown): v is Choice[] =>
  Array.isArray(v) && v.every((c) => c && typeof c === "object" && typeof (c as Choice).value === "string" && typeof (c as Choice).name === "string");

export function parseLastKnown(raw: string | null): LastKnown | null {
  if (!raw) return null;
  try {
    const v = JSON.parse(raw) as Partial<LastKnown>;
    if (typeof v?.at !== "number" || !isChoices(v.models) || !isChoices(v.efforts)) return null;
    return { at: v.at, models: v.models, efforts: v.efforts };
  } catch {
    return null;
  }
}

const storageKey = (id: string) => `orch.agentOptions.${id}`;

export function rememberOptions(agentId: string, opts: Option[]) {
  const rec = lastKnownFrom(opts, Date.now());
  if (!agentId || !rec) return;
  try {
    localStorage.setItem(storageKey(agentId), JSON.stringify(rec));
  } catch {
    // a convenience: the picker then shows no submenu
  }
}

export function lastKnownOptions(agentId: string): LastKnown | null {
  try {
    return parseLastKnown(localStorage.getItem(storageKey(agentId)));
  } catch {
    return null;
  }
}

/**
 * Where a submenu goes beside its menu, in window coordinates: the side asked
 * for, else the other, else over the menu; always whole inside the window, and
 * no taller than it.
 */
export function placeBeside(menu: { left: number; right: number; top: number }, size: { width: number; height: number }, view: { width: number; height: number }, side: "left" | "right") {
  const gap = 8;
  const max = view.width - gap - size.width;
  const at = { right: menu.right + gap, left: menu.left - gap - size.width };
  const fits = (x: number) => x >= gap && x <= max;
  const other = side === "right" ? "left" : "right";
  const x = fits(at[side]) ? at[side] : fits(at[other]) ? at[other] : at[side];
  const maxHeight = view.height - 2 * gap;
  return {
    left: Math.max(gap, Math.min(x, max)),
    top: Math.max(gap, Math.min(menu.top, view.height - gap - Math.min(size.height, maxHeight))),
    maxHeight,
  };
}
