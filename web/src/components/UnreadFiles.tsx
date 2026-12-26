import { t } from "@/i18n"

/**
 * The files of a change Open Code Review did not read, and who else read the
 * change (`not_read` and `second_reviewer` of a verify and of its evidence).
 */
export function UnreadFiles({ notRead, second }: { notRead: unknown; second: unknown }) {
  const files = Array.isArray(notRead) ? notRead.flatMap((f) => (typeof f?.file === "string" ? [f.file as string] : [])) : []
  if (files.length === 0) return null
  return (
    <div className="space-y-0.5 text-xs text-muted-foreground">
      <p>
        {t("evidence.not_read", { count: files.length })}
        {typeof second === "string" && second ? ` ${t("evidence.second_reviewer", { reviewer: second })}` : ""}
      </p>
      <p className="font-mono break-all">{files.join(", ")}</p>
    </div>
  )
}
