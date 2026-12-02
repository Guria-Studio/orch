import { useCallback, useEffect, useState } from "react";
import { Radio, RotateCw, X } from "lucide-react";
import { Browser, Tunnels } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Listener } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { sharedPort } from "../shares";
import { ShareDialog, SharingStrip, useShares, type ShareDialogState } from "./Shares";
import { errorText } from "../coded";
import { useT } from "../i18n";

// The browser tab before an address: the running servers that belong to this
// project, and the addresses visited. Both lists are read when this shows and
// when the refresh button is pressed; nothing polls.
export function BrowserStart({ root, onOpen }: { root: string; onOpen: (url: string) => void }) {
  const t = useT();
  const [servers, setServers] = useState<Listener[]>([]);
  const [recent, setRecent] = useState<string[]>([]);
  const [hidden, setHidden] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const { shares, refresh: refreshShares } = useShares();
  const [dialog, setDialog] = useState<ShareDialogState | null>(null);

  const load = useCallback(async () => {
    setBusy(true);
    setError("");
    void refreshShares();
    try {
      const st = await Browser.State();
      setRecent(st.recent ?? []);
      setHidden(st.hidden ?? []);
    } catch (err) {
      setError(errorText(err));
    }
    try {
      setServers(root ? ((await Browser.Listening(root)) ?? []) : []);
    } catch (err) {
      setServers([]);
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }, [root, refreshShares]);

  useEffect(() => {
    void load();
  }, [load]);

  const fail = (err: unknown) => setError(errorText(err));
  const mine = servers.filter((s) => s.matched);
  const shown = mine.filter((s) => !hidden.includes(s.url));
  const hiddenCount = mine.length - shown.length;
  const hide = (url: string) => {
    setHidden((h) => [url, ...h.filter((x) => x !== url)]);
    Browser.Hide(url).catch(fail);
  };
  const forget = (url: string) => {
    setRecent((r) => r.filter((x) => x !== url));
    Browser.Forget(url).catch(fail);
  };
  const unhide = () => {
    setHidden([]);
    Browser.ClearHidden().catch(fail);
  };
  const stopShare = (id: string) => {
    Tunnels.Stop(id).catch(fail).finally(() => void refreshShares());
  };
  // Share: nothing is exposed here. The backend hands back what will
  // happen and a one-time token, and only the dialog's confirm button uses it.
  const share = async (port: number) => {
    setError("");
    try {
      const cap = await Tunnels.Capability();
      if (!cap.available) return setDialog({ kind: "install", cap });
      setDialog({ kind: "confirm", facts: await Tunnels.PrepareShare(root, port) });
    } catch (err) {
      fail(err);
    }
  };

  const card = "group relative rounded-lg border border-line bg-card p-3 pr-8 text-left hover:border-line-strong hover:bg-white/5";
  const corner = "absolute right-1.5 top-1.5 flex size-5 items-center justify-center rounded text-muted-fg opacity-0 hover:bg-white/10 hover:text-fg focus:opacity-100 group-hover:opacity-100";
  const title = "mb-2 text-[11px] font-medium uppercase tracking-wide text-muted-fg";

  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-6">
      <div className="mx-auto max-w-2xl space-y-6">
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-medium">{t("browser.title")}</h2>
          <button type="button" aria-label={t("common.refresh")} title={t("common.refresh")} disabled={busy} onClick={() => void load()} className="flex size-6 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg disabled:opacity-40">
            <RotateCw className={`size-3.5 ${busy ? "animate-spin" : ""}`} />
          </button>
        </div>
        {error && <p className="text-xs text-red-400">{error}</p>}

        <SharingStrip shares={shares} onStop={stopShare} onError={setError} />

        <section>
          <h3 className={title}>{t("browser.start.workspace")}</h3>
          {shown.length ? (
            <ul className="grid gap-2 sm:grid-cols-2">
              {shown.map((s) => (
                <li key={s.url} className="relative">
                  <div className={card}>
                    <button type="button" className="block w-full text-left" onClick={() => onOpen(s.url)}>
                      <span className="block font-mono text-[13px]">localhost:{s.port}</span>
                      <span className="block truncate text-xs text-muted-fg">{s.process}</span>
                    </button>
                    {sharedPort(shares, s.port) ? (
                      <span className="mt-2 flex items-center gap-1 text-2xs font-medium text-red-300">
                        <span className="size-1.5 rounded-full bg-red-400" /> {t("browser.start.shared")}
                      </span>
                    ) : (
                      <button type="button" onClick={() => void share(s.port)} className="mt-2 flex items-center gap-1 rounded border border-line-strong px-2 py-0.5 text-2xs text-muted-fg hover:bg-white/10 hover:text-fg">
                        <Radio className="size-3" /> {t("browser.start.share")}
                      </button>
                    )}
                    <button type="button" aria-label={t("browser.start.remove", { url: s.url })} title={t("browser.start.remove_server")} className={corner} onClick={() => hide(s.url)}>
                      <X className="size-3" />
                    </button>
                  </div>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-xs text-muted-fg">{t("browser.start.no_servers")}</p>
          )}
          {hiddenCount > 0 && (
            <button type="button" onClick={unhide} className="mt-2 text-xs text-muted-fg underline hover:text-fg">
              {t("browser.start.show_hidden", { count: hiddenCount })}
            </button>
          )}
        </section>

        <section>
          <h3 className={title}>{t("browser.start.recent")}</h3>
          {recent.length ? (
            <ul className="grid gap-2 sm:grid-cols-2">
              {recent.map((u) => (
                <li key={u}>
                  <div className={card}>
                    <button type="button" className="block w-full text-left" onClick={() => onOpen(u)}>
                      <span className="block truncate font-mono text-[13px]">{u.replace(/^https?:\/\//, "")}</span>
                    </button>
                    <button type="button" aria-label={t("browser.start.remove", { url: u })} title={t("browser.start.remove_recent")} className={corner} onClick={() => forget(u)}>
                      <X className="size-3" />
                    </button>
                  </div>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-xs text-muted-fg">{t("browser.start.no_recent")}</p>
          )}
        </section>
      </div>
      {dialog && <ShareDialog state={dialog} shares={shares} onClose={() => setDialog(null)} onChanged={() => void refreshShares()} onStop={stopShare} />}
    </div>
  );
}
