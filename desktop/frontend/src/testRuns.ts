// The project's E2E runs and a task's evidence, as the dashboard serves them
// under /p/<project>/api/tests (internal/dashboard/testsroutes.go). A port of
// web/src/lib/tests.ts and web/src/lib/evidence.ts: the same payloads, read
// defensively, since a Go nil slice arrives as null.

import { projectBase, type ProjectRef } from "./api";

/** One E2E run the local verify collected: a task attempt and its counts. */
export interface E2ERun {
  run_id: string;
  task_id: string;
  attempt: number;
  at: string;
  passed: number;
  failed: number;
  flaky: number;
  skipped: number;
  /** "smoke" or "full" in a project that runs E2E by moment. */
  suite?: string;
}

export interface TestsResponse {
  /** Newest first. */
  runs: E2ERun[] | null;
}

export type E2EStatus = "passed" | "failed" | "flaky" | "skipped";

export interface E2EAttachment {
  name: string;
  content_type: string;
  /** Relative to the attempt's directory; "" when it was not kept. */
  path?: string;
  /** Where the test left it, relative to the task's worktree. */
  source: string;
}

export interface E2ETest {
  title: string;
  file: string;
  line: number;
  project?: string;
  status: E2EStatus;
  duration_ms: number;
  retries: number;
  error?: string;
  location?: string;
  steps?: string[] | null;
  attachments?: E2EAttachment[] | null;
}

/** internal/verify's report.json. */
export interface E2EReport {
  task_id: string;
  app_url?: string;
  stats: { passed: number; failed: number; flaky: number; skipped: number };
  tests: E2ETest[] | null;
  errors?: string[] | null;
}

type RunRef = Pick<E2ERun, "run_id" | "task_id" | "attempt">;

/** A run's identity, as the report and file URLs spell it. */
export const runKey = (r: RunRef) => `${encodeURIComponent(r.run_id)}/${encodeURIComponent(r.task_id)}/${r.attempt}`;

/** A run's report, as a path under the project's API. */
export const reportPath = (r: RunRef) => `tests/${runKey(r)}`;

/** A file a test left, as a URL the window's <img> or <video> can load. */
export const fileURL = (project: ProjectRef, run: RunRef, path: string) =>
  `${projectBase(project)}/api/tests/${runKey(run)}/files/${path.split("/").map(encodeURIComponent).join("/")}`;

/** Failed first, then flaky, passed and skipped; the report's order within each. */
export function byAttention(tests: E2ETest[]): E2ETest[] {
  const rank: Record<string, number> = { failed: 0, flaky: 1, passed: 2, skipped: 3 };
  const of = (t: E2ETest) => rank[t.status] ?? 4;
  return tests
    .map((t, i) => ({ t, i }))
    .sort((a, b) => of(a.t) - of(b.t) || a.i - b.i)
    .map(({ t }) => t);
}

export type ArtifactKind = "image" | "video" | "trace";

export interface Artifact {
  kind: ArtifactKind;
  name: string;
  /** Relative to the attempt's directory. */
  path: string;
  /** Where the test left it, relative to the task's worktree. */
  source: string;
}

const extension = (path: string) => /\.([a-z0-9]+)$/i.exec(path)?.[1].toLowerCase() ?? "";
const IMAGE = ["png", "jpg", "jpeg", "gif", "webp"];
const VIDEO = ["webm", "mp4"];

/** What a path is to the page, by its extension: the evidence names its media by path alone. */
export function kindOf(path: string): ArtifactKind | undefined {
  const ext = extension(path);
  return IMAGE.includes(ext) ? "image" : VIDEO.includes(ext) ? "video" : ext === "zip" ? "trace" : undefined;
}

/**
 * What a test left behind that the page can show: the files that were kept,
 * images first, then videos, then traces. Anything else (Playwright's
 * error-context) is left out: the test's error is already on the row.
 */
