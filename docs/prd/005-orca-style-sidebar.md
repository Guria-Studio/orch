---
type: prd
project_id: orch
version: 0.3
generated_by: orch-prd
generated_at: 2026-12-18
title: Orca-style sidebar
---

# Orca-style sidebar

> 0.2 (2026-12-18): from `docs/arch/005-orca-style-sidebar.md` (D9, *PRD
> tension*). FR-5's counters and acceptance now match the code: an `orch_ask`
> blocks the task and an answer moves it to `todo`, so yellow counts blocked
> tasks with an open question. FR-11: an agent waiting on a question is not
> animated. FR-12 and FR-13 move from M3 to M2 (the checkout row needs them),
> and NFR-3 applies from M2.
>
> 0.3 (2026-12-18): FR-1's views gain Quality (#889 added it to the sidebar's
> navigation), so the rail shows six icons: Projects, Tasks, Quality, Agents,
> Skills and Settings.

## Problem

orch desktop (`desktop/`) is an IDE whose point is to run many agents across
many projects at once, yet its left sidebar cannot tell the operator what
those agents are doing. The sidebar is one panel
(`desktop/frontend/src/shell/Sidebar.tsx`): a title strip, a search box (⌘K)
that filters folders and conversations by name only (`Sidebar.tsx:49-52,75`),
three navigation items — Tasks, Agents with a badge that sums the projects'
in-progress tasks (`App.tsx:129`), Skills (`Sidebar.tsx:184-192`) — then a
foldable *Projects* section with local folders first and server folders
grouped under their server's name with a status dot and Connect
(`Sidebar.tsx:211-226`, PRD 002 FR-35), the usage panel and a footer with
Settings and the share badge (`Sidebar.tsx:229-237`). ⌘B hides the whole
panel (`App.tsx:473`); there is no icon rail.

A folder row shows a folder icon, its name and a count of its conversations,
with a pulse when one is busy (`Sidebar.tsx:101-109`). An orch project's task
worktrees sit in a list folded by default (`Worktrees.tsx:45`), read only when
unfolded or when the window regains focus (`Worktrees.tsx:27-31,46`), and each
row shows only the task id, plus the server's name for a remote one, and two
links, Open and Open terminal (`Worktrees.tsx:61-72`). The branch is already
known (`internal/workspace/types_git.go:160`) but not shown. Which agent is
working, whether it is waiting for an answer, whether its branch has a pull
request and when anything last happened are not in the sidebar at all: running
tasks live in the separate Agents view (`App.tsx:691`), and PR and CI state are
fields of each task (`pr_url`, `ci_status`, `stalled`, `question`,
`desktop/frontend/src/api.ts:45-51`), seen one task at a time.

So answering "what is going on right now?" — which worktrees have an agent
running, on which branch, with which pull request, in every project — takes
opening the Agents view, unfolding each project's worktree list and opening
task after task. The navigation items take the top of the sidebar, so the
projects, the part that grows, get what is left.

Orca, the IDE the operator works in, solves the same problem with a narrow
icon rail for navigation and a projects list whose rows carry the branch, the
agents working in it, the pull requests and the last activity, folding the
quiet worktrees away. This PRD adapts that layout to orch's data; it is not a
copy of Orca.

## Users

- **The operator** — a single developer running orch on one or more projects,
  on this Mac and on servers (PRD 002), with several agents working in task
  worktrees at once. Today they learn what each agent is doing from the Agents
  view and from each task's page, not from the sidebar.

## Goals

- **G1** — At-a-glance status across all projects: from the sidebar alone,
  without opening any view, tab or task, the operator can answer, for every
  project, "which worktrees have a running agent, on which branch, and how many
  open pull requests".
- **G2** — Navigation moves to an icon rail, so the sidebar's height goes to
  the projects.
- **G3** — The sidebar stays usable with many worktrees: the quiet ones fold
  into one row, and the active ones stay visible.

## Non-goals

- **Bots / persistent assistants.** orch has no long-lived assistants; a
  section for them would be a feature of its own (decided by the user).
- **New features behind rail icons.** The rail exposes the views orch already
  has; it does not add Orca's automations, scheduled tasks or other
  surfaces orch lacks.
- **Redesigning the right sidebar.**
- **Changing the Agents view's content.** It stays as it is; the sidebar only
  summarizes it.
- **Pixel-copying Orca, or theming.** Orca is a reference for layout and
  information, adapted to orch's data and the app's existing dark style.

## Functional requirements

### Icon rail and agents panel

