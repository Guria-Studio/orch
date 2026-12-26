---
type: spec
project_id: orch
phase: 25
version: 0.1
depends_on:
  - desktop/README.md
  - docs/arch/002-remote-workspace.md
  - docs/arch/007-workspace-interactions.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-25
title: The desktop keeps your work — window, settings, drafts, quit, render errors
---

# F25 — The desktop keeps your work

Today the desktop app loses work in four ways, all confirmed in the code of
`develop` at 36fbc5ee:

1. **Closing destroys the window.** `desktop/main.go` has no hook on the
   closing event, so Wails marks the window destroyed
   (`webview_window.go:379`). `Show()` then calls `Run()`, which returns at
   once because the window's `impl` is never nil again. The tray's *Open orch*
   and the Dock cannot bring it back; the app must be quit.
2. **The page can be reloaded or replaced.** With no menu of its own the app
   gets Wails' default one: ⌘R reloads the page and drops every unsaved draft
   (a `Map` in `desktop/frontend/src/editor.ts`), and *Help > Learn More*
   navigates the window itself to wails.io. After a reload a local
   conversation that is still running cannot be used: `ChatService.open`
   answers "already open". Quitting never asks, and it stops local
   conversations in the middle of a turn.
3. **A broken settings file is overwritten.** `saveSettings` is a plain
   `os.WriteFile`. When `loadSettings` fails, `main.go` goes on with empty
   settings and the next save replaces the file: projects, servers and trusted
   agent commands are gone. Two copies of the app can run at once.
4. **One render error blanks the window.** `src/main.tsx` renders the tree
   with no boundary at its root. `src/shell/ErrorBoundary.tsx` exists, but only
   some lazy views use it.

Decisions (taken by the architect; a task does not reopen them):

- **D1. Closing hides.** The closing event is cancelled and the window hidden;
  the page and its state stay alive. The tray, the Dock and a second launch
  show and focus it. A quit is never blocked by that hook.
- **D2. Own application menu.** The standard entries, without Reload and Force
  Reload in release builds and without Wails' Help menu in any build. ⌘W closes
  the tab first, as today.
- **D3. Drafts live on disk.** The Go side keeps them in one file of the app's
  config folder, mode 0600, throttled and size-capped, never inside a project;
  they are restored at the next start with their tabs marked unsaved.
  `Draft.base` still decides on save whether the file changed on disk. Drafts
  of files on servers are included. Files that usually hold secrets (`.env`,
  private keys) are never copied: orch says so and the quit question warns.
- **D4. Quitting asks once**, only when there are unsaved files or a local
  conversation in the middle of a turn. A page that does not answer in 3
  seconds does not hold the quit. A local `orch run` is no reason to ask: it
  survives the app. Neither is a conversation on a server: quitting only
  detaches from it.
- **D5. Settings are written safely**: temporary file, fsync, rename, 0600. A
  file that does not load is moved aside, never overwritten, and the window
  says where it is. One instance per build kind.
- **D6. Boundaries**: one at the root and one per pane, with a message and a
  way to reload; drafts untouched.

Rules every task here follows:

- **Wails is v3.1.0** (`desktop/go.mod`; read it in the module cache with
  `go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v3` from `desktop/`).
  What this phase relies on: hooks added with `RegisterHook` run before the
  listeners, and a cancelled event stops there (`HandleWindowEvent`);
  `Options.ShouldQuit` runs synchronously on the main thread; window methods
  such as `Show` and `Hide` wait for the main thread (`InvokeSync`), so code
  that runs on the main thread calls them only from a new goroutine.
- **The build kind** is the constant `devBuild` (`desktop/guard_dev.go`,
  `desktop/guard_production.go`; build tag `production`). A function that
  depends on it takes it as a parameter, so tests cover both values.
- **Logic out of `main()`.** `main()` cannot be tested; each task puts its
  logic in its own file behind functions or small structs of funcs, and
  `main.go` only wires them.
- **Words.** Every new text a person reads in the page exists in en, es and pt
  in `desktop/frontend/src/i18n/parts/`; the Go side sends a `*Coded`
  (`codedErr`, `desktop/coded.go`) whose text is the key `code.<code>`. A new
  Go file that emits codes gets a test like `TestServersCodesAreTranslated`
  (`desktop/servers_test.go`). The labels of the native menu stay the English
  ones Wails gives its roles, as today.
- **Bindings.** After a change to a bound method, type or registered event, run
  in `desktop/` the command CI checks with (`.github/workflows/desktop.yml`,
  *bindings match the Go side*): `CGO_ENABLED=0 wails3 generate bindings -f
  '-tags purego -buildvcs=false -gcflags=all="-l"' -clean=true -ts -i`, and
  commit `desktop/frontend/bindings/`. Never edit it by hand. Types the page
  uses are re-exported in `desktop/frontend/src/models.ts`.
- **Budget.** The main entry stays within
  `desktop/frontend/scripts/chunk-budget.mjs`: a task that goes over moves code
  to a lazy chunk first; the limit is raised only in a PR that says why.
- **Tests.** Test-first (review checklist rule 24): each task's tests are
  written and seen failing before the code, and the PR says so. Go:
  `t.TempDir()`, clocks and timers injected, no `time.Sleep`; no test resolves
  the real config folder (`desktop/hermetic_test.go`). TS: vitest, bindings
  mocked, jsdom per file with the `// @vitest-environment jsdom` first line,
  injected scheduler or fake timers.
- **Never open the app** to check a task: that is the maintainer's *Manual
  check* at the end of this file.

Checks. Go: `cd desktop && CGO_ENABLED=0 go test -tags purego ./...`, the same
with `-tags purego,production`, and `make lint`; a task that touches
`internal/` also runs `go test ./internal/chat/... ./internal/workspace/...
-race`. Frontend: `cd desktop/frontend && pnpm install --frozen-lockfile &&
pnpm typecheck && pnpm test` (there is no `pnpm lint` in that package). A task
that touches the main entry (marked below) also passes `cd desktop/frontend &&
pnpm build && node scripts/chunk-budget.mjs` and states the delta in its PR.

