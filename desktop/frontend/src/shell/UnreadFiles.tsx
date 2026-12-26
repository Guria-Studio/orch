import { useT } from "../i18n";

// The files of a change Open Code Review did not read, and who else read the
// change: `not_read` and `second_reviewer` of a verify and of its evidence
// (web/src/components/UnreadFiles.tsx).
export function UnreadFiles({ notRead, second }: { notRead: unknown; second: unknown }) {
  const t = useT();
  const files = Array.isArray(notRead) ? notRead.flatMap((f) => (typeof f?.file === "string" ? [f.file as string] : [])) : [];
  if (files.length === 0) return null;
  return (
    <div className="space-y-0.5 text-2xs text-muted-fg select-text">
      <p>
        {t("delivery.not_read", { count: files.length })}
        {typeof second === "string" && second ? ` ${t("delivery.second_reviewer", { reviewer: second })}` : ""}
      </p>
      <p className="font-mono break-all">{files.join(", ")}</p>
    </div>
  );
}
