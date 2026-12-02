import { useEffect, useRef, useState } from "react";
import { Check, ChevronDown, LoaderCircle, Plus, Search, Shield, ShieldAlert } from "lucide-react";
import { ChatService } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { stateOf, type Conversation } from "../chat";
import { fmt, useT } from "../i18n";
import { contextRing, filterChoices, modeMenu, modelPill, SEARCH_AFTER, type ModeItem } from "../sessionOptions";

// The composer's controls for the agent's session, after Orca's composer:
// the model + effort pill, the permission-mode shield and the context ring.
// Each shows only what the agent reported (ChatService.State/Open and its
// updates); a change goes to the agent, and the view follows its answer
// (a "state" event), never the click.

const errorText = (err: unknown) => String((err as Error)?.message ?? err);

// A popover above its button that closes on a click elsewhere or Escape.
function usePopover() {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && (e.stopPropagation(), setOpen(false));
    window.addEventListener("mousedown", away);
    window.addEventListener("keydown", esc, true);
    return () => {
      window.removeEventListener("mousedown", away);
      window.removeEventListener("keydown", esc, true);
    };
  }, [open]);
  return { open, setOpen, ref };
}

const panel = "absolute bottom-full left-0 z-40 mb-2 rounded-xl border border-line-strong bg-sidebar p-1 text-[13px] shadow-xl shadow-black/40";
const pillButton = "flex max-w-56 items-center gap-1 rounded-full px-2 py-0.5 text-2xs text-muted-fg hover:bg-white/5 hover:text-fg aria-expanded:bg-white/10 aria-expanded:text-fg";

