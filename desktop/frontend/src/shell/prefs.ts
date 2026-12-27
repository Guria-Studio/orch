import { useCallback, useEffect, useState } from "react";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Prefs } from "../models";
import { applyConfirmPrefs } from "../confirmPrefs";
import { applyLanguagePref } from "../i18n";

// What the window needs from Settings at startup, without Settings itself
// (loaded lazily, App.tsx): the sections' ids and the preferences.

export type Section = "general" | "folders" | "servers" | "language" | "agents" | "personal" | "judge" | "usage" | "statusbar" | "terminal" | "notifications" | "about" | "shortcuts";

// The window's preferences (desktop.json, through the Go side), read once
// and again after each save.
export function usePrefs() {
  const [prefs, setPrefs] = useState<Prefs>({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] });
  // The saved language applies as soon as the prefs arrive (the cast keeps
  // this compiling before the bindings carry Prefs.language).
  const reload = useCallback(
    () =>
      Projects.Prefs().then((p) => {
        setPrefs(p);
        applyLanguagePref((p as { language?: string }).language);
        applyConfirmPrefs(p);
      }, () => {}),
    [],
  );
  useEffect(() => void reload(), [reload]);
  return { prefs, reload };
}