No browser E2E package (a Wails window, as in F1–F19).

Order: F25.1.T1, F25.1.T2, F25.2.T1, F25.2.T2, F25.3.T1; then F25.3.T2 and
F25.4.T1 in parallel; then F25.4.T2. `desktop/main.go`, `src/App.tsx`,
`src/main.tsx` and the bindings are shared, so the order is a chain on purpose.

Later phases on the same files: F26 (notifications) and F27 (file watching,
trust before a run) will also touch `desktop/main.go`, `src/App.tsx` and
`desktop/projects.go`, so their first tasks depend on F25.4.T2. The auto-update
phases (F22–F24, draft `docs/arch/008-desktop-auto-update.md`) build on the
quit path of F25.4.T1: they call `quitter.approve()` once their own dialog has
asked, and reuse `shouldAsk`.

## F25.1 — Package: settings and window

### F25.1.T1 — Settings are written safely and never overwritten when unreadable

Make `desktop/projects.go`'s `saveSettings` safe and stop the app from
replacing a settings file it could not read (D5).

New file `desktop/settingsfile.go` with two helpers, both used again by
F25.2.T1:

`writeFileAtomic(path string, b []byte) error` creates the folder (0750),
resolves `path` when it is a symlink (a `desktop.json` linked from a dotfiles
folder stays a link; its target is replaced), writes a temporary file in the
target's folder, sets it 0600, syncs it, closes it, renames it over the target
and syncs the folder (an error of the folder's sync is ignored). On any error
the temporary file is removed and the target is as it was.
`internal/publish/credentials.go` does the same steps and is the model.

`setAside(path string, now time.Time) (string, error)` renames the file (the
symlink's target, when it is one) to `<name>.broken-<UTC time as
20060102T150405Z>` in the same folder and returns the new path. When that name
is taken it adds `-2`, `-3` and so on: it never replaces a file.

`saveSettings(path string, s Settings) error` keeps its signature and its
callers (`projects.go`, `settings.go`, `browser.go`, `agenttrust.go`,
`usage_spend.go`). Before writing it calls `loadSettings(path)`; when the
existing file does not load it writes nothing and returns `codedErr` with code
`settings.unreadable` and param `path`, English text "orch could not read
{path}, so nothing is saved until you restart orch". Else it writes with
`writeFileAtomic`. So even when the move at startup failed, nothing is
overwritten.

At startup `main.go` keeps the error of `loadSettings`. **After**
`application.New` returns, when there was an error, it calls `setAside` and
gives the result to the projects service. After, not before: once F25.1.T2
adds the single instance, a second launch exits inside `application.New`, and
it must not touch the first one's file. The projects service gets the bound
method `SettingsNotice() SettingsNotice`, where `SettingsNotice` has `Path`
(json `path`), `MovedTo` (json `movedTo`) and `Error` (json `error`): all empty
when the file loaded; `MovedTo` empty and `Error` set when it could not be
moved. `Error` is only the cause, without the advice to delete the file. A file
that could not be moved is refused by `saveSettings` until the app starts again,
even if somebody repairs it meanwhile: the settings in memory do not hold what it
does.

In the page, new module `src/settingsNotice.ts` with
`reportSettingsNotice(read, push)`, called once from `src/main.tsx` with
`Projects.SettingsNotice` and `toasts.push`. It pushes one toast of kind
`error` (those stay until dismissed) when the notice is not empty, with the Go
error as `detail`. A null answer, an empty notice or a failed call pushes
nothing. Texts in `src/i18n/parts/settings.ts`:
`settings.moved_aside` en "orch could not read its settings and started with
empty ones. Your file was not deleted: it is at {path}", es "orch no pudo leer
su configuración y empezó con una vacía. Tu archivo no se borró: está en
{path}", pt "O orch não conseguiu ler as configurações e começou com uma vazia.
Seu arquivo não foi apagado: está em {path}";
`settings.not_moved` en "orch could not read its settings at {path}. Fix that
file and restart orch: no change is saved until then", es "orch no pudo leer su
configuración en {path}. Arregla ese archivo y reinicia orch: hasta entonces no
se guarda ningún cambio", pt "O orch não conseguiu ler as configurações em
{path}. Corrija esse arquivo e reinicie o orch: até lá, nenhuma alteração é
salva"; and `code.settings.unreadable` in the three
languages.

README: in *Use* item 1, after the sentence about `orch/desktop.json`, say how
it is written and what happens to a file that does not load. Main entry: marked
(a small module and three texts).

Done when: these tests pass and were seen failing first —
in `desktop/settingsfile_test.go`: `saveSettings` over a file holding `{`
returns code `settings.unreadable` and the file still holds `{`; `saveSettings`
over a good file leaves mode 0600 even when the file was 0644, and no temporary
file in the folder; a save whose rename fails (the target is a folder) leaves
no temporary file; a symlinked file stays a symlink and its target has the new
content; `setAside` twice with the same time gives two files, both with their
content; `SettingsNotice` reports the moved path after a broken start and is
empty after a good one; every code `settingsfile.go` and `projects.go` emit
under `settings.` is in the three dictionaries;
in `src/settingsNotice.test.ts`: a moved file pushes one error toast naming the
path, one that could not be moved pushes the other text, an empty notice, null
and a rejected call push nothing. `TestSettings` still passes unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Known file-writing steps with a model in the repo, plus one small notice; standard tier.
- **Dependencies**:
- **Files**:
  - `desktop/settingsfile.go`
  - `desktop/settingsfile_test.go`
  - `desktop/projects.go`
  - `desktop/main.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/models.ts`
  - `desktop/frontend/src/settingsNotice.ts`
  - `desktop/frontend/src/settingsNotice.test.ts`
  - `desktop/frontend/src/main.tsx`
  - `desktop/frontend/src/i18n/parts/settings.ts`
  - `desktop/README.md`

### F25.1.T2 — Closing hides the window, the app has its own menu, one instance runs

Three changes to how the app lives, each in its own file, wired in
`desktop/main.go` (D1, D2, the single instance of D5).

**Closing hides (`desktop/window.go`).** A struct `windowKeeper` with func
fields `fullscreen func() bool`, `leaveFullscreen func()`, `hide func()`,
`show func()`, a mutex and a flag `hideAfterExit`. `closing(cancel func())`
calls `cancel` first, then sets the flag, and only then asks `fullscreen`, so
full screen ending in between still hides the window: when it is in full screen
it calls `leaveFullscreen`, else `leftFullscreen`, which also clears a hide that
an earlier close left pending (hiding a full-screen window leaves an empty
black Space, so it leaves full screen first). `leftFullscreen()` hides
when the flag is set and clears it. `enteredFullscreen()` calls
`leaveFullscreen` again when the flag is set: macOS can ignore an exit asked
for while the window animates into full screen. `reveal()` clears the flag and
calls `show`; gaining focus does not clear it, because leaving full screen may
give focus. In `main.go`, register `closing` with
`window.RegisterHook(wevents.Common.WindowClosing, …)` passing `e.Cancel`, not
with `OnWindowEvent`: Wails' own listener destroys the window, and only a hook
runs before it. Register `leftFullscreen` on
`wevents.Common.WindowUnFullscreen` and `enteredFullscreen` on
`wevents.Common.WindowFullscreen`. `show` un-minimises when `IsMinimised()`,
then `Show()`, then `Focus()`; the tray's *Open orch* calls `reveal`. The Dock
needs no code: Wails shows the hidden windows when its icon is clicked and none
is visible. This hook cannot block a quit: on quit Wails removes the windows
from its list before their closing events are handled (`cleanup` in
`application.go`); say so in a comment.

**The menu (`desktop/menu.go`).** `menuPlan(dev bool) []menuGroup` is plain
data, where `menuGroup` has `role application.Role` (a whole standard menu) or
`label string` with `items []application.Role` (`application.NoRole` is a
separator). The plan is: `AppMenu`, `FileMenu` (on macOS only *Close*, ⌘W),
`EditMenu`, a *View* menu of our own, `WindowMenu`. *View* has `ResetZoom`,
`ZoomIn`, `ZoomOut`, a separator and `ToggleFullscreen`; only when `dev` is
true it starts with `Reload`, `ForceReload`, `OpenDevTools` and a separator.
No `HelpMenu` in any build: its one entry replaces the app's page with
wails.io. `applicationMenu(dev bool) *application.Menu` builds the plan with
`AddRole`, `AddSubmenu` and `AddSeparator`, and `main.go` sets it with
`app.Menu.Set(applicationMenu(devBuild))` before `app.Run`. ⌘W needs no change
in the page: `src/App.tsx` takes the key while a tab is open and prevents its
default; with no tab, the menu's *Close* runs, which now hides the window.
Only the plan is tested, because building roles needs a running application.

**One instance (`desktop/instance.go`).** `instanceID(dev bool) string` is
`us.tryorch.desktop` for release and `us.tryorch.desktop.dev` for development,
so the two builds never block each other. `singleInstance(dev bool, reveal
func()) *application.SingleInstanceOptions` sets it as `UniqueID` and an
`OnSecondInstanceLaunch` that ignores the data it receives (it comes from
another process) and runs `go reveal()`: the callback must not block, because
Wails feeds it from the main thread through a channel of one slot. The window
does not exist yet when `application.New` is called, so `reveal` goes through a
variable set later, read safely across goroutines, and does nothing while
unset. Pass the options in `application.New`. The second process exits there.
`runAskpassIfRequested()` must stay before `loadSettings` and
`application.New` in `main()`: ssh starts the app as its askpass helper while
the first instance runs, and that helper must answer and exit without meeting
the lock.

README: in *Use* say that closing keeps orch running (tray and Dock bring the
window back, *Quit orch* or ⌘Q ends it), and that opening it again shows the
same window. Next to the `wails3 dev` lines, say that a development build runs
beside an installed one and that both use the same `desktop.json`.

Done when: these tests pass and were seen failing first —
in `desktop/window_test.go`: closing cancels before it hides (the order of the
calls is asserted); in full screen it leaves full screen, hides nothing yet,
and hides once when full screen has ended; leaving full screen without a close
hides nothing; a reveal between the two cancels the pending hide;
in `desktop/menu_test.go`: the release plan has no `Reload`, `ForceReload`,
`OpenDevTools` or `HelpMenu` anywhere; the development plan has the first
three and no `HelpMenu`; both have `AppMenu`, `FileMenu`, `EditMenu`,
`WindowMenu` and `ToggleFullscreen`;
in `desktop/instance_test.go`: the two ids differ; the callback returns while
`reveal` is blocked on a channel, and does nothing harmful before the window
exists; parsing `main.go` with `go/parser`, the call to
`runAskpassIfRequested` comes before those to `loadSettings` and
`application.New`, and `WindowClosing` is registered through `RegisterHook`.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Wails lifecycle and main-thread rules that tests cannot fully show; a mistake is a frozen app or a lost window.
- **Dependencies**: F25.1.T1
- **Files**:
  - `desktop/window.go`
  - `desktop/window_test.go`
  - `desktop/menu.go`
  - `desktop/menu_test.go`
  - `desktop/instance.go`
  - `desktop/instance_test.go`
  - `desktop/main.go`
  - `desktop/README.md`

## F25.2 — Package: drafts

### F25.2.T1 — The Go side keeps unsaved drafts in one private file

New bound service `Drafts` in `desktop/drafts.go`, registered in
`desktop/main.go` (D3). It stores the unsaved text of file tabs; it never reads
or writes the files themselves.

The file is `drafts.json` beside `desktop.json` (the folder of
`settingsPath()`), or `drafts.dev.json` in a development build: both builds can
run at once (F25.1.T2) and each writes the whole file. `newDrafts(path string,
now func() time.Time) *Drafts` does no I/O: the file is read at the first call,
because a second launch builds the services too before it exits.

Types and bound methods. `SavedDraft` has `Root`, `Path`, `Text`, `Base` and
`SavedAt` (json `root`, `path`, `text`, `base`, `savedAt`, the last in RFC3339
UTC). `Root` is the folder as the page names it, `remote://<server>/<path>` for
one on a server, and (`Root`, `Path`) is the key. `Base` is the file version
the edits started from (`editor.ts` `Draft.base`).
`List() (DraftList, error)`: `DraftList` has `Drafts []SavedDraft` (json
`drafts`, never null, oldest first) and `MovedTo string` (json `movedTo`). A
file that does not parse is moved aside with `setAside` (F25.1.T1), its new
path is `MovedTo`, and the list is empty. When it cannot be read or moved,
`List` returns the error and, until the app starts again, `Keep` and `Drop`
write nothing and `Keep` is `drafts.write_failed`, even if somebody repairs the
file meanwhile: what is in memory does not hold what the file does. The same
first read deletes the `.drafts.json-*` files that a crash in the middle of a
write left (the temporary names of `writeFileAtomic`): they hold unsaved text.
Writes of the file go one at a time, in the order of the calls, since
`writeFileAtomic` does not order two writes to one path.
`Keep(d SavedDraft) error` adds or replaces one draft and writes the file with
`writeFileAtomic` (0600). An empty `Root` or `Path` is an error. Limits, as
constants: 2 MiB of text per draft (`drafts.too_large`) and 16 MiB for all
(`drafts.full`); a write that fails is `drafts.write_failed`. A file that
usually holds secrets is `drafts.secret` and its text is never written:
`holdsSecrets(path string) bool` looks at the base name only, ignoring case,
and is true for `.env` and `.env.*` (except `.env.example`, `.env.sample` and
`.env.template`), for names ending in `.pem`, `.key`, `.p12` or `.pfx`, and for
`id_rsa`, `id_ecdsa`, `id_ed25519`, `.netrc` and `.npmrc`. The four are
`codedErr` with param `path`. In these cases the earlier text of that draft
stays in the file (a secret one never had any) and the draft is remembered in
memory as not kept.
`Drop(root, path string) error` removes a draft; dropping one that is not there
is no error. When none is left the file is removed.

For the quit (F25.4.T1), not bound: `(d *Drafts) unsaved() []UnsavedFile`,
where `UnsavedFile` has `Root`, `Path` and `Kept bool` (json `root`, `path`,
`kept`): every draft the page reported and did not drop, with `Kept` false for
the ones whose last text is not in the file. It runs on the app's main thread,
so it takes a mutex of its own that is never held during disk I/O, and it does
not read the file. A draft of an earlier launch counts once `List` has read it.

Log only paths and sizes, never a draft's text. Codes in
`src/i18n/parts/files.ts`: `code.drafts.too_large` en "{path} is too large to
keep a safety copy of its unsaved changes. Save it before you quit", es "{path}
es demasiado grande para guardar una copia de seguridad de sus cambios sin
guardar. Guardalo antes de salir", pt "{path} é grande demais para manter uma
cópia de segurança das alterações não salvas. Salve antes de sair";
`code.drafts.full` and `code.drafts.write_failed` likewise, each naming the
file and saying to save before quitting; `code.drafts.secret` en "{path} may
hold secrets, so orch keeps no copy of its unsaved changes. Save it before you
quit", es "{path} puede tener claves, así que orch no guarda una copia de sus
cambios sin guardar. Guardalo antes de salir", pt "{path} pode conter segredos,
então o orch não guarda uma cópia das alterações não salvas. Salve antes de
sair". No page code uses the service yet:
that is F25.2.T2. Main entry: marked (texts only).

Done when: these tests pass in `desktop/drafts_test.go` and were seen failing
first — a draft kept by one service is listed by a new one over the same file,
text and base byte for byte, for a local root and for a `remote://` root; the
file is 0600 and no temporary file is left; keeping again replaces and does not
duplicate; `Drop` of the last draft removes the file; text over the limit
returns its code, leaves the earlier text in the file and `unsaved()` says it
is not kept, and a later smaller `Keep` makes it kept again; the total limit
likewise; `holdsSecrets` as a table, and keeping `config/.env.local` returns
`drafts.secret`, writes nothing (the file on disk never contains the text) and
`unsaved()` says it is not kept; a file holding `{` is moved aside with its
content intact and `MovedTo` names it; one that cannot be moved is still whole
after a `Keep` and a `Drop`, also when it was repaired between them; a leftover
temporary file is gone after the first call and other files of the folder are
not; of two `Keep` calls for one draft, the second text is the one in the file;
`newDrafts` creates and reads nothing (a path in a missing
folder stays missing); `unsaved()` returns while a write is blocked (the write
function is injected and waits on a channel); the development and release file
names differ; every `drafts.` code is in the three dictionaries.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A small store with clear limits and a contract fixed here; standard tier.
- **Dependencies**: F25.1.T2
- **Files**:
  - `desktop/drafts.go`
  - `desktop/drafts_test.go`
  - `desktop/main.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/models.ts`
  - `desktop/frontend/src/i18n/parts/files.ts`

### F25.2.T2 — The page sends its drafts and opens them again at start

Connect the page's drafts to the `Drafts` service of F25.2.T1 (D3), whose bound
methods are `List()`, `Keep(draft)` and `Drop(root, path)`.

**`src/editor.ts`** stays pure. `Draft` gains `root` and `path` beside `text`
and `base`, since a tab key cannot be split back safely (a root can hold a
colon). `keepDraft(key, d)` and `dropDraft(key)` keep their signatures;
`moveDraft(fromKey, toKey, to)` takes the new `{ root, path }`. A new
`onDraftChange(fn)` tells one listener set about every change, keystrokes
included: `{ type: "keep", draft }` or `{ type: "drop", root, path }`; a move
is a keep of the new place followed by a drop of the old one, so the text is
always in the file. `subscribeDrafts` and `dirtyKeys` stay as they are.
`seedDraft(key, d)` puts a restored draft in the map without telling
`onDraftChange`, and never replaces one already there. Callers to update:
`src/shell/FileEditor.tsx` (`check`), `followMoves` in `src/App.tsx`, and the
tests that build a `Draft`. The comment on `bufferLocked` that nothing is
cached to disk is no longer true (it came from F6): correct it.

**`src/draftStore.ts`** (new). `createDraftStore({ api, scheduler, report })`,
with the `Scheduler` type of `src/toasts.ts`, and the window's one instance
over the bindings. It listens to `onDraftChange`. The first change of a file is
sent at once; after that at most one `Keep` per file every 500 ms, always
ending with the last text. One call is in flight at a time, so a `Drop` never
overtakes a `Keep`; a `Drop` discards that file's waiting `Keep`. Nothing is
sent before `restore()` has had its answer or failed. `flush(): Promise<void>`
sends what waits now and resolves when it has been answered, failures included.
A `Keep` that fails calls `report` (a warning toast with the coded text) once
per file until one succeeds, and is tried again at the file's next change.
`restore(): Promise<Tab[]>` calls `List` once per page load, seeds every draft,
and answers a `{ kind: "file", root, path }` tab for every draft in the map.
Called again (the root boundary of F25.3.T2 remounts App) it answers the
current drafts without calling `List`. When `movedTo` is set it reports it with
the new text `files.drafts.moved_aside` (en "orch could not read its copy of
your unsaved files. It was not deleted: it is at {path}", plus es and pt).

**`src/App.tsx`** calls `restore()` in one mount effect and opens each tab with
`open`. The tab bar's dot follows by itself from `dirtyKeys`.

**`TextView` in `src/shell/Files.tsx`** hides the draft today when the file
cannot be read, is binary now or is truncated now. When the tab has a draft and
`Files.Read` fails, or answers a binary or truncated file, show the editor
anyway: `file` becomes `{ text: "", binary: false, truncated: false, size: 0,
version: "" }` and a line above the editor gives the reason (the read error's
text, or the new text `files.editor.draft_only`: en "The file on disk cannot be
shown here. These are your unsaved changes", plus es and pt). `FileEditor`
already starts from `Draft.base`, so its save goes through the existing
conflict check, with *Overwrite*, or *Recreate* when the file is gone; do not
change that check. When the file reads well and its text equals the draft's,
drop the draft: it was saved just before the app ended.

README: *Use* item 5 (unsaved text is kept across restarts, where, the limits,
that the file holds that text unencrypted, readable only by the person's
account, files on servers included, and that files such as `.env` are never
copied), item 15 (tabs with unsaved files are
opened again besides the server terminals) and the paragraph on unsaved edits
under *Remote servers*. Main entry: marked.

Done when: these tests pass and were seen failing first —
in `src/draftStore.test.ts` (injected scheduler and api): the first keystroke
sends one `Keep` at once and ten more in 500 ms send one more, with the last
text; a drop while a `Keep` is in flight is sent after it, and no `Keep`
follows; nothing is sent before `List` answers, and a failed `List` lets the
sends start; `flush` sends the waiting text and resolves when `Keep` rejects;
a failing file reports once and again only after a success; `restore` does not
replace a draft typed before the answer; a second `restore` makes no call and
answers the drafts of the moment;
in `src/editor.test.ts`: a move emits keep then drop, and `seedDraft` emits
nothing but marks the key dirty;
in `src/App.drafts.test.tsx` (harness of `src/App.missingFolder.test.tsx`): a
saved draft opens its tab, marked unsaved, with the draft's text; the same for
a folder on a server that is offline; a draft of a folder no longer added shows
in `MissingFolder`; confirming *Discard* calls `Drafts.Drop`;
in `src/shell/Files.draft.test.tsx`: with a draft, a failed read, a binary
answer and a truncated answer each show the editor with the draft's text and
the reason; without a draft they show what they show today; a file equal to
its draft drops it.

- **Model**: claude/opus
- **Estimate**: 5h
- **Reason**: Ordering between keystrokes, async calls and restore decides whether text is lost; several existing views change with it.
- **Dependencies**: F25.2.T1
- **Files**:
  - `desktop/frontend/src/draftStore.ts`
  - `desktop/frontend/src/draftStore.test.ts`
  - `desktop/frontend/src/editor.ts`
  - `desktop/frontend/src/editor.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/App.drafts.test.tsx`
  - `desktop/frontend/src/App.missingFolder.test.tsx`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/Files.draft.test.tsx`
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/i18n/parts/files.ts`
  - `desktop/README.md`

## F25.3 — Package: a page that breaks or reloads gets its work back

### F25.3.T1 — A reloaded page takes its live conversations back

Today the page starts by listing the saved conversations as dormant
(`ChatService.Saved`, `src/App.tsx`). When it was reloaded while the app kept
running, the Go side still holds the local ones, and the next message fails:
`ChatService.Resume` calls `open`, which answers "already open"
(`desktop/chat.go`). Release builds lose the Reload entry in F25.1.T2, but
development builds keep it, and the root boundary of F25.3.T2 remounts the page.

Go side. In `internal/chat/chat.go` add `(s *Session) Busy() bool`: the
existing `busy` flag, read under its mutex. In
`internal/workspace/local/chat.go` add `(c *Chats) Busy(id string) (bool,
error)` and `(c *Chats) Opened(id string) (workspace.Opened, error)`, which
answers for a conversation it holds the same value `OpenAttached` returned, as
it is now (agent, version, options, capabilities, commands, modes, model), with
`Resumed` true; both answer `ErrNoChat` for one it does not hold. In
`desktop/chat.go`:

- `LiveChat` has `Chat Opened` (json `chat`, with the desktop's id), `Folder`
  (json `folder`), `AgentID` (json `agentId`) and `Running bool` (json
  `running`). The bound `Live() ([]LiveChat, error)` lists the local
  conversations that `local.Chats` still holds and those on servers that this
  process is attached to, ordered by id, never null. It asks no server: the
  page calls `Attach` again for the state and the pending permission request of
  one on a server. At a new start nothing is attached, so none is in it; the
  next message reattaches it.
- `Resume(id)` of a conversation that is live answers its `Opened` and starts
  nothing. When the service still has the id but its agent ended on its own
  (`local.ErrNoChat`), it forgets the entry and starts the agent again, as for
  a saved conversation.
- `runningTurns() []QuitChat`, not bound, for F25.4.T1: the local conversations
  in the middle of a turn, where `QuitChat` has `Agent` (the agent's own name,
  else its id) and `Folder` (json `agent`, `folder`). It only takes mutexes and
  reads flags, because it runs on the app's main thread.

Page side. In `src/chatStore.ts` add the pure `livePatch(l: LiveChat)`, which
gives the fields `wake` in `src/App.tsx` sets after a resume (`dormant` false,
agent, version, options, modes, usage, model, capabilities, commands) plus
`busy: l.running`. In `src/App.tsx`, after `Saved()` has filled the list, call
`Live()` once: a conversation already listed gets the patch; one never saved
(opened, with no message sent) is added empty with its folder and agent. When
`running` is true, add the note `chat.thread.rejoined` to the thread, because
what the agent wrote earlier in that turn is not sent again: en "The window was
reloaded during this turn. What the agent wrote before that is not shown; if it
was waiting for an answer from you, stop the turn and send your message again.",
with es and pt, in `src/i18n/parts/chat.ts`. A failed or null `Live` changes
nothing.

README: *Use* item 13, one sentence. Main entry: marked.

Done when: these tests pass and were seen failing first —
in `internal/chat/chat_test.go`: `Busy` is true between `Send` and the turn's
end, and false after;
in `internal/workspace/local/chat_test.go`: `Opened` of a held conversation
equals what opening it answered, except `Resumed`; both methods answer
`ErrNoChat` after `Close`;
in `desktop/chat_store_test.go`: `TestConversationsSurviveARestart`, which
asserts "already open" today, now asserts that a second `Resume` answers the
same id with `Resumed` true and starts no second agent; a conversation whose
agent ended on its own can be resumed;
in `desktop/chat_test.go`: `Live` lists an open conversation, `Running` true
while its permission card waits and false after `turn_end`; `runningTurns`
agrees with it; `Live` is an empty list with none;
in `src/chatStore.test.ts`: `livePatch` of a running and of an idle one;
in `src/App.liveChat.test.tsx`: with one saved conversation that is live, the
next message calls `Send` and never `Resume`; a running one shows as busy with
the note; one never saved shows under its folder.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Several layers, each a small read of state that already exists, with fakes for the agent in place; standard tier.
- **Dependencies**: F25.2.T2
- **Files**:
  - `internal/chat/chat.go`
  - `internal/chat/chat_test.go`
  - `internal/workspace/local/chat.go`
  - `internal/workspace/local/chat_test.go`
  - `desktop/chat.go`
  - `desktop/chat_store.go`
  - `desktop/chat_test.go`
  - `desktop/chat_store_test.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/models.ts`
  - `desktop/frontend/src/chatStore.ts`
  - `desktop/frontend/src/chatStore.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/App.liveChat.test.tsx`
  - `desktop/frontend/src/i18n/parts/chat.ts`
  - `desktop/README.md`

### F25.3.T2 — A render error stays in its pane

Put error boundaries around the page's root and around each pane (D6), with the
existing `src/shell/ErrorBoundary.tsx` (`fallback(error, reset)`).

Extend `ErrorBoundary` with an optional prop `resetKey?: string`: when it
changes while the fallback shows, the children are rendered again
(`componentDidUpdate`). Its other users pass none and behave as today.

New `src/shell/Crash.tsx`, imported statically: a fallback that needs a lazy
chunk could fail too. `PaneCrash({ error, onReload })` and `WindowCrash({
error, onReload })` are `role="alert"` blocks with a title, the error's message
in selectable text (`errorText` of `src/coded.ts`), one line about drafts and
one button. They use no store and no context besides `useT`. Texts in
`src/i18n/parts/shell.ts`: `shell.crash.pane` en "This pane could not be
shown", es "No se pudo mostrar este panel", pt "Não foi possível mostrar este
painel"; `shell.crash.reload_pane` en "Reload this pane", es "Recargar este
panel", pt "Recarregar este painel"; `shell.crash.window` en "The window could
not be shown", es "No se pudo mostrar la ventana", pt "Não foi possível mostrar
a janela"; `shell.crash.reload_window` en "Reload the window", es "Recargar la
ventana", pt "Recarregar a janela"; `shell.crash.drafts` en "Your unsaved
changes are kept.", es "Tus cambios sin guardar se conservan.", pt "Suas
alterações não salvas foram mantidas."

**Panes, in `src/App.tsx`.** `viewFor(cur)` is a function App calls while it
renders, so an error thrown inside it would go past a boundary placed around
its result. Add a component `PaneBody({ render }: { render: () => ReactNode })`
that returns `render()`, and draw `<ErrorBoundary resetKey={cur ? tabKey(cur) :
""} fallback={…PaneCrash…}><PaneBody render={() => viewFor(cur)} />
</ErrorBoundary>` in each pane. Use `resetKey`, not a React `key`: a key would
remount the conversation view at each tab switch. Terminals are drawn outside
the panes, once each, so each terminal box gets its own boundary around
`TerminalView`, inside the positioned box. The tab strips, the sidebars and the
status bar are not in a pane: the root's boundary covers them.

*Reload this pane* calls the boundary's `reset` and nothing else. It never
drops a draft: drafts live in `src/editor.ts`, outside React.

**Root, in `src/main.tsx`.** Move the tree into `src/Root.tsx` (`Root()`), so a
test can mount it: one `ErrorBoundary` with `WindowCrash` around `App`,
`AgentTrustPrompt` and `FindingsDialog`, inside `React.StrictMode`. *Reload the
window* also calls `reset`, not `location.reload()`: App mounts again in the
same page, the draft map is still there (even a draft too large for the file),
`restore()` of `src/draftStore.ts` opens the unsaved files' tabs (F25.2.T2) and
`ChatService.Live` brings the conversations back (F25.3.T1). A local terminal
ends when its view unmounts, as closing its tab does today; that is not changed
here.

README: one sentence in *Use* item 15. Main entry: marked.

Done when: these tests pass and were seen failing first —
in `src/shell/ErrorBoundary.test.tsx`: a new `resetKey` renders the children
again, the same one keeps the fallback;
in `src/App.crash.test.tsx` (two panes, one view mocked to throw): the other
pane, the sidebar and the tab strips stay; *Reload this pane* shows the view
once it no longer throws; switching to another tab of the broken pane shows
that tab; an error thrown by `viewFor` itself (a tab whose data is malformed)
stays in its pane; a terminal view that throws leaves the panes standing;
`draftOf` answers the same draft before and after a reload of its pane;
in `src/Root.test.tsx` (App mocked to throw once): the message and *Reload the
window* show, not an empty document; pressing it mounts App again and a draft
kept before is still in the map.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: An existing component used in known places; the traps (`viewFor` is a call, no key) are written down here.
- **Dependencies**: F25.3.T1
- **Files**:
  - `desktop/frontend/src/shell/ErrorBoundary.tsx`
  - `desktop/frontend/src/shell/ErrorBoundary.test.tsx`
  - `desktop/frontend/src/shell/Crash.tsx`
  - `desktop/frontend/src/Root.tsx`
  - `desktop/frontend/src/Root.test.tsx`
  - `desktop/frontend/src/main.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/App.crash.test.tsx`
  - `desktop/frontend/src/i18n/parts/shell.ts`
  - `desktop/README.md`

## F25.4 — Package: quitting

### F25.4.T1 — The quit decision, on the Go side

New `desktop/quit.go`, wired in `desktop/main.go` as `Options.ShouldQuit` of
`application.New` (D4). ⌘Q, the tray's *Quit orch*, the Dock's *Quit*, a logout
and SIGTERM all go through it. `ShouldQuit` runs on the main thread: it must
answer at once and cannot wait for the page. So it answers no, asks the page,
and quits later when the answer comes.

The decision is one pure function that the auto-update phases can reuse:
`type quitState struct { Approved bool; Files int; Turns int }` and `func
shouldAsk(s quitState) bool`, true when it is not approved and `Files` or
`Turns` is above zero.

`type quitter struct` has func fields, set in `main.go` or by a test: `files
func() []UnsavedFile` (`Drafts.unsaved`, F25.2.T1), `turns func() []QuitChat`
(`ChatService.runningTurns`, F25.3.T1), `show func()` (the window keeper's
`reveal`, F25.1.T2), `emit func(name string, data any)`, `quit func()`
(`app.Quit`) and `after func(d time.Duration, fn func()) (stop func())`. Its
methods:

- `shouldQuit() bool`: when `shouldAsk` is false, answers true. Else it starts
  a new round, starts the 3 second timer (`quitAckTimeout`) and, **in a new
  goroutine**, calls `show` and then emits `quit-asked`; it answers false. It
  never calls `show`, `emit` or `quit` on the calling goroutine: they wait for
  the main thread, which is the one it runs on. The window is shown first
  because a hidden page may be throttled.
- `ack(round int)`: the page shows the question; stops that round's timer.
  From then on the person has all the time they need.
- `answer(round int, quit bool)`: for the current round only. Yes approves and
  calls `quit`; no ends the round and the app goes on.
- the timer, when no `ack` came: approves and calls `quit`. The drafts are
  already on disk.
- `approve()`: the next `shouldQuit` answers true. For a caller that has asked
  the person itself (the restart into an update, F23).

Asking to quit again while the question shows starts a new round with the same
question, so a page that died after its `ack` cannot hold the app. An `ack` or
`answer` of an older round does nothing. `quit` runs outside the quitter's
mutex, because `app.Quit` calls `shouldQuit` again.

The page's side is the bound service `Quit` with `Ack(round int)` and
`Answer(round int, quit bool)`. The event is registered with
`application.RegisterEvent[QuitAsk]("quit-asked")`, as `desktop/chat.go` does
for `chat`; `QuitAsk` has `Round int`, `Files []UnsavedFile` and `Chats
[]QuitChat` (json `round`, `files`, `chats`; the lists are never null).

Comment in the code what follows from this: macOS says orch interrupted a
logout while something is pending; after a SIGTERM that was answered with no,
Wails ignores later ones (its `internal/signal/signal.go` leaves its loop after the
first), so only the page's answer, the timer or a kill ends the app.

Until F25.4.T2 lands no page answers, so a quit with something pending ends
after 3 seconds: acceptable between the two tasks. Main entry: untouched.

Done when: these tests pass in `desktop/quit_test.go` and were seen failing
first — `shouldAsk` as a table of all eight combinations; nothing pending:
`shouldQuit` is true and nothing is shown or emitted; one unsaved file: it is
false, `show` runs before `emit`, and the event names the file and round 1;
`shouldQuit` returns while `show` is blocked on a channel; firing the injected
timer without an `ack` calls `quit` once, and `shouldQuit` is then true; after
an `ack` the timer is stopped and nothing quits by itself; yes calls `quit`
once and `shouldQuit` is then true; no calls nothing and the next `shouldQuit`
asks again; an answer of round 1 after round 2 began does nothing; asking again
after an `ack` starts a timer again; `approve` makes `shouldQuit` true with
files pending; a `quit` func that calls `shouldQuit` at once does not deadlock.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Concurrency between the main thread, a timer and the page; a mistake is an app that cannot be quit.
- **Dependencies**: F25.1.T2, F25.2.T1, F25.3.T1
- **Files**:
  - `desktop/quit.go`
  - `desktop/quit_test.go`
  - `desktop/main.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/models.ts`

### F25.4.T2 — The question before quitting

The page's half of F25.4.T1 (D4). When something is pending the Go side emits
`quit-asked` with `{ round, files: [{ root, path, kept }], chats: [{ agent,
folder }] }` and expects `Quit.Ack(round)` within 3 seconds, then
`Quit.Answer(round, quit)` whenever the person decides.

`src/quit.ts` (new) is a small store in the style of `src/agentTrust.ts`: the
current question or none, `onQuitAsked(ev)` (a newer round replaces the
question, an older one is ignored) and `answer(quit)`. On yes it first waits
for `flush()` of `src/draftStore.ts`, at most 2 seconds with an injected
scheduler, then calls `Quit.Answer(round, true)`; on no it calls
`Quit.Answer(round, false)` at once. The question closes in both cases. A
rejected `Answer` is a toast (`toastError`).

`src/shell/QuitDialog.tsx` (new, a lazy chunk with its texts) is a
`role="alertdialog"` as `src/shell/AgentTrustPrompt.tsx` is: labelled by its
title, *Cancel* has the focus, Escape and a click outside are *Cancel*. It
calls `Quit.Ack(round)` from an effect once it is on screen, never earlier: if
the dialog cannot be drawn, the Go side must quit by itself. It calls it again
for each new round. It shows, only when there are any:

- the unsaved files, by name with the folder as tooltip, five at most and then
  "and {count} more", with the line that their changes are kept and will be
  open next time;
- apart and in a warning colour, those with `kept` false: their changes will be
  lost unless they are saved first;
- the conversations in the middle of a turn, by agent and folder: quitting
  stops them, and the conversation can be continued next time.

Texts in the new `src/i18n/parts/quit.ts`, loaded with the chunk by
`src/i18n/quit.ts`, exactly as `src/i18n/missing.ts` does for the missing
folder: add the part to the `MessageKey` type in `src/i18n/index.ts` and to
`src/i18n/i18n.test.ts`. Title `quit.title` en "Quit orch?", es "¿Salir de
orch?", pt "Sair do orch?"; buttons `common.cancel` and `quit.confirm` en
"Quit", es "Salir", pt "Sair"; `quit.files` en "Unsaved changes, kept for next
time:", es "Cambios sin guardar, se conservan para la próxima vez:", pt
"Alterações não salvas, mantidas para a próxima vez:"; `quit.files_lost` en
"These changes could not be kept. Save them first or they will be lost:", es
"Estos cambios no se pudieron conservar. Guardalos antes o se van a perder:",
pt "Estas alterações não puderam ser mantidas. Salve antes ou elas serão
perdidas:"; `quit.chats` en "Working right now, quitting stops them:", es
"Trabajando ahora mismo, salir los detiene:", pt "Trabalhando agora, sair os
interrompe:"; `quit.more` as a plural, en "and {count} more".

Mount it in `src/Root.tsx` beside the root boundary, not inside it, and with a
boundary of its own whose fallback is null: the question must work when App has
crashed. The small part that listens to `quit-asked` and loads the chunk is in
the main entry; the dialog, its texts and nothing else are lazy. In
`src/App.tsx` only remove the comment that quitting does not ask yet.

README: *Use*, next to what F25.1.T2 wrote about quitting: when orch asks, what
is kept, that conversations on servers and runs go on, that a page that does
not answer does not hold the quit, and that macOS may report that orch
interrupted a logout. `settings.confirm.always` in
`src/i18n/parts/settings.ts` lists what always asks: add quitting with unsaved
files or a conversation at work, in the three languages. Main entry: marked.

Done when: these tests pass and were seen failing first —
in `src/quit.test.ts`: yes answers only after `flush` has resolved, and after 2
seconds of the injected scheduler when it never does; no answers at once and
does not flush; a newer round replaces the question and an older one is
ignored; the question is gone after either answer;
in `src/shell/QuitDialog.test.tsx`: `Ack` is called once when the dialog is on
screen and again for a new round; *Cancel* has the focus, and Escape and a
click outside answer no; seven files show five names and "and 2 more"; a file
not kept shows under the warning and not among the kept ones; with only a
conversation pending no file text shows; the texts exist in es and pt;
in `src/Root.test.tsx`: the question shows while App's boundary shows its
fallback; a dialog that throws calls no `Ack`;
`src/bundle.test.ts` gets a case that `./shell/QuitDialog.tsx` is not reached
statically from `./main.tsx`.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One dialog and a small store over a fixed protocol, with two dialogs to follow as models; standard tier.
- **Dependencies**: F25.3.T2, F25.4.T1
- **Files**:
  - `desktop/frontend/src/quit.ts`
  - `desktop/frontend/src/quit.test.ts`
  - `desktop/frontend/src/shell/QuitDialog.tsx`
  - `desktop/frontend/src/shell/QuitDialog.test.tsx`
  - `desktop/frontend/src/Root.tsx`
  - `desktop/frontend/src/Root.test.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/bundle.test.ts`
  - `desktop/frontend/src/i18n/index.ts`
  - `desktop/frontend/src/i18n/i18n.test.ts`
  - `desktop/frontend/src/i18n/quit.ts`
  - `desktop/frontend/src/i18n/parts/quit.ts`
  - `desktop/frontend/src/i18n/parts/settings.ts`
  - `desktop/README.md`

## Manual check

For the maintainer, on a Mac, in a packaged release build. Agents do not open
the app. Copy `desktop.json` somewhere safe before step 7.

1. Close the window with the red button, then with ⌘W and no tab open. Bring it
   back with the tray, with the Dock and by launching orch again from a
   terminal (`open -n`). The tabs, a running conversation and a terminal are as
   they were.
2. Close it in full screen: no black Space stays behind, and the Dock brings
   the window back.
3. Leave a conversation working with the window hidden for some minutes: its
   text goes on when the window is back.
4. Press ⌘R with an unsaved file: nothing happens. *View* has no Reload and
   there is no *Help* menu. Zoom, full screen, copy and paste still work.
5. Edit a file, do not save, press ⌘Q: one question naming the file. *Cancel*
   leaves everything as it was. *Quit*, open orch again: the tab is there,
   marked unsaved, with your text. Do it again after changing the file with
   another editor in between: saving reports the conflict.
6. With nothing unsaved and no conversation working, ⌘Q, the tray's *Quit orch*
   and a logout end the app without a question. With a conversation working,
   the question names it.
7. With orch closed, put a single `{` in `desktop.json` and open orch: the
   window says where the old file is, and that file still has its content.
8. Run `wails3 dev` with the installed app open: both run. Connect to a server
   whose ssh asks for a passphrase: the prompt still appears.
