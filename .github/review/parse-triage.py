#!/usr/bin/env python3
"""Turn the triager's raw stdout into a validated triage, or fail loudly.

Same envelope handling as parse-review.py (imported, not copied: bare JSON,
a ```json fence, prose around the object, the Gemini CLI's empty-response
envelope), strict about the contents. A priority outside the enum is a parse
failure, and a failed triage labels nothing.

Usage:
    parse-triage.py --raw raw.txt --out triage.json --comment comment.md
                    [--milestone v0.12.1] [--owner name] [--run-url https://...]

Exit status: 0 valid, 1 unreadable (do not retry), 2 empty (retry once).

Everything the model wrote is sanitized before it is stored or published
(`sanitize`): the issue it read was written by anyone, so its answer can carry
whatever that issue asked it to say. The comment never pings, links, embeds an
image or HTML, or starts a heading, and each field has a hard length cap.
"""

from __future__ import annotations

import argparse
import importlib.util
import json
import pathlib
import re
import sys

_spec = importlib.util.spec_from_file_location(
    "parse_review", pathlib.Path(__file__).with_name("parse-review.py")
)
parse_review = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(parse_review)

PRIORITIES = ("urgent", "planned")
TYPES = ("bug", "improvement", "feature")
SEVERITIES = ("critical", "high", "medium", "low")

MARKER = "<!-- orch:gemini-triage -->"

# Hard caps, in characters, on what the comment publishes. With the fixed text
# around them the comment stays under COMMENT_MAX (parse-triage.test.sh).
SUMMARY_MAX = 300
REASONING_MAX = 1200
WORKAROUND_MAX = 400
AREA_MAX = 80
AREAS_MAX = 8
COMMENT_MAX = 4000

_CONTROL_RE = re.compile(r"[\x00-\x08\x0b-\x1f\x7f]")
# `[ref]: https://...` on a line of its own: a link target with no text.
_REF_DEF_RE = re.compile(r"^[ \t]*\[[^\]\n]+\]:[^\n]*$", re.MULTILINE)
_IMAGE_RE = re.compile(r"!\[([^\]]*)\](?:\([^)]*\)|\[[^\]]*\])")
_LINK_RE = re.compile(r"\[([^\]]*)\](?:\([^)]*\)|\[[^\]]*\])")
# What GitHub turns into a link or a notification, each wrapped in a code
# span: a URL (autolinked), an @user or @org/team (pinged), and an
# owner/repo#N (a cross-reference in another repository's timeline).
_TOKEN_RE = re.compile(
    r"(?:https?://|www\.)[^\s<>\"'`]+"
    r"|(?<![\w`])@[A-Za-z0-9][A-Za-z0-9-]*(?:/[A-Za-z0-9_.-]+)?"
    r"|(?<![\w`/])[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#\d+",
    re.IGNORECASE,
)
# A field that starts a line must not start a block: heading, quote, list,
# table, fence, setext underline.
_BLOCK_START_RE = re.compile(r"^(?:[#>*+|=~-]|\d+[.)])")
# An area is a path in this repository and nothing else.
_AREA_RE = re.compile(r"^[A-Za-z0-9_./*-]+$")


def _flatten(text: str) -> str:
    """Plain one-line text: no control characters, no link or image markup
    (their text stays), no backticks (so no code span can be closed from
    inside), every run of whitespace one space."""
    text = _CONTROL_RE.sub(" ", str(text))
    text = _REF_DEF_RE.sub(" ", text)
    text = _IMAGE_RE.sub(r"\1", text)
    text = _LINK_RE.sub(r"\1", text)
    text = text.replace("`", "'")
    return " ".join(text.split())


def _neutralise(text: str) -> str:
    """Wrap URLs, mentions and cross-references in code spans and escape HTML
    in the rest. Inside a code span GitHub links nothing and renders `<`
    as itself."""
    out, pos = [], 0
    for m in _TOKEN_RE.finditer(text):
        out.append(text[pos:m.start()].replace("<", "&lt;").replace(">", "&gt;"))
        out.append(f"`{m.group(0)}`")
        pos = m.end()
    out.append(text[pos:].replace("<", "&lt;").replace(">", "&gt;"))
    text = "".join(out)
    if _BLOCK_START_RE.match(text):
        text = "\\" + text
    return text


