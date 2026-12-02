// A conversation's session state as the agent reports it over ACP: its
// config options (model, thought_level, mode…), the modes it advertised, the
// context window's use and the model a _meta names. Everything here is read
// from the agent's answers — ChatService.State/Open and the "update" events
// (config_option_update, current_mode_update, usage_update) — never guessed.

// One value an option offers; group is the name of the group it came in
// (codex-acp groups its modes).
export type Choice = { value: string; name: string; description?: string; group?: string };

// A config option with its choices flattened: `options` keeps the shape the
// agent picker's last-known record reads.
export type SessionOption = { id: string; name: string; description?: string; category: string; type?: string; currentValue: unknown; options: Choice[] };

export type Mode = { id: string; name: string; description?: string };
export type Modes = { currentModeId: string; availableModes: Mode[] };
export type Usage = { used: number; size: number; cost?: { amount: number; currency: string } };
export type SessionState = { options: SessionOption[]; modes?: Modes; usage?: Usage; model?: string };

const str = (v: unknown): string => (typeof v === "string" ? v : "");
const isObj = (v: unknown): v is Record<string, any> => !!v && typeof v === "object" && !Array.isArray(v);

// The choices of an option's raw list: flat {value, name, description}
// entries, or groups {group, name, options}, flattened in order.
export function flattenChoices(raw: unknown, group?: string): Choice[] {
  if (!Array.isArray(raw)) return [];
  const out: Choice[] = [];
  for (const e of raw) {
    if (!isObj(e)) continue;
    if (Array.isArray(e.options)) {
      out.push(...flattenChoices(e.options, str(e.name) || str(e.group) || undefined));
      continue;
    }
    const value = str(e.value);
    if (!value) continue;
    const c: Choice = { value, name: str(e.name) || value };
    if (str(e.description)) c.description = e.description;
    if (group) c.group = group;
    out.push(c);
  }
  return out;
}

function normalizeOption(raw: unknown): SessionOption | null {
  if (!isObj(raw) || !str(raw.category) && !str(raw.id)) return null;
  const o: SessionOption = { id: str(raw.id), name: str(raw.name), category: str(raw.category), currentValue: raw.currentValue ?? null, options: flattenChoices(raw.options) };
  if (str(raw.description)) o.description = raw.description;
  if (str(raw.type)) o.type = raw.type;
  return o;
}

export function normalizeOptions(raw: unknown): SessionOption[] {
  return Array.isArray(raw) ? raw.map(normalizeOption).filter((o): o is SessionOption => !!o) : [];
}

function normalizeModes(raw: unknown): Modes | undefined {
  if (!isObj(raw) || !Array.isArray(raw.availableModes)) return undefined;
  const availableModes = raw.availableModes
    .filter((m: unknown) => isObj(m) && str(m.id))
    .map((m: Record<string, unknown>) => {
      const mode: Mode = { id: str(m.id), name: str(m.name) || str(m.id) };
      if (str(m.description)) mode.description = str(m.description);
      return mode;
    });
  return { currentModeId: str(raw.currentModeId), availableModes };
}

function normalizeUsage(raw: unknown): Usage | undefined {
  if (!isObj(raw)) return undefined;
  const u: Usage = { used: Number(raw.used) || 0, size: Number(raw.size) || 0 };
  if (isObj(raw.cost) && Number.isFinite(Number(raw.cost.amount))) u.cost = { amount: Number(raw.cost.amount), currency: str(raw.cost.currency) };
  return u;
}

// The model a _meta names (claude-agent-acp's "_claude/model": an id, or an
// object with one).
function metaModel(meta: unknown): string {
  if (!isObj(meta)) return "";
  const m = meta["_claude/model"];
  if (typeof m === "string") return m;
  return isObj(m) ? str(m.name) || str(m.id) || str(m.model) : "";
}

// ChatService.State's (or Opened's) options, modes, usage and model.
export function normalizeState(raw: unknown): SessionState {
  if (!isObj(raw)) return { options: [] };
  const st: SessionState = { options: normalizeOptions(raw.options) };
  const modes = normalizeModes(raw.modes);
  if (modes) st.modes = modes;
  const usage = normalizeUsage(raw.usage);
  if (usage) st.usage = usage;
  if (str(raw.model)) st.model = raw.model;
  return st;
}

const withCurrent = (opts: SessionOption[], category: string, value: string) => opts.map((o) => (o.category === category ? { ...o, currentValue: value } : o));

