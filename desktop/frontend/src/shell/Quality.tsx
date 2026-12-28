import { useState } from "react";
import { FlaskConical, GitPullRequest, PackageCheck, ShieldCheck } from "lucide-react";
import type { Workspace } from "../api";
import { useT, type MessageKey } from "../i18n";
import "../i18n/packages";
import { CIView, ReviewView } from "./Delivery";
import { Packages } from "./Packages";
import { TestsView } from "./TestsView";
import { Empty } from "./Tasks";

type Tab = "ci" | "review" | "packages" | "tests";

const tabs: { id: Tab; label: MessageKey; icon: typeof GitPullRequest }[] = [
  { id: "ci", label: "quality.tab.ci", icon: GitPullRequest },
  { id: "review", label: "quality.tab.review", icon: ShieldCheck },
  { id: "packages", label: "packages.tab", icon: PackageCheck },
  { id: "tests", label: "quality.tab.tests", icon: FlaskConical },
];

// One folder's verification, beside its Tasks: the pipeline (CI), the local
// review, what each package delivered and the E2E runs (Tests). They were tabs of Tasks and draw the same
// views with the same props; the views read the project, here or on its
// server, so a remote folder's work as its Tasks tabs did.
export function Quality({
  workspace,
  selected,
  onSelect,
}: {
  workspace: Workspace | null;
  selected: string;
  onSelect: (taskId: string) => void;
}) {
  const t = useT();
  const [tab, setTab] = useState<Tab>("ci");
  if (!workspace) return <Empty title={t("tasks.no_folder.title")}>{t("quality.no_folder.body")}</Empty>;
  const p = workspace.project;
  if (!p) return <Empty title={t("tasks.no_orch.title", { name: workspace.name })}>{t("quality.no_orch.body")}</Empty>;
  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 flex-wrap items-center gap-3 border-b border-line px-5 py-2.5">
        <h2 className="text-sm font-semibold tracking-tight">{t("quality.title")}</h2>
        <span className="text-2xs text-muted-fg">{workspace.name}</span>
        <div className="ml-auto flex max-w-full flex-wrap rounded-md border border-line-strong bg-card p-0.5 text-xs">
          {tabs.map(({ id, label, icon: Icon }) => (
            <button
              key={id}
              type="button"
              onClick={() => setTab(id)}
              className={`flex items-center gap-1.5 rounded px-2.5 py-1 ${tab === id ? "bg-muted text-fg" : "text-muted-fg hover:text-fg"}`}
            >
              <Icon className="size-3.5" strokeWidth={1.75} /> {t(label)}
            </button>
          ))}
        </div>
      </div>
      <div className="min-h-0 flex-1">
        {tab === "ci" ? (
          // The pipeline is the project's, with or without tasks.
          <CIView project={p} selected={selected} onSelect={onSelect} />
        ) : tab === "review" ? (
          <ReviewView project={p} />
        ) : tab === "packages" ? (
          <Packages project={p} onSelect={onSelect} />
        ) : (
          <TestsView project={p} onSelect={onSelect} />
        )}
      </div>
    </div>
  );
}
