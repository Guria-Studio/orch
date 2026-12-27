import { Clipboard } from "@wailsio/runtime";
import { t } from "./i18n";
import { toast } from "./toasts";

/** Puts text on the clipboard: the Wails one, else the web view's. */
export async function copyText(text: string): Promise<void> {
  try {
    await Clipboard.SetText(text);
  } catch {
    await navigator.clipboard.writeText(text);
  }
}

/** copyText for a copy the person asked for: false, and a toast, when it did not happen. */
export async function copyOrSay(text: string): Promise<boolean> {
  try {
    await copyText(text);
    return true;
  } catch {
    toast("error", t("common.copy_failed"));
    return false;
  }
}
