import { Clipboard } from "@wailsio/runtime";

/** Puts text on the clipboard: the Wails one, else the web view's. */
export async function copyText(text: string): Promise<void> {
  try {
    await Clipboard.SetText(text);
  } catch {
    await navigator.clipboard.writeText(text);
  }
}
