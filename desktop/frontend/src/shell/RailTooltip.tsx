import { useCallback, useEffect, useId, useRef, useState, type FocusEvent, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Kbd } from "./bits";

// How long the pointer rests on a button before its tooltip shows. Keyboard
// focus shows it at once.
export const TOOLTIP_DELAY_MS = 300;

// Gap between the button's right edge and the tooltip.
const OFFSET = 8;

export type TipTriggerProps = {
  ref: (el: HTMLElement | null) => void;
  "aria-describedby": string | undefined;
  onPointerEnter: () => void;
  onPointerLeave: () => void;
  onPointerDown: () => void;
  onFocus: (e: FocusEvent<HTMLElement>) => void;
  onBlur: () => void;
  onKeyDown: (e: KeyboardEvent<HTMLElement>) => void;
  onClick: () => void;
};

type Props = {
  label: string;
  shortcut?: string;
  // Receives the props to spread on the one element the tooltip describes.
  children: (trigger: TipTriggerProps) => ReactNode;
};

// A hover/focus tooltip drawn to the right of its trigger, in a portal so the
// panel beside the rail never clips it. usePopover is a click popover; this is
// the other thing.
export function RailTooltip({ label, shortcut, children }: Props) {
  const id = useId();
  const trigger = useRef<HTMLElement | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  // A mouse press focuses the button too; that focus must not show the tooltip.
  const pressed = useRef(false);
  const [at, setAt] = useState<{ left: number; top: number } | null>(null);

  const clear = () => {
    if (timer.current !== null) clearTimeout(timer.current);
    timer.current = null;
  };
  const hide = useCallback(() => {
    clear();
    setAt(null);
  }, []);
  const show = useCallback(() => {
    clear();
    const r = trigger.current?.getBoundingClientRect();
    setAt({ left: (r?.right ?? 0) + OFFSET, top: (r?.top ?? 0) + (r?.height ?? 0) / 2 });
  }, []);

  useEffect(() => clear, []);

  const shown = at !== null;
  useEffect(() => {
    if (!shown) return;
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key === "Escape") hide();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [shown, hide]);

  const props: TipTriggerProps = {
    ref: (el) => {
      trigger.current = el;
    },
    "aria-describedby": shown ? id : undefined,
    onPointerEnter: () => {
      clear();
      timer.current = setTimeout(show, TOOLTIP_DELAY_MS);
    },
    onPointerLeave: hide,
    onPointerDown: () => {
      pressed.current = true;
    },
    onFocus: () => {
      if (pressed.current) return;
      show();
    },
    onBlur: () => {
      pressed.current = false;
      hide();
    },
    onKeyDown: (e) => {
      if (e.key === "Escape") hide();
    },
    onClick: () => {
      pressed.current = false;
      hide();
    },
  };

  return (
    <>
      {children(props)}
      {at &&
        createPortal(
          <div
            role="tooltip"
            id={id}
            style={{ position: "fixed", left: at.left, top: at.top, transform: "translateY(-50%)" }}
            className="pointer-events-none z-50 flex items-center gap-2 whitespace-nowrap rounded-md border border-line-strong bg-card px-2 py-1 text-xs text-foreground shadow-md"
          >
            <span>{label}</span>
            {shortcut && <Kbd>{shortcut}</Kbd>}
          </div>,
          document.body,
        )}
    </>
  );
}
