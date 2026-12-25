import { t } from "./i18n";
import type { SettingsNotice } from "./models";
import type { ToastInput } from "./toasts";

// The settings file that did not load at this start (desktop/settingsfile.go):
// an error toast, which stays until dismissed, saying where the file is now,
// or that nothing is saved because it could not be moved.

export async function reportSettingsNotice(read: () => PromiseLike<SettingsNotice | null>, push: (input: ToastInput) => unknown): Promise<void> {
  const notice = await Promise.resolve(read()).catch(() => null);
  if (!notice?.path) return;
  const text = notice.movedTo ? t("settings.moved_aside", { path: notice.movedTo }) : t("settings.not_moved", { path: notice.path });
  push({ kind: "error", text, detail: notice.error });
}
