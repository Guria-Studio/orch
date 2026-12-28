import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { createRoot } from "react-dom/client";
import { useT } from "../../i18n";
import type { Resolution, TransferConflict } from "../../fileTransfer";

// The body of the conflict dialog (docs/arch/007 C14), loaded with import() on
// the first clash (D21) so it stays out of the main entry. `showConflictDialog`
// mounts it in its own root and resolves with one answer per conflict; the
// component only decides, the root and the focus hand-back live here too.

const FOCUSABLE = "button:not([disabled]), input:not([disabled])";

// A folder ends in "/" so the name says what it is without a colour or an icon.
const label = (rel: string, dir: boolean) => (dir ? `${rel}/` : rel);
const baseName = (rel: string) => rel.slice(rel.lastIndexOf("/") + 1);

export function ConflictDialogView({ conflicts, remote, onDone }: { conflicts: TransferConflict[]; remote: boolean; onDone: (answers: Record<string, Resolution>) => void }) {
  const t = useT();
  const id = useId();
  const [index, setIndex] = useState(0);
  const [all, setAll] = useState(false);
  const answers = useRef<Record<string, Resolution>>({});
  const root = useRef<HTMLDivElement>(null);
  const keepBoth = useRef<HTMLButtonElement>(null);
  const done = useRef(false);

  const finish = (rest: Resolution) => {
    if (done.current) return;
    done.current = true;
    for (const c of conflicts) answers.current[c.item] ??= rest;
    onDone(answers.current);
  };

  // Keep both is where the focus lands on every conflict, the safe answer; a
  // layout effect so it is focused as soon as the dialog is committed.
  useLayoutEffect(() => keepBoth.current?.focus(), [index]);

  const c = conflicts[index];
  if (!c) return null;
  const more = index < conflicts.length - 1;

  const answer = (r: Resolution) => {
    answers.current[c.item] = r;
    if (more && !all) setIndex(index + 1);
    else finish(r);
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      finish("skip");
    } else if (e.key === "Tab") {
      const els = Array.from(root.current?.querySelectorAll<HTMLElement>(FOCUSABLE) ?? []);
      if (els.length === 0) return;
      const first = els[0];
      const last = els[els.length - 1];
      if (e.shiftKey && document.activeElement === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    }
  };

  const btn = "rounded border border-line-strong px-2 py-1 hover:bg-white/8";
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50">
      <div ref={root} role="alertdialog" aria-modal="true" aria-labelledby={`${id}-title ${id}-incoming`} onKeyDown={onKeyDown} className="flex w-96 max-w-[90vw] flex-col gap-2 rounded-md border border-line-strong bg-card p-3 text-xs shadow-lg">
        <span id={`${id}-title`} className="text-sm font-medium">
          {t("files.conflict.title", { name: baseName(c.existing) })}
        </span>
        <span id={`${id}-incoming`}>{t("files.conflict.incoming", { name: label(c.item, c.itemDir) })}</span>
        <span className="[overflow-wrap:anywhere]">{t("files.conflict.existing", { name: label(c.existing, c.existingDir) })}</span>
        {more && (
          <label className="flex items-center gap-1.5">
            <input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} />
            {t("files.conflict.apply_all")}
          </label>
        )}
        <span className="flex justify-end gap-2">
          <button ref={keepBoth} type="button" className={btn} onClick={() => answer("keep_both")}>
            {t("files.conflict.keep_both")}
          </button>
          {!remote && (
            <button type="button" className={btn} onClick={() => answer("replace")}>
              {t("files.conflict.replace")}
            </button>
          )}
          <button type="button" className={btn} onClick={() => answer("skip")}>
            {t("files.conflict.skip")}
          </button>
        </span>
      </div>
    </div>
  );
}

// Mounts the dialog and resolves once it has answered every conflict. The
// element that had the focus (the tree row) gets it back when the dialog goes.
export function showConflictDialog(conflicts: TransferConflict[], remote: boolean): Promise<Record<string, Resolution>> {
  return new Promise((resolve) => {
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const host = document.createElement("div");
    document.body.appendChild(host);
    const reactRoot = createRoot(host);
    reactRoot.render(
      <ConflictDialogView
        conflicts={conflicts}
        remote={remote}
        onDone={(answers) => {
          reactRoot.unmount();
          host.remove();
          opener?.focus();
          resolve(answers);
        }}
      />,
    );
  });
}