- **FR-1** — A narrow icon rail at the window's left edge shows one icon per
  existing top-level view — the projects sidebar (toggle), Tasks, Quality,
  Agents and Skills — and Settings at its bottom. Each icon has a tooltip
  naming the view and its shortcut when it has one, the icon of the view in
  use is highlighted, and clicking an icon opens the same view the sidebar
  item did before. Tasks, Quality, Agents and Skills no longer appear as items
  in the sidebar's body. *Acceptance:* the rail shows six icons; hovering
  Agents shows "Agents"; clicking Tasks, Quality, Agents and Skills opens the
  same tabs the old items opened, and the clicked icon is highlighted; clicking Settings opens Settings; the
  sidebar's body has no Tasks, Quality, Agents or Skills row.
- **FR-2** — The rail stays visible when ⌘B hides the sidebar panel, and the
  rail's projects icon shows the panel again. *Acceptance:* ⌘B hides the panel
  and leaves the rail on screen; clicking the projects icon, or ⌘B again, shows
  the panel.
- **FR-3** — The rail shows an attention indicator — a dot on an icon — when
  any task in any project needs the operator: a pending question, a stalled
  agent, or failing CI. Clicking it lists those tasks with the reason for each,
  and choosing one opens that task. *Acceptance:* with no such task the dot is
  absent; setting a task's CI to failing shows the dot within the freshness
  bound (NFR-1); clicking it lists that task with "CI failing", and choosing it
  opens the task; once the CI passes, the dot goes away.
- **FR-4** — The search box stays at the top of the sidebar and ⌘K focuses it
  (showing the panel if it is hidden). It matches projects by name,
  conversations by title, and worktrees by branch name or task id; a project
  shows when it or any of its worktrees or conversations matches, with the
  matching rows visible even if they would otherwise be folded (FR-14).
  *Acceptance:* typing part of a branch name shows that worktree's row under
  its project, including a worktree that was hidden by FR-14; typing a task id
  does the same; typing a project's name shows that project; a string nothing
  matches shows no project.
- **FR-5** — Under the search, an agents panel row shows counters by state,
  across all projects: green, the number of in-progress tasks that are not
  stalled; yellow, the number of in-progress tasks that are stalled plus the
  tasks blocked on an open question (an `orch_ask` blocks its task,
  `internal/project/ask.go:68`). A counter at zero is hidden; with both at
  zero the row says no agents are running. Clicking the row opens the Agents
  view. *Acceptance:* three tasks in progress and one blocked on a question
  show green 3 and yellow 1; answering removes the yellow one at once (the
  answer moves the task to `todo`, `ask.go:106`), and it counts green once
  dispatched again, within the freshness bound (NFR-1).

### Projects by host

- **FR-6** — Projects are grouped by host. Each group's header shows the host's
  name — the local group labelled as this machine (for example "This Mac") —
  and its number of projects. Remote groups keep PRD 002 FR-35's status dot and
  Connect for an offline server. *Acceptance:* with three local folders and two
  on server `devbox`, the sidebar shows a "This Mac 3" group above a
  "devbox 2" group; disconnecting `devbox` turns its dot to offline and offers
  Connect, as today.
- **FR-7** — A host group folds and unfolds from its header, and its fold
  state is kept across restarts. *Acceptance:* folding the `devbox` group hides
  its projects; after quitting and relaunching the app, it is still folded and
  the local group still unfolded.
- **FR-8** — A project row shows an avatar — the project's initials on a
  colour derived from its name, the same colour every time — and the project's
  name; an orch project keeps a visible marker that tells it apart from a plain
  folder. When the project cannot be read (invalid `tasks.json`, missing
  folder, server offline) the row shows a warning badge whose tooltip says why.
  *Acceptance:* a project named `orch` shows the same initials and colour after
  a relaunch and on another machine; an orch project and a plain folder are
  distinguishable without hovering; breaking a project's `tasks.json` shows the
  warning badge, and its tooltip names the invalid file.
- **FR-9** — Under each project, its main checkout row is always shown: the
  checkout's current branch with a home icon, plus the row indicators of
  FR-11, FR-12 and FR-13. *Acceptance:* a project checked out on `develop`
  shows a home row reading `develop`; switching the checkout to `main` in a
  terminal changes it to `main` within the freshness bound (NFR-1); the row is
  shown even when no agent has ever run there.
### Worktree rows and folding