export function artifacts(test: E2ETest): Artifact[] {
  const order: ArtifactKind[] = ["image", "video", "trace"];
  const out: Artifact[] = [];
  for (const a of test.attachments ?? []) {
    if (!a.path) continue;
    const type = a.content_type ?? "";
    const kind: ArtifactKind | undefined = type.startsWith("image/") ? "image" : type.startsWith("video/") ? "video" : a.name === "trace" ? "trace" : kindOf(a.path);
    if (kind) out.push({ kind, name: a.name, path: a.path, source: a.source });
  }
  return out.map((a, i) => ({ a, i })).sort((x, y) => order.indexOf(x.a.kind) - order.indexOf(y.a.kind) || x.i - y.i).map(({ a }) => a);
}

/** How a kept trace is opened: Playwright's viewer, from the task's worktree. */
export const traceCommand = (source: string) => `npx playwright show-trace ${source}`;

/** The label of a run's suite; none for an old run or a suite from a newer orch. */
export const suiteKey = (suite: unknown) => (suite === "smoke" ? "tests.suite_smoke" : suite === "full" ? "tests.suite_full" : undefined);

// ---- Evidence ----

export interface EvidenceReview {
  reviewer?: string;
  blocking: number;
  findings: { severity: string; title: string }[] | null;
  /** Why a review that was asked for did not happen. */
  unavailable?: string;
  /** Why the configured reviewer did not run, when this one reviewed. */
  review_fallback?: string;
  /** Files Open Code Review did not read, and who else read the change. */
  not_read?: { file: string; reason: string }[];
  second_reviewer?: string;
}

/** The judge's opinion (contract.JudgeOpinion): yes or no questions about the change. */
export interface JudgeOpinion {
  provider?: string;
  model?: string;
  /** The model the answer names, when it names one. */
  reported_model?: string;
  answers?:
    | {
        id: string;
        /** "criterion", "tests", "finding" or "steer". */
        kind: string;
        text: string;
        /** The probability of yes. */
        p?: number;
        /** "yes", "no", "unsure" or "not_seen". */
        answer: string;
        /** A yes on a part of the change. */
        partial?: boolean;
        /** A finding not asked about: it holds what looks like a secret. */
        held?: boolean;
      }[]
    | null;
  /** It saw only a part of the change. */
  partial?: boolean;
  /** orch's own words for why there is no answer. */
  unavailable?: string;
  /** Where it saw what looks like a secret: "title", "diff", …; never the value. */
  secret_in?: string[] | null;
}

/** An E2E test tagged @evidence: its steps, in the client's language, and its video. */
export interface Walkthrough {
  title: string;
  status: string;
  steps?: string[] | null;
  video?: string;
  screenshot?: string;
}

/** internal/evidence's manifest: what the local verify proved about the pushed attempt (#520). */
export interface Evidence {
  version: number;
  task_id: string;
  run_id: string;
  attempt: number;
  head_sha?: string;
  verdict: "passed" | "failed" | "review_unavailable";
  checks: { command: string; duration_s: number; kind?: string }[];
  /** Why a small task's file list was not checked, in orch's words. */
  scope_unchecked?: string;
  /** verify.app.probes: what the app served, path by path. */
  probes?: { path: string; status: number; ok: boolean; detail?: string }[] | null;
  review?: EvidenceReview | null;
  judge?: JudgeOpinion | null;
  diff?: { files: number; insertions: number; deletions: number } | null;
  e2e?: { passed: number; failed: number; suite?: string; walkthroughs?: Walkthrough[] | null } | null;
}

/** The manifest when this page can read it: one it cannot is no evidence, not a broken page. */
export function readEvidence(data: unknown): Evidence | null {
  const e = data as Evidence | null;
  return e && e.version === 1 && Array.isArray(e.checks) ? e : null;
}

/** A review's findings in two counts: the ones that block, and the rest. */
export function findingCounts(r: EvidenceReview): { blocking: number; minor: number } {
  return { blocking: r.blocking, minor: Math.max(0, (r.findings ?? []).length - r.blocking) };
}