// "Opus 5.5 · High": the current model and effort. Its popover lists the
// models (searchable past 8) and, when the agent has an effort option, its
// levels — rebuilt from the agent's answer after each change, since the
// levels depend on the model. A model only a _meta names shows read-only.
export function ModelPill({ conversation, onError }: { conversation: Conversation; onError: (e: string) => void }) {
  const t = useT();
  const { open, setOpen, ref } = usePopover();
  const [query, setQuery] = useState("");
  const [pending, setPending] = useState("");
  const pill = modelPill(stateOf(conversation));
  useEffect(() => void (open || setQuery("")), [open]);
  if (!pill) return null;
  if (pill.readOnly)
    return (
      <span className="max-w-48 truncate px-1 font-mono text-2xs text-muted-fg" title={t("chat.composer.model_reported")}>
        {pill.label}
      </span>
    );
  const set = (category: string, value: string) => {
    setPending(`${category}:${value}`);
    ChatService.SetOption(conversation.id, category, value).then(
      () => setPending(""),
      (err) => (setPending(""), onError(errorText(err))),
    );
  };
  const models = pill.model?.options ?? [];
  const shown = models.length > SEARCH_AFTER ? filterChoices(models, query) : models;
  const current = (v: unknown) => (v == null ? "" : String(v));
  return (
    <div ref={ref} className="relative min-w-0">
      <button type="button" aria-label={t("chat.composer.model_effort")} title={t("chat.composer.model_effort")} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen((o) => !o)} className={pillButton}>
        <span className="truncate">{pill.label}</span>
        {pending ? <LoaderCircle className="size-3 shrink-0 animate-spin" /> : <ChevronDown className="size-3 shrink-0" />}
      </button>
      {open && (
        <div role="dialog" aria-label={t("chat.composer.model_effort")} className={`${panel} w-72`}>
          <div className="px-2 pt-1 pb-1.5 text-2xs text-muted-fg">{pill.model?.name || t("chat.composer.model")}</div>
          {models.length > SEARCH_AFTER && (
            <label className="mx-1 mb-1 flex items-center gap-1.5 rounded-md border border-line bg-bg px-2 py-1">
              <Search className="size-3 text-muted-fg" />
              <input autoFocus value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t("chat.composer.search_models")} aria-label={t("chat.composer.search_models")} className="w-full bg-transparent text-xs outline-none" />
            </label>
          )}
          <div role="listbox" aria-label={t("chat.composer.model")} className="max-h-64 overflow-y-auto">
            {shown.length === 0 && <div className="px-2 py-1.5 text-xs text-muted-fg">{t("chat.composer.no_models")}</div>}
            {shown.map((c) => {
              const selected = c.value === current(pill.model?.currentValue);
              return (
                <button
                  key={c.value}
                  type="button"
                  role="option"
                  aria-selected={selected}
                  disabled={!!pending}
                  onClick={() => !selected && set(pill.model!.category, c.value)}
                  className={`flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left hover:bg-white/10 disabled:opacity-60 ${selected ? "text-fg" : "text-fg/85"}`}
                >
                  <span className="mt-0.5 size-3.5 shrink-0">{pending === `${pill.model!.category}:${c.value}` ? <LoaderCircle className="size-3.5 animate-spin" /> : selected && <Check className="size-3.5 text-accent-soft" />}</span>
                  <span className="min-w-0">
                    <span className="block truncate">{c.name}</span>
                    {c.description && <span className="block truncate text-2xs text-muted-fg">{c.description}</span>}
                  </span>
                </button>
              );
            })}
          </div>
          {pill.effort && pill.effort.options.length > 0 && (
            <div className="mt-1 border-t border-line px-2 pt-2 pb-1.5">
              <div className="pb-1.5 text-2xs text-muted-fg">{pill.effort.name || t("chat.composer.effort")}</div>
              <div role="radiogroup" aria-label={t("chat.composer.effort")} className="flex flex-wrap gap-1">
                {pill.effort.options.map((c) => {
                  const selected = c.value === current(pill.effort?.currentValue);
                  return (
                    <button
                      key={c.value}
                      type="button"
                      role="radio"
                      aria-checked={selected}
                      title={c.description || c.name}
                      disabled={!!pending}
                      onClick={() => !selected && set(pill.effort!.category, c.value)}
                      className={`rounded-md px-2 py-0.5 text-2xs disabled:opacity-60 ${selected ? "bg-accent text-white" : "bg-muted/70 text-fg/85 hover:bg-muted"}`}
                    >
                      {c.name}
                    </button>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

// The permission-mode shield: exactly the modes the agent advertised (its
// mode option's choices, grouped as it grouped them, else session/new's
// modes). A mode that lifts the guards (bypass…, full-access) shows in a
// warning colour and asks before switching to it.
export function ModeShield({ conversation, onError }: { conversation: Conversation; onError: (e: string) => void }) {
  const t = useT();
  const { open, setOpen, ref } = usePopover();
  const [confirm, setConfirm] = useState<ModeItem | null>(null);
  const [pending, setPending] = useState("");
  useEffect(() => void (open || setConfirm(null)), [open]);
  const menu = modeMenu(stateOf(conversation));
  if (!menu) return null;
  const currentDangerous = menu.groups.some((g) => g.modes.some((m) => m.id === menu.current && m.dangerous));
  const label = t("chat.mode.current", { mode: menu.currentName || "—" });
  const switchTo = (m: ModeItem) => {
    setConfirm(null);
    setPending(m.id);
    ChatService.SetMode(conversation.id, m.id).then(
      () => (setPending(""), setOpen(false)),
      (err) => (setPending(""), onError(errorText(err))),
    );
  };
  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        aria-label={label}
        title={label}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className={`flex size-6 items-center justify-center rounded-full hover:bg-white/5 aria-expanded:bg-white/10 ${currentDangerous ? "text-amber-400" : "text-muted-fg hover:text-fg"}`}
      >
        {pending ? <LoaderCircle className="size-3.5 animate-spin" /> : currentDangerous ? <ShieldAlert className="size-3.5" /> : <Shield className="size-3.5" />}
      </button>
      {open && (
        <div role="dialog" aria-label={t("chat.mode.title")} className={`${panel} w-64`}>
          {confirm ? (
            <div className="p-2">
              <div className="flex items-center gap-1.5 font-medium text-amber-400">
                <ShieldAlert className="size-3.5" />
                {t("chat.mode.confirm_title", { mode: confirm.name })}
              </div>
              <p className="mt-1.5 text-xs text-muted-fg">{t("chat.mode.confirm_body")}</p>
              <div className="mt-3 flex justify-end gap-1.5 text-xs">
                <button type="button" autoFocus onClick={() => setConfirm(null)} className="rounded-md border border-line-strong px-2 py-0.5 hover:bg-white/5">
                  {t("common.cancel")}
                </button>
                <button type="button" onClick={() => switchTo(confirm)} className="rounded-md bg-amber-500 px-2 py-0.5 text-black hover:bg-amber-400">
                  {t("chat.mode.confirm")}
                </button>
              </div>
            </div>
          ) : (
            <>
              <div className="px-2 pt-1 pb-1.5 text-2xs text-muted-fg">{t("chat.mode.title")}</div>
              <div role="listbox" aria-label={t("chat.mode.title")} className="max-h-72 overflow-y-auto">
                {menu.groups.map((g, gi) => (
                  <div key={g.group ?? gi} role="group" aria-label={g.group}>
                    {g.group && <div className="px-2 pt-1.5 pb-0.5 text-2xs font-medium tracking-wide text-muted-fg/80 uppercase">{g.group}</div>}
                    {g.modes.map((m) => {
                      const selected = m.id === menu.current;
                      return (
                        <button
                          key={m.id}
                          type="button"
                          role="option"
                          aria-selected={selected}
                          disabled={!!pending}
                          onClick={() => (selected ? setOpen(false) : m.dangerous ? setConfirm(m) : switchTo(m))}
                          className={`flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left hover:bg-white/10 disabled:opacity-60 ${m.dangerous ? "text-amber-400" : selected ? "text-fg" : "text-fg/85"}`}
                        >
                          <span className="mt-0.5 size-3.5 shrink-0">{pending === m.id ? <LoaderCircle className="size-3.5 animate-spin" /> : selected && <Check className="size-3.5" />}</span>
                          <span className="min-w-0">
                            <span className="block truncate">{m.name}</span>
                            {(m.description || m.dangerous) && <span className={`block text-2xs ${m.dangerous ? "text-amber-400/80" : "text-muted-fg"}`}>{m.description || t("chat.mode.unsafe")}</span>}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                ))}
              </div>
            </>
          )}
        </div>
      )}
    </div>
  );
}

// The context window's use as a ring, once the agent reported its size;
// the tooltip has the tokens and the cost so far, when it reports one.
export function ContextRing({ conversation }: { conversation: Conversation }) {
  const t = useT();
  const ring = contextRing(conversation.usage);
  if (!ring) return null;
  const r = 6;
  const len = 2 * Math.PI * r;
  const lines = [t("chat.context.used", { used: fmt.number(ring.used, 0), size: fmt.number(ring.size, 0), percent: fmt.percent(ring.fraction) })];
  if (ring.cost) lines.push(t("chat.context.cost", { cost: ring.cost.currency === "USD" ? fmt.usd(ring.cost.amount) : `${fmt.number(ring.cost.amount, 4)} ${ring.cost.currency}`.trim() }));
  const tone = ring.fraction >= 0.9 ? "text-red-400" : ring.fraction >= 0.75 ? "text-amber-400" : "text-accent-soft";
  return (
    <span role="img" aria-label={lines.join(". ")} title={lines.join("\n")} className={`flex size-6 items-center justify-center ${tone}`}>
      <svg viewBox="0 0 16 16" className="size-4 -rotate-90">
        <circle cx="8" cy="8" r={r} fill="none" stroke="currentColor" strokeOpacity="0.2" strokeWidth="2" />
        <circle cx="8" cy="8" r={r} fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeDasharray={`${len * ring.fraction} ${len}`} />
      </svg>
    </span>
  );
}

// "+": pick images to attach, through the same checks as a paste or a drop;
// usable only when the agent takes images.
export function AttachButton({ allowed, reason, onFiles }: { allowed: boolean; reason: string; onFiles: (files: File[]) => void }) {
  const t = useT();
  const input = useRef<HTMLInputElement>(null);
  const label = allowed ? t("chat.composer.attach") : reason;
  return (
    <>
      <input
        ref={input}
        type="file"
        accept="image/png,image/jpeg,image/gif,image/webp"
        multiple
        hidden
        onChange={(e) => {
          const files = [...(e.target.files ?? [])];
          e.target.value = ""; // the same file can be picked again
          if (files.length) onFiles(files);
        }}
      />
      <button
        type="button"
        aria-label={label}
        title={label}
        disabled={!allowed}
        onClick={() => input.current?.click()}
        className="flex size-6 items-center justify-center rounded-full text-muted-fg hover:bg-white/5 hover:text-fg disabled:opacity-40 disabled:hover:bg-transparent disabled:hover:text-muted-fg"
      >
        <Plus className="size-4" />
      </button>
    </>
  );
}
