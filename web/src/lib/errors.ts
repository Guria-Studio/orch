import { t } from "@/i18n"
import { PROJECT_BASE } from "@/lib/base"

interface MaybeHttpError {
  response?: { status?: number; data?: { detail?: unknown } }
  message?: string
}

/**
 * Whether a server's `detail` means that a portfolio leaves the action out of
 * its projects (withoutOperatorActions, internal/cli/dashboard.go): the route
 * answers these two words and nothing else. What is only missing is named
 * ("task not found: T9").
 */
export function isWithheld(detail: unknown): boolean {
  return PROJECT_BASE !== "" && detail === "not found"
}

// describeLoadError turns a failed data load into a sentence a person can act
// on. Pages used to print axios' own text, "Request failed with status code
// 403", which names neither the problem nor the way out.
export function describeLoadError(error: unknown): string {
  const e = (error ?? {}) as MaybeHttpError
  const status = e.response?.status
  if (status === 401) return t("errors.expired")
  if (status === 403) return t("errors.forbidden")
  if (isWithheld(e.response?.data?.detail)) return t("errors.not_in_portfolio")
  if (status !== undefined && status >= 500) return t("errors.server")
  if (status === undefined && (!e.message || e.message === "Network Error")) {
    return t("errors.unreachable")
  }
  return e.message ?? t("common.unknown_error")
}
