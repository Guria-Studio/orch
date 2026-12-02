import { useState, type ReactNode } from "react";
import { Network } from "lucide-react";
import { Vault } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { openVault } from "../vault";
import { useT } from "../i18n";

// A [[Title]] in an agent's message, as a chip that opens that note in the
// vault tab (after the Onboard NSD site's citation chip,
// github.com/Condor-Martech/onboard-nsd, src/components/citation-chip.tsx,
// used with its owners' permission). The title is matched to a note by the
// Go side (exact, ignoring case, accents and spacing): one match opens that
// note and makes its node pulse; none or several open the vault with the
// title searched. A failed lookup is the same search, never an error.
export function CitationChip({ title, children }: { title: string; children: ReactNode }) {
  const t = useT();
  const [busy, setBusy] = useState(false);
  const open = async () => {
    setBusy(true);
    try {
      const ids = (await Vault.MatchNote(title)) ?? [];
      if (ids.length === 1) openVault({ focus: [ids[0]], note: ids[0] });
      else openVault({ query: title });
    } catch {
      openVault({ query: title });
    } finally {
      setBusy(false);
    }
  };
  return (
    <button
      type="button"
      onClick={() => void open()}
      aria-busy={busy}
      title={t("chat.citation.open", { title })}
      className="mx-0.5 inline-flex max-w-full cursor-pointer items-center gap-1 rounded-md border border-accent/30 bg-accent/10 px-1.5 align-baseline text-[0.92em] font-medium text-accent-soft not-prose hover:border-accent/60 hover:bg-accent/20"
    >
      <Network className="size-3 shrink-0" aria-hidden />
      <span className="truncate">{children}</span>
    </button>
  );
}
