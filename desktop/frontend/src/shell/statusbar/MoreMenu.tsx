import { useEffect, useRef, type ReactNode } from "react";
import { MoreHorizontal } from "lucide-react";
import { useT } from "../../i18n";
import { usePopover } from "../usePopover";

const BUTTON = "flex shrink-0 items-center rounded px-1 py-0.5 whitespace-nowrap hover:bg-white/[0.06] hover:text-fg";

// The "More" button as drawn, with no behaviour: the measuring row uses it to
// learn its width.
export function MoreLabel() {
  const t = useT();
  return (
    <span className={BUTTON}>
      <MoreHorizontal className="size-3.5" aria-hidden />
      <span className="sr-only">{t("statusbar.more")}</span>
    </span>
  );
}

// Where the items a narrow window pushed out of the footer go. Each one is the
// same node the footer would have drawn, so it stays activatable; Escape closes
// the menu and the focus goes back to the button.
export function MoreMenu({ items }: { items: { slot: string; node: ReactNode }[] }) {
  const t = useT();
  const { open, setOpen, ref } = usePopover();
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLUListElement>(null);
  const wasOpen = useRef(false);
  const picked = useRef(false);

  useEffect(() => {
    if (open) menu.current?.querySelector<HTMLElement>("button, a[href], [tabindex='0']")?.focus();
    else if (wasOpen.current && !picked.current) button.current?.focus();
    wasOpen.current = open;
    picked.current = false;
  }, [open]);

  if (items.length === 0) return null;
  return (
    <div ref={ref} className="relative shrink-0">
      <button type="button" ref={button} aria-label={t("statusbar.more")} title={t("statusbar.more")} aria-haspopup="true" aria-expanded={open} onClick={() => setOpen(!open)} className={BUTTON}>
        <MoreHorizontal className="size-3.5" aria-hidden />
      </button>
      {open && (
        <ul
          ref={menu}
          role="group"
          aria-label={t("statusbar.more")}
          onClick={(e) => {
            // An item that does something closes the menu; the focus is its business then.
            if ((e.target as HTMLElement).closest("button, a[href]")) {
              picked.current = true;
              setOpen(false);
            }
          }}
          className="absolute bottom-full right-0 z-50 mb-1 flex min-w-40 flex-col gap-0.5 rounded-md border border-line-strong bg-card p-1 text-xs shadow-md"
        >
          {items.map(({ slot, node }) => (
            <li key={slot} className="flex items-center gap-4 whitespace-nowrap px-2 py-1">
              {node}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