- **FR-10** — Each active task worktree has a row under its project showing its
  branch name, with the task id in its tooltip. A worktree is active when an
  agent is running in it or it has had activity in the last 24 hours.
  *Acceptance:* a task `T7` in progress in worktree `orch/T7` shows a row
  reading `orch/T7` whose tooltip names `T7`, without unfolding anything; a
  worktree with no agent and no activity for two days has no row of its own
  (FR-14).
- **FR-11** — Every row shows one glyph per agent working there — the task's
  agent, or a busy conversation in that folder — animated while it works, with
  a coloured dot when it needs attention (a pending question, or stalled). An
  agent whose task is blocked on an open question is not running: its glyph
  stays on the row, not animated, with the attention dot, until the answer.
  *Acceptance:* a worktree whose task agent is working shows one animated
  glyph; when the agent asks a question, the glyph stops animating and shows
  the attention dot within the freshness bound (NFR-1); a row with no agent
  shows no glyph.
- **FR-12** — Every row, worktree or checkout, shows the number of open pull
  requests for its branch, with an icon; clicking it opens the pull request,
  or a list to choose from when there are several. A branch with no open pull
  request shows no count.
  *Acceptance:* a worktree whose branch has one open PR shows a PR icon with
  `1`, and clicking it opens that PR; a branch with two open PRs shows `2`, and
  clicking lists both; after the PR is merged or closed, the count disappears
  within the bound of NFR-3.
- **FR-13** — Every row, worktree or checkout, shows the relative time of its
  last activity ("30min", "2d"). A row with no agent and no activity for 24
  hours is dimmed and shows an idle icon. *Acceptance:* a worktree whose agent last acted 30 minutes ago
  reads "30min"; the main checkout of a project untouched for two days reads
  "2d", is dimmed and shows the idle icon.
- **FR-14** — A project's inactive worktrees fold into one row, "Hiding N
  worktrees". Its › expands them all into rows; its × dismisses the hint for
  that project until a new worktree appears in it. *Acceptance:* a project
  with two active and six inactive worktrees shows two worktree rows and
  "Hiding 6 worktrees"; › shows all eight; × removes the hiding row; after a
  new task worktree is created in that project, the hiding row is back with the
  new count.
- **FR-15** — Clicking a worktree or checkout row opens that folder as the
  active root, as Open does today; the row's context menu keeps Open terminal.
  *Acceptance:* clicking `orch/T7`'s row shows `T7`'s worktree in the Files
  panel; its context menu's Open terminal opens a terminal whose `pwd` is that
  worktree (PRD 001 FR-29).
- **FR-16** — The row of the active root is highlighted. *Acceptance:* after
  clicking `orch/T7`'s row, that row is highlighted and no other is; opening
  the main checkout moves the highlight to the checkout row.
### Plain folders, conversations and servers

- **FR-17** — A plain folder (not an orch project) shows only its checkout row,
  with its branch and the git-based indicators (pull requests, last activity),
  and no task data. A folder that is not a git repository shows the checkout
  row without a branch. *Acceptance:* a plain git folder on `feature/x` shows a
  home row reading `feature/x` and no task worktree rows or task-based
  attention; a folder without git shows its row with no branch and no error.
- **FR-18** — A folder's conversations stay reachable: a busy conversation
  counts as an agent on the checkout row (FR-11), and expanding the checkout
  row lists the folder's conversations, as the folder row does today.
  *Acceptance:* with a conversation busy in a project, the checkout row shows
  one working agent glyph; expanding the row lists every conversation of that
  folder, and choosing one opens it.

- **FR-19** — Rows of a remote project show the same information as local ones
  while the server is online; while it is offline, they show the last-known
  data, dimmed, labelled as not current. *Acceptance:* a running task on
  `devbox` shows its branch, agent glyph, PR count and time as a local one
  does; disconnecting `devbox` keeps those rows, dimmed, with a note that they
  are last known; reconnecting refreshes them.

## Non-functional requirements

- **NFR-1 — Freshness.** Every indicator in the rail and the sidebar reflects a
  change within 10 seconds, the app's current refresh period, without polling
  more often than today. *Acceptance:* a task set to blocked, a question asked
  or a branch switched in a terminal shows in the sidebar within 10 s; the
  number of reads per minute the sidebar causes for task data is no higher
  than today's.
