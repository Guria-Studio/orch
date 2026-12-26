import type { ReactNode } from "react";

export const button = "h-8 shrink-0 rounded-md border border-line-strong px-3 text-[13px] hover:bg-white/8 disabled:opacity-40";

// A button that does something for the person takes one deliberate press: not
// the second click of a double click, and not a key held down.
export function Press({ disabled, onPress, children }: { disabled?: boolean; onPress: () => void; children: ReactNode }) {
  return (
    <button type="button" disabled={disabled} onClick={(e) => e.detail < 2 && onPress()} onKeyDown={(e) => e.repeat && e.preventDefault()} className={`${button} min-w-28 self-start`}>
      {children}
    </button>
  );
}