def sanitize(text, limit: int) -> str:
    """`text` made safe to publish in a comment, at most `limit` characters.

    Cut before neutralising, never after: a cut inside a code span would leave
    the rest of a mention outside it. When escaping makes the result longer
    than `limit`, the plain text is cut shorter and neutralised again."""
    flat = _flatten(text)
    cut = limit
    while True:
        part = flat if len(flat) <= cut else flat[: max(cut - 1, 0)].rstrip() + "…"
        out = _neutralise(part)
        if len(out) <= limit or cut <= 1:
            return out[:limit] if len(out) > limit else out
        cut -= max(1, len(out) - limit)


def sanitize_areas(areas) -> list[str]:
    """Repository paths only, each capped, at most AREAS_MAX."""
    out = []
    for a in areas:
        a = str(a).strip()[:AREA_MAX]
        if a and _AREA_RE.match(a):
            out.append(a)
    return out[:AREAS_MAX]


def validate(payload) -> dict:
    if not isinstance(payload, dict):
        raise ValueError("the triager returned a JSON value that is not an object")

    def enum(key, allowed):
        value = str(payload.get(key, "")).strip().lower()
        if value not in allowed:
            raise ValueError(f"`{key}` must be one of {allowed}, got {payload.get(key)!r}")
        return value

    out = {
        "priority": enum("priority", PRIORITIES),
        "type": enum("type", TYPES),
        "severity": enum("severity", SEVERITIES),
    }
    for key, limit in (("summary", SUMMARY_MAX), ("reasoning", REASONING_MAX)):
        text = sanitize(payload.get(key, ""), limit)
        if not text:
            raise ValueError(f"`{key}` is empty")
        out[key] = text
    out["workaround"] = sanitize(payload.get("workaround") or "", WORKAROUND_MAX)

    areas = payload.get("areas") or []
    if not isinstance(areas, list):
        raise ValueError("`areas` must be a list")
    out["areas"] = sanitize_areas(areas)
    return out


def render_comment(t: dict, *, milestone: str, owner: str, run_url: str) -> str:
    headline = {
        "urgent": f"🚨 **Urgent** — proposed for the patch release `{milestone}`.",
        "planned": f"🗓️ **Planned** — proposed for the next batch, `{milestone}`.",
    }[t["priority"]]
    lines = [MARKER, "## Gemini triage", "", headline, "", t["summary"], ""]
    lines += [
        f"- **Type**: {t['type']}",
        f"- **Severity**: {t['severity']}",
        f"- **Workaround**: {t['workaround'] or 'none found'}",
    ]
    if t["areas"]:
        lines.append("- **Likely areas**: " + ", ".join(f"`{a}`" for a in t["areas"]))
    lines += ["", "**Why**", "", t["reasoning"], ""]
    if t["priority"] == "urgent" and owner:
        lines += [f"cc @{owner}", ""]
    lines += [
        "---",
        "",
        "_Proposal, not a decision: change the labels or milestone if you disagree. "
        "Add `claude:go` to hand this issue to the hourly Claude routine._ "
        + (f"[Run log]({run_url})" if run_url else ""),
    ]
    return "\n".join(lines).rstrip() + "\n"


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--raw", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--comment")
    ap.add_argument("--milestone", default="")
    ap.add_argument("--owner", default="")
    ap.add_argument("--run-url", default="")
    args = ap.parse_args()

    try:
        raw = pathlib.Path(args.raw).read_text(encoding="utf-8")
    except OSError as exc:
        print(f"parse-triage: cannot read {args.raw}: {exc}", file=sys.stderr)
        return 1

    try:
        triage = validate(parse_review.extract_json(raw))
    except parse_review.EmptyReview as exc:
        print(f"parse-triage: {exc}", file=sys.stderr)
        return 2
    except (ValueError, json.JSONDecodeError) as exc:
        print(f"parse-triage: {exc}", file=sys.stderr)
        return 1

    pathlib.Path(args.out).write_text(json.dumps(triage, indent=2) + "\n", encoding="utf-8")
    if args.comment:
        pathlib.Path(args.comment).write_text(
            render_comment(triage, milestone=args.milestone, owner=args.owner, run_url=args.run_url),
            encoding="utf-8",
        )
    print(f"{triage['priority']} {triage['type']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