- **NFR-2 — Scale.** A sidebar with 10 projects of 30 worktrees each renders
  and scrolls with no visible lag, and on launch the rows appear within 1 s
  from the last-known data, before any fresh read completes. *Acceptance:* on
  the reference machine (PRD 001's: an Apple Silicon Mac), with 300 worktrees
  expanded, scrolling the sidebar stays smooth and a click on a row responds
  within 100 ms; a relaunch shows the previous rows within 1 s.
- **NFR-3 — Pull request lookups.** Pull request counts cost at most one query
  to the code host per project per 60 seconds, whatever the number of
  worktrees. *Acceptance:* with a project of 30 worktrees, the app issues no
  more than one PR query for that project in any 60 s window.
- **NFR-4 — Accessibility.** Every icon-only control in the rail and the rows
  has an accessible name and a tooltip, and no state is conveyed by colour
  alone (each coloured counter, dot or dimmed row also has a shape, label or
  text). *Acceptance:* a screen reader names every rail icon and row control;
  each state of FR-5, FR-11 and FR-13 is distinguishable in a greyscale
  screenshot.
- **NFR-5 — Keyboard.** The rail and every row are reachable and operable
  from the keyboard, with the focused item visibly marked, and the existing
  shortcuts (⌘B, ⌘K, ⌘O, ⌘P, ⇧⌘F) keep their current behaviour.
  *Acceptance:* Tab reaches every rail icon and the arrow keys move through the
  rows, Enter opens the focused one; each listed shortcut does what it did
  before this change.
- **NFR-6 — Stack (constraint).** The work stays within `desktop/`'s existing
  stack (Wails v3, React frontend); a new dependency is stated in the PR that
  adds it, never added silently.
- **NFR-7 — Languages.** Every label, tooltip and message the rail and the
  rows show exists in English, Spanish and Portuguese, as the rest of the
  desktop app does. *Acceptance:* the frontend's typecheck fails if one lacks a
  language.

## Assumptions

Decisions taken without the user, each open to challenge.

- **Active worktree** — an agent is running in it (its task is in progress, or
  a conversation in it is busy), or it had activity in the last 24 hours.
- **Needs attention** — a task blocked on a pending question, or an
  in-progress task with a stalled agent (FR-5, FR-11); the rail's indicator
  (FR-3) adds tasks whose CI is failing.
  These are the task fields orch already reports (`question`, `stalled`,
  `ci_status`).
- **The agents panel counts task agents.** Green plus yellow equals the
  number of in-progress tasks, which is what the Agents view lists
  (`desktop/frontend/src/shell/Main.tsx`, `TaskList`), plus the tasks blocked
  on an open question, which it does not list; busy conversations show on rows
  (FR-11, FR-18) but not in the counters.
- **Avatar** — initials of the project's name on a colour derived
  deterministically from the name; no logo is read from the repository (see
  *Open questions*).
- **Local host label** — "This Mac" in English (the wording the app already
  uses for this machine), translated as today.
- **The usage panel stays at the bottom of the sidebar**, and the share badge
  stays in the sidebar's footer; only Settings moves to the rail (FR-1).
- **Last activity** is the latest of the task's events, the conversation's last
  message and the branch's last commit, whichever orch knows for that row.
- **Orca is a reference**, adapted to orch's data; where orch has no data for
  something Orca shows, the row omits it.

## Open questions

All for the user.

1. Should the rail carry icons beyond the existing views (for example Findings,
   or a Files toggle), and which?
2. Should a project show a logo provided by the repository (a favicon or an
   icon file) when it has one, or initials only?
3. What exactly does × on the hiding row do: hide the row until a new worktree
   appears (as written in FR-14), until the app restarts, or for good?
4. Where do pull request counts come from for remote servers (the server's
   `gh`/`glab`, or this Mac's) and for folders whose remote is neither GitHub
   nor GitLab (none shown, or a "not available" mark)?
5. Should the 24-hour activity window be configurable?

## Milestones

- **M1 — Icon rail and agents panel**: FR-1, FR-2, FR-3, FR-4, FR-5. The
  navigation leaves the sidebar body and the operator sees at the top how many
  agents run and how many wait for them.
- **M2 — Projects by host with checkout rows**: FR-6, FR-7, FR-8, FR-9,
  FR-12, FR-13, FR-17, FR-18. Every project, grouped by host, shows its main
  checkout's branch, pull requests, last activity and its conversations'
  agents.
- **M3 — Rich worktree rows with folding**: FR-10, FR-11, FR-14, FR-15, FR-16,
  FR-19. Active worktrees show branch, agents, pull requests and time (FR-12,
  FR-13 extended to worktree rows); the rest fold away.

The non-functional requirements apply to every milestone that touches them:
NFR-4, NFR-5, NFR-6 and NFR-7 throughout; NFR-1 from M1; NFR-2 and NFR-3
from M2.