// st after one session/update (its `update` object), or null when the update
// changes none of it.
export function applyStateUpdate(st: SessionState, u: any): SessionState | null {
  if (!isObj(u)) return null;
  let next: SessionState | null = null;
  const model = metaModel(u._meta);
  if (model && model !== st.model) next = { ...st, model };
  const base = next ?? st;
  switch (u.sessionUpdate) {
    case "config_option_update":
      return { ...base, options: normalizeOptions(u.configOptions) };
    case "current_mode_update": {
      const id = str(u.currentModeId);
      if (!id) return next;
      return { ...base, options: withCurrent(base.options, "mode", id), ...(base.modes ? { modes: { ...base.modes, currentModeId: id } } : {}) };
    }
    case "usage_update":
      return { ...base, usage: normalizeUsage(u) };
  }
  return next;
}

export const optionOf = (st: SessionState, category: string) => st.options.find((o) => o.category === category);

// The name of the option's current value, else the value itself.
export function currentName(o: SessionOption): string {
  const v = o.currentValue == null ? "" : String(o.currentValue);
  return o.options.find((c) => c.value === v)?.name || v;
}

// The composer's model pill: "Opus 5.5 · High" from the model and effort
// options; a model only a _meta names shows read-only; neither, no pill.
export type Pill = { label: string; readOnly: boolean; model?: SessionOption; effort?: SessionOption };
export function modelPill(st: SessionState): Pill | null {
  const model = optionOf(st, "model");
  const effort = optionOf(st, "thought_level");
  if (!model) return st.model ? { label: st.model, readOnly: true } : null;
  const label = [currentName(model), effort ? currentName(effort) : ""].filter(Boolean).join(" · ");
  const pill: Pill = { label: label || st.model || model.name, readOnly: false, model };
  if (effort) pill.effort = effort;
  return pill;
}

// The model list's search (shown when there are more than 8).
export const SEARCH_AFTER = 8;
export function filterChoices(choices: Choice[], query: string): Choice[] {
  const q = query.trim().toLowerCase();
  if (!q) return choices;
  return choices.filter((c) => c.name.toLowerCase().includes(q) || c.value.toLowerCase().includes(q) || c.description?.toLowerCase().includes(q));
}

// A mode that lifts every guard: shown in a warning colour, switched to only
// after a confirmation.
export const isDangerousMode = (id: string) => /bypass|full-access/i.test(id);

export type ModeItem = { id: string; name: string; description?: string; dangerous: boolean };
export type ModeMenu = { current: string; currentName: string; groups: { group?: string; modes: ModeItem[] }[] };

// The shield's menu: exactly the modes the agent advertised — its mode
// option's choices (grouped as it grouped them), else session/new's modes —
// or null when it has neither.
export function modeMenu(st: SessionState): ModeMenu | null {
  const opt = optionOf(st, "mode");
  const items: (ModeItem & { group?: string })[] = opt
    ? opt.options.map((c) => ({ id: c.value, name: c.name, ...(c.description ? { description: c.description } : {}), dangerous: isDangerousMode(c.value), ...(c.group ? { group: c.group } : {}) }))
    : (st.modes?.availableModes ?? []).map((m) => ({ id: m.id, name: m.name, ...(m.description ? { description: m.description } : {}), dangerous: isDangerousMode(m.id) }));
  if (!items.length) return null;
  const current = opt ? (opt.currentValue == null ? "" : String(opt.currentValue)) : st.modes?.currentModeId ?? "";
  const groups: ModeMenu["groups"] = [];
  for (const { group, ...m } of items) {
    const last = groups[groups.length - 1];
    if (last && last.group === group) last.modes.push(m);
    else groups.push(group ? { group, modes: [m] } : { modes: [m] });
  }
  return { current, currentName: items.find((m) => m.id === current)?.name || current, groups };
}

// The context ring: the window's use, once a usage_update gave its size.
export type Ring = { fraction: number; used: number; size: number; cost?: { amount: number; currency: string } };
export function contextRing(u: Usage | undefined): Ring | null {
  if (!u || !(u.size > 0)) return null;
  const r: Ring = { fraction: Math.min(1, Math.max(0, u.used / u.size)), used: u.used, size: u.size };
  if (u.cost) r.cost = u.cost;
  return r;
}

// What the footer calls the folder: the repository's main checkout or a
// linked worktree (Files.Checkout), else nothing.
export type CheckoutInfo = { branch: string; repo: boolean; worktree: boolean };
export function checkoutKind(c: CheckoutInfo | null | undefined): "main" | "worktree" | null {
  if (!c?.repo) return null;
  return c.worktree ? "worktree" : "main";
}
