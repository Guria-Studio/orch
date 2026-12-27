import type { ReactNode } from "react";

export const button = "h-8 shrink-0 rounded-md border border-line-strong px-3 text-[13px] hover:bg-white/8 disabled:opacity-40";

// The one thing a box asks for, and what is better not pressed by the way.
const TONES = {
  normal: button,
  primary: "h-8 shrink-0 rounded-md border border-transparent bg-accent px-3 text-[13px] font-medium text-white hover:bg-accent/90 disabled:opacity-40",
  quiet: "h-8 shrink-0 rounded-md px-2 text-xs text-muted-fg hover:bg-white/8 hover:text-fg disabled:opacity-40",
};

// A button that does something for the person takes one deliberate press: not
// the second click of a double click, and not a key held down.
export function Press({ disabled, tone = "normal", onPress, children }: { disabled?: boolean; tone?: keyof typeof TONES; onPress: () => void; children: ReactNode }) {
  return (
    <button type="button" disabled={disabled} onClick={(e) => e.detail < 2 && onPress()} onKeyDown={(e) => e.repeat && e.preventDefault()} className={`${TONES[tone]} min-w-28 self-start`}>
      {children}
    </button>
  );
}
