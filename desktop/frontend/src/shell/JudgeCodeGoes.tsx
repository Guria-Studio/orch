import { useT } from "../i18n";
import "../i18n/judge";

const VENDORS: Record<string, string> = { typesafe: "TypeSafe", perplexity: "Perplexity", openrouter: "OpenRouter", oc: "OpenCode" };

// Who receives the code, from the destination and the model's id.
export function CodeGoes({ destination, model }: { destination: string; model: string }) {
  const t = useT();
  const vendor = (id: string) => VENDORS[id] ?? id;
  const and = (a: string, b?: string) => (b ? t("judge.code_and", { a, b }) : a);
  const parts = model.includes("/") ? model.split("/") : [];
  let line: string;
  if (destination === "own") line = t("judge.code_own");
  else if (destination === "typesafe") line = t("judge.code_to", { who: "TypeSafe" });
  else if (destination === "9router") {
    // "openrouter/typesafe/x" passes through OpenRouter to TypeSafe.
    const who = parts.length > 0 && and(vendor(parts[0]), parts[0] === "openrouter" && parts.length > 2 ? vendor(parts[1]) : undefined);
    line = who ? t("judge.code_9router", { who }) : t("judge.code_9router_unknown");
  } else line = t("judge.code_to", { who: and("OpenRouter", parts.length > 0 ? vendor(parts[0]) : undefined) });
  return <p>{line}</p>;
}

/** Who the approval names: both companies when a model goes through OpenRouter. */
export function useReceiver() {
  const t = useT();
  return (destination: string, model: string) => {
    if (destination === "9router") return t("judge.to_9router");
    if (destination === "own") return t("judge.to_own");
    if (destination === "typesafe") return "TypeSafe";
    const [vendor, rest] = model.split("/");
    return rest ? t("judge.code_and", { a: "OpenRouter", b: VENDORS[vendor] ?? vendor }) : "OpenRouter";
  };
}
