import { useState } from "react";
import { useT } from "../i18n";
import { models, RECIPES, reviewable, sameModel, type Choice, type ListState, type Recipe } from "../recipes";

// The recipe of a new project: who runs the small tasks and who reviews them.

type Props = {
  recipe: Recipe;
  onRecipe: (recipe: Recipe) => void;
  choice: Choice;
  onChoice: (choice: Choice) => void;
  list: ListState;
  /** The CLIs installed; null while unknown, when nothing is said of them. */
  agents: string[] | null;
  onRetry: () => void;
};

const field = "h-8 w-full rounded-md border border-line-strong bg-bg px-2 font-mono text-xs";
const note = "text-xs text-muted-fg";

export function RecipePicker({ recipe, onRecipe, choice, onChoice, list, agents, onRetry }: Props) {
  const t = useT();
  return (
    <div className="mb-3 flex flex-col gap-2 text-[13px]">
      <div role="radiogroup" aria-label={t("shell.init.recipe.title")} className="flex flex-col gap-1">
        {RECIPES.map((r) => (
          <label key={r} className="flex items-center gap-2">
            <input
              type="radio"
              name="recipe"
              checked={r === recipe}
              onChange={() => {
                onRecipe(r);
                onChoice({ exec: "", review: "", provider: "" });
              }}
            />
            {t(`shell.init.recipe.${r}`)}
          </label>
        ))}
      </div>
      {recipe === "simple" && agents && <p className={note}>{t(reviewable(agents) ? "shell.init.recipe.reviewed" : "shell.init.recipe.unreviewed")}</p>}
      {recipe === "economic" && <p className="text-xs text-amber-300">{t("shell.init.recipe.cap")}</p>}
      {recipe !== "simple" && <Models key={recipe} recipe={recipe} choice={choice} onChoice={onChoice} list={list} onRetry={onRetry} />}
    </div>
  );
}

function Models({ recipe, choice, onChoice, list, onRetry }: Pick<Props, "recipe" | "choice" | "onChoice" | "list" | "onRetry">) {
  const t = useT();
  const [search, setSearch] = useState("");
  if (list.kind === "loading") return <p className={note}>{t("shell.init.recipe.loading")}</p>;
  const found = list.kind === "ok" ? models(recipe, list.list) : [];
  if (list.kind !== "ok" || found.length === 0) {
    return (
      <div className="flex flex-col items-start gap-1">
        <p role="alert" className="text-xs break-words text-amber-300">
          {list.kind === "ok" ? t("shell.init.recipe.no_models") : t("shell.init.recipe.list_failed", { error: list.error })}
        </p>
        {list.kind === "ok" && (
          <>
            <code className="font-mono text-xs select-text">{recipe === "economic" ? "opencode auth login" : "pi --list-models"}</code>
            {(list.list.errors ?? []).map((e) => (
              <p key={e} className={`${note} break-words select-text`}>
                {e}
              </p>
            ))}
          </>
        )}
        <button type="button" onClick={onRetry} className="rounded-md border border-line-strong px-2 py-0.5 text-xs hover:bg-white/8">
          {t("common.retry")}
        </button>
      </div>
    );
  }
  const exec = t("shell.init.recipe.exec");
  const review = t("shell.init.recipe.review");
  const shown = found.filter((m) => m.toLowerCase().includes(search.trim().toLowerCase()));
  return (
    <div className="flex flex-col gap-2">
      <label className="flex flex-col gap-1">
        {exec}
        <input type="search" aria-label={`${t("shell.init.recipe.search")}: ${exec}`} placeholder={t("shell.init.recipe.search")} value={search} onChange={(e) => setSearch(e.target.value)} className={field} />
      </label>
      <select size={5} aria-label={exec} value={choice.exec} onChange={(e) => onChoice({ ...choice, exec: e.target.value })} className="rounded-md border border-line-strong bg-bg p-1 font-mono text-xs">
        {shown.map((m) => (
          <option key={m} value={m}>
            {m}
          </option>
        ))}
      </select>
      {recipe === "economic" ? (
        <label className="flex flex-col gap-1">
          {review}
          <select aria-label={review} value={choice.review} onChange={(e) => onChoice({ ...choice, review: e.target.value })} className={field}>
            <option value="">—</option>
            {found.map((m) => (
              <option key={m} value={m.slice("openrouter/".length)}>
                {m.slice("openrouter/".length)}
              </option>
            ))}
          </select>
        </label>
      ) : (
        <>
          <label className="flex flex-col gap-1">
            {review}
            <input value={choice.review} onChange={(e) => onChoice({ ...choice, review: e.target.value })} spellCheck={false} className={field} />
          </label>
          <label className="flex flex-col gap-1">
            {t("shell.init.recipe.provider")}
            <input value={choice.provider} onChange={(e) => onChoice({ ...choice, provider: e.target.value })} spellCheck={false} className={field} />
          </label>
        </>
      )}
      {sameModel(recipe, choice) && <p className="text-xs text-amber-300">{t("shell.init.recipe.same")}</p>}
    </div>
  );
}
