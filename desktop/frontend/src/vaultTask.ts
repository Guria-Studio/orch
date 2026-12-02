// A task to its note in the vault, by a heuristic with no schema change: the
// name of its spec file, then its title, compared to the notes' titles by the
// Go side (Vault.MatchNote: exact once case, accents and spacing are ignored).

/** Candidate labels for a task, best first: its spec file's name, that name with separators as spaces, its title. */
export function taskLabels(specRef: string | undefined, title: string): string[] {
  const out: string[] = [];
  const add = (s: string) => {
    const t = s.trim();
    if (t && !out.includes(t)) out.push(t);
  };
  const file = (specRef ?? "").split("#")[0].split(/[\\/]/).pop() ?? "";
  const base = file.replace(/\.[A-Za-z0-9]{1,8}$/, "");
  add(base);
  add(base.replace(/[-_]+/g, " "));
  add(title);
  return out;
}

export type TaskLink = { kind: "note"; id: string } | { kind: "search"; query: string };

// The first label that matches any note decides: exactly one id is a link to
// that note; none, several or a failed lookup is a search for the title.
export async function resolveTaskLink(labels: string[], title: string, match: (label: string) => Promise<string[] | null>): Promise<TaskLink> {
  const search: TaskLink = { kind: "search", query: title };
  for (const label of labels) {
    let ids: string[] | null = null;
    try {
      ids = await match(label);
    } catch {
      return search; // the page never waits on, or shows, a failing network
    }
    if (ids && ids.length > 0) return ids.length === 1 ? { kind: "note", id: ids[0] } : search;
  }
  return search;
}

export const PROMPT_MAX = 24_000;

// The first message of "Chat about this note": the note itself (the backend
// already caps it) and how to answer from it. The whole message stays within
// max characters; when the note does not fit it is cut and says so.
export function notePrompt(note: { id: string; title: string; projeto?: string; tipo?: string; content: string }, max = PROMPT_MAX): string {
  const head = [
    "Answer from this one note of the NSD vault, and from nothing else you may know about it.",
    "If the note does not say, say so. When you refer to a note, cite it by its title as [[Title]].",
    "",
    `Title: ${note.title}`,
    `Id: ${note.id}`,
    ...(note.projeto ? [`Project: ${note.projeto}`] : []),
    ...(note.tipo ? [`Type: ${note.tipo}`] : []),
    "",
    "--- note ---",
    "",
  ].join("\n");
  const tail = "\n\n--- end of note ---\n\nStart with a short summary of the note, then ask what I want to know.";
  const room = Math.max(0, max - head.length - tail.length);
  if (note.content.length <= room) return head + note.content + tail;
  const mark = "\n\n[The note was cut here to fit.]";
  return head + note.content.slice(0, Math.max(0, room - mark.length)) + mark + tail;
}
