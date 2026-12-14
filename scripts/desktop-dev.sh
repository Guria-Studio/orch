#!/usr/bin/env bash
# scripts/desktop-dev.sh — run the orch desktop app (desktop/) in development:
# checks the prerequisites, installs the Wails CLI pinned by desktop/go.mod
# when it is missing or another version, builds the server binaries
# (`wails3 task build:server`) when there are none, refuses to start a second
# dev session, then hands over to `wails3 dev` in desktop/.
#
# Usage:
#   ./scripts/desktop-dev.sh [--check] [--clean] [--] [wails3 dev flags...]
#
# Works from any directory and through a symlink. Written for the bash 3.2
# that stock macOS ships: no associative arrays, no ${var,,}, and empty
# arrays are expanded with ${a[@]+"${a[@]}"} because of `set -u`.
set -euo pipefail

# ---- locate the repo --------------------------------------------------------

src=${BASH_SOURCE[0]}
while [ -L "$src" ]; do
  dir=$(cd -P "$(dirname "$src")" && pwd)
  src=$(readlink "$src")
  case $src in /*) ;; *) src=$dir/$src ;; esac
done
SCRIPT_DIR=$(cd -P "$(dirname "$src")" && pwd)
REPO_ROOT=$(cd -P "$SCRIPT_DIR/.." && pwd)
DESKTOP_DIR=$REPO_ROOT/desktop
PROG=$(basename "$src")

# ---- output -----------------------------------------------------------------

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
  C_RESET=$'\033[0m' C_BOLD=$'\033[1m' C_DIM=$'\033[2m'
  C_RED=$'\033[31m' C_GREEN=$'\033[32m' C_YELLOW=$'\033[33m' C_BLUE=$'\033[34m'
else
  C_RESET='' C_BOLD='' C_DIM='' C_RED='' C_GREEN='' C_YELLOW='' C_BLUE=''
fi

info() { printf '%s==>%s %s\n' "$C_BLUE$C_BOLD" "$C_RESET" "$*"; }
ok()   { printf '  %sok%s    %s\n' "$C_GREEN" "$C_RESET" "$*"; }
warn() { printf '  %swarn%s  %s\n' "$C_YELLOW" "$C_RESET" "$*"; }
bad()  { printf '  %sfail%s  %s\n' "$C_RED" "$C_RESET" "$*"; }
hint() { printf '        %s%s%s\n' "$C_DIM" "$*" "$C_RESET"; }
die()  { printf '%serror:%s %s\n' "$C_RED$C_BOLD" "$C_RESET" "$*" >&2; exit 1; }

usage() {
  cat <<EOF
Run the orch desktop app in development (wails3 dev in desktop/).

Usage:
  $PROG [options] [--] [wails3 dev flags...]

Options:
  -h, --help   Show this help and exit.
  --check      Check the prerequisites and print their versions; do not launch.
  --clean      Delete the generated dev outputs (desktop/bin/orch.dev.app,
               desktop/bin/orch, desktop/.task, desktop/frontend/node_modules/.vite)
               before launching. With --check, clean and check without launching.
               Never touches ~/Library/Application Support/orch.

Options are read until the first argument the script does not know (or --);
that argument and everything after it go to \`wails3 dev\` unchanged, e.g.
  $PROG -port 9300

Needs: go (desktop/go.mod's version, or a toolchain Go can download), node,
pnpm, Xcode's command line tools on macOS, and wails3 at the version
desktop/go.mod pins (installed with \`go install\` when missing). When
desktop/bin/server/SHA256SUMS is missing, a launch first runs
\`wails3 task build:server\` (the binaries a connect to a server installs).
Ctrl+C stops the session.
EOF
}

# ---- arguments --------------------------------------------------------------

CHECK_ONLY=0
CLEAN=0
PASS=()
while [ $# -gt 0 ]; do
  case $1 in
    -h|--help) usage; exit 0 ;;
    --check) CHECK_ONLY=1; shift ;;
    --clean) CLEAN=1; shift ;;
    --) shift; break ;;
    *) break ;;
  esac
done
PASS=("$@")

[ -f "$DESKTOP_DIR/go.mod" ] || die "no desktop/go.mod under $REPO_ROOT — is $SCRIPT_DIR inside the orch repo?"

# ---- helpers ----------------------------------------------------------------

have() { command -v "$1" >/dev/null 2>&1; }

# ver_ge A B: true when version A >= B (numeric major.minor.patch; anything
# after the first non-digit/non-dot, like "rc1", is ignored).
ver_ge() {
  local a b i x y
  a=${1#go}; a=${a%%[!0-9.]*}
  b=${2#go}; b=${b%%[!0-9.]*}
  IFS=. read -r -a A <<<"$a"
  IFS=. read -r -a B <<<"$b"
  for i in 0 1 2; do
    x=${A[$i]:-0}; y=${B[$i]:-0}
    [ -n "$x" ] || x=0
    [ -n "$y" ] || y=0
    if ((10#$x > 10#$y)); then return 0; fi
    if ((10#$x < 10#$y)); then return 1; fi
  done
  return 0
}

# gomod_go: the `go` directive of desktop/go.mod.
gomod_go() {
  local line
  while IFS= read -r line || [ -n "$line" ]; do
    if [[ $line =~ ^go[[:space:]]+([0-9][0-9.]*) ]]; then
      printf '%s\n' "${BASH_REMATCH[1]}"; return 0
    fi
  done <"$DESKTOP_DIR/go.mod"
  return 1
}

# gomod_wails: the github.com/wailsapp/wails/v3 version desktop/go.mod requires.
gomod_wails() {
  local line re='^[[:space:]]*(require[[:space:]]+)?github\.com/wailsapp/wails/v3[[:space:]]+(v[^[:space:]]+)'
  while IFS= read -r line || [ -n "$line" ]; do
    if [[ $line =~ $re ]]; then
      printf '%s\n' "${BASH_REMATCH[2]}"; return 0
    fi
  done <"$DESKTOP_DIR/go.mod"
  return 1
}

# wails3_version: the installed wails3's version ("v3.1.0"), or nothing.
# `wails3 version` prints to stderr, hence the 2>&1.
wails3_version() {
  local line
  wails3 version 2>&1 </dev/null | while IFS= read -r line; do
    if [[ $line =~ (v[0-9]+\.[0-9]+\.[0-9]+[^[:space:]]*) ]]; then
      printf '%s\n' "${BASH_REMATCH[1]}"; break
    fi
  done || true
}

# vite_port: the port `wails3 dev` will give Vite. Same precedence as wails3:
# a -port/--port flag, then $WAILS_VITE_PORT, then the default the project
# declares (desktop/Taskfile.yml's VITE_PORT, else vite.config.ts), else 9245.
vite_port() {
  local i arg next line port=''
  for ((i = 0; i < ${#PASS[@]}; i++)); do
    arg=${PASS[$i]}
    case $arg in
      -port=*|--port=*) port=${arg#*=} ;;
      -port|--port) next=$((i + 1)); port=${PASS[$next]:-} ;;
    esac
  done
  if [ -n "$port" ]; then printf '%s\n' "$port"; return; fi
  if [ -n "${WAILS_VITE_PORT:-}" ]; then printf '%s\n' "$WAILS_VITE_PORT"; return; fi
  if [ -f "$DESKTOP_DIR/Taskfile.yml" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
      if [[ $line =~ ^[[:space:]]*VITE_PORT:.*default[[:space:]]+([0-9]+) ]]; then
        printf '%s\n' "${BASH_REMATCH[1]}"; return
      fi
    done <"$DESKTOP_DIR/Taskfile.yml"
  fi
  if [ -f "$DESKTOP_DIR/frontend/vite.config.ts" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
      if [[ $line =~ port:.*\|\|[[:space:]]*([0-9]+) ]]; then
        printf '%s\n' "${BASH_REMATCH[1]}"; return
      fi
    done <"$DESKTOP_DIR/frontend/vite.config.ts"
  fi
  printf '9245\n'
}

# proc_cwd PID: the process's working directory, or nothing.
proc_cwd() {
  if [ -d "/proc/$1" ]; then
    readlink "/proc/$1/cwd" 2>/dev/null || true
  elif have lsof; then
    lsof -a -p "$1" -d cwd -Fn 2>/dev/null | while IFS= read -r l; do
      case $l in n*) printf '%s\n' "${l#n}" ;; esac
    done
  fi
}

# repo_pids PATTERN: pids whose command line matches PATTERN and whose cwd is
# desktop/ — another dev session of this checkout, not of some other repo.
repo_pids() {
  local pid
  have pgrep || return 0
  for pid in $(pgrep -f "$1" 2>/dev/null || true); do
    [ "$pid" = "$$" ] && continue
    [ "$(proc_cwd "$pid")" = "$DESKTOP_DIR" ] && printf '%s\n' "$pid"
  done
  return 0
}

# port_owner PORT: "pid command" of what listens on PORT, "?" when something
# answers but lsof is unavailable, nothing when the port is free.
port_owner() {
  local pid
  if have lsof; then
    pid=$(lsof -nP -iTCP:"$1" -sTCP:LISTEN -t 2>/dev/null | head -n 1 || true)
    if [ -n "$pid" ]; then
      printf '%s %s\n' "$pid" "$(ps -o command= -p "$pid" 2>/dev/null || true)"
    fi
  elif (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; then
    printf '?\n'
  fi
}

# ---- checks -----------------------------------------------------------------

FAILED=0
WAILS_PIN=''
WAILS_NEEDS_INSTALL=0
SERVER_NEEDS_BUILD=0

check_tools() {
  local need have_go tc gopath gobin out

  info "Checking prerequisites for $DESKTOP_DIR"

  # go — read the installed toolchain from / with GOTOOLCHAIN=local, so the
  # check itself never triggers a toolchain download.
  need=$(gomod_go) || die "desktop/go.mod has no go directive"
  if have go; then
    have_go=$(cd / && GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)
    tc=$(cd / && go env GOTOOLCHAIN 2>/dev/null || true)
    if [ -z "$have_go" ]; then
      bad "go: found $(command -v go) but \`go env GOVERSION\` failed"
      FAILED=1
    elif ver_ge "$have_go" "$need"; then
      ok "go $have_go (desktop/go.mod needs >= $need)"
    elif [ "$tc" = "local" ]; then
      bad "go $have_go is older than $need and GOTOOLCHAIN=local forbids a download"
      hint "install Go $need+ from https://go.dev/dl, or unset GOTOOLCHAIN"
      FAILED=1
    else
      warn "go $have_go is older than $need: Go will download go$need on first build (GOTOOLCHAIN=${tc:-auto})"
    fi
    gopath=$(go env GOPATH 2>/dev/null || true)
    gopath=${gopath%%:*}
    gobin=$(go env GOBIN 2>/dev/null || true)
    [ -n "$gopath" ] && PATH=$gopath/bin:$PATH
    [ -n "$gobin" ] && PATH=$gobin:$PATH
    export PATH
  else
    bad "go: not found"
    hint "install Go $need+ from https://go.dev/dl (or \`brew install go\`)"
    FAILED=1
  fi

  # node
  if have node; then
    ok "node $(node --version 2>/dev/null || echo '?')"
  else
    bad "node: not found"
    hint "install Node.js from https://nodejs.org (or \`brew install node\`)"
    FAILED=1
  fi

  # pnpm — run it from frontend/ so Corepack's packageManager check sees what
  # the dev session will see.
  if have pnpm; then
    if out=$(cd "$DESKTOP_DIR/frontend" && pnpm --version 2>&1); then
      ok "pnpm $out"
    else
      bad "pnpm: \`pnpm --version\` failed in desktop/frontend:"
      hint "${out%%$'\n'*}"
      hint "a parent package.json with a packageManager field? remove it or set COREPACK_ENABLE_STRICT=0 (desktop/README.md)"
      FAILED=1
    fi
  else
    bad "pnpm: not found"
    hint "\`corepack enable pnpm\` (ships with Node) or see https://pnpm.io/installation"
    FAILED=1
  fi

  # Xcode command line tools (macOS only: cgo and codesign for the dev .app)
  if [ "$(uname -s)" = "Darwin" ]; then
    if out=$(xcode-select -p 2>/dev/null) && [ -d "$out" ]; then
      ok "xcode command line tools ($out)"
    else
      bad "xcode command line tools: not installed"
      hint "run \`xcode-select --install\`"
      FAILED=1
    fi
  fi

  # wails3 at the version desktop/go.mod pins
  WAILS_PIN=$(gomod_wails) || die "desktop/go.mod does not require github.com/wailsapp/wails/v3"
  if have wails3; then
    out=$(wails3_version)
    if [ "$out" = "$WAILS_PIN" ]; then
      ok "wails3 $out ($(command -v wails3))"
    else
      warn "wails3 ${out:-unknown} at $(command -v wails3), but desktop/go.mod pins $WAILS_PIN"
      WAILS_NEEDS_INSTALL=1
    fi
  else
    warn "wails3: not found (desktop/go.mod pins $WAILS_PIN)"
    WAILS_NEEDS_INSTALL=1
  fi
  if [ "$WAILS_NEEDS_INSTALL" = 1 ]; then
    hint "a launch runs: go install github.com/wailsapp/wails/v3/cmd/wails3@$WAILS_PIN"
  fi

  # the dashboard SPA the desktop's portfolio embeds (make web) — not fatal
  if [ -f "$REPO_ROOT/internal/dashboard/dist/build/index.html" ]; then
    ok "dashboard SPA built (internal/dashboard/dist/build)"
  else
    warn "dashboard SPA not built: the app runs, but the embedded dashboard is a placeholder"
    hint "run \`make web\` once from $REPO_ROOT"
  fi

  # the server binaries a connect to a server installs (serverbin.go reads
  # desktop/bin/server under wails3 dev) — not fatal, built on launch
  if [ -f "$DESKTOP_DIR/bin/server/SHA256SUMS" ]; then
    ok "server binaries built (desktop/bin/server)"
  else
    warn "server binaries not built: connecting to a server will fail"
    hint "a launch runs \`wails3 task build:server\` in desktop/ first (or run it yourself)"
    SERVER_NEEDS_BUILD=1
  fi
}

# check_running: sets RUNNING to a description of a dev session (or anything
# on the Vite port) that would collide with a new one.
RUNNING=''
check_running() {
  local port pids owner
  port=$(vite_port)
  pids=$(repo_pids 'wails3 dev'; repo_pids 'orch\.dev\.app/Contents/MacOS/')
  pids=$(printf '%s\n' "$pids" | awk 'NF && !seen[$0]++' | tr '\n' ' ')
  pids=${pids% }
  owner=$(port_owner "$port")
  if [ -n "$pids" ]; then
    RUNNING="a dev session of this repo is already running (pid $pids)"
    RUNNING_HINT="press Ctrl+C in its terminal, or: kill $pids"
  elif [ -n "$owner" ]; then
    if [ "$owner" = "?" ]; then
      RUNNING="port $port (Vite) is already in use"
      RUNNING_HINT="stop what listens on $port, or pick another port: $PROG -port <n>"
    else
      RUNNING="port $port (Vite) is in use by pid ${owner%% *}: ${owner#* }"
      RUNNING_HINT="if that is an earlier wails3 dev, Ctrl+C it or: kill ${owner%% *}; otherwise pick another port: $PROG -port <n>"
    fi
  fi
  VITE_PORT=$port
}

# ---- clean ------------------------------------------------------------------

clean_outputs() {
  local rel p parent real
  info "Cleaning generated dev outputs in $DESKTOP_DIR"
  for rel in bin/orch.dev.app bin/orch .task frontend/node_modules/.vite; do
    p=$DESKTOP_DIR/$rel
    if [ ! -e "$p" ] && [ ! -L "$p" ]; then
      continue
    fi
    if [ -L "$p" ]; then
      warn "skipping desktop/$rel: it is a symlink"
      continue
    fi
    parent=$(cd -P "$(dirname "$p")" && pwd)
    real=$parent/$(basename "$p")
    case $real in
      "$DESKTOP_DIR"/?*) ;;
      *) warn "skipping desktop/$rel: resolves outside $DESKTOP_DIR ($real)"; continue ;;
    esac
    rm -rf -- "$real"
    ok "removed desktop/$rel"
  done
}

# ---- main -------------------------------------------------------------------

check_tools
check_running

if [ -n "$RUNNING" ]; then
  if [ "$CHECK_ONLY" = 1 ] && [ "$CLEAN" = 0 ]; then
    warn "$RUNNING"
    hint "$RUNNING_HINT"
  else
    bad "$RUNNING"
    hint "$RUNNING_HINT"
    die "refusing to start wails3 dev"
  fi
else
  ok "no dev session running; Vite port $VITE_PORT is free"
fi

if [ "$FAILED" = 1 ]; then
  die "fix the failures above, then run $PROG again"
fi

if [ "$CLEAN" = 1 ]; then
  clean_outputs
fi

if [ "$CHECK_ONLY" = 1 ]; then
  info "All prerequisites present (--check: not launching)"
  exit 0
fi

if [ "$WAILS_NEEDS_INSTALL" = 1 ]; then
  info "Installing wails3 $WAILS_PIN: go install github.com/wailsapp/wails/v3/cmd/wails3@$WAILS_PIN"
  (cd "$DESKTOP_DIR" && go install "github.com/wailsapp/wails/v3/cmd/wails3@$WAILS_PIN") \
    || die "go install of wails3 $WAILS_PIN failed"
  hash -r
  have wails3 || die "wails3 installed but not on PATH ($(go env GOPATH)/bin)"
  ok "wails3 $(wails3_version) ($(command -v wails3))"
fi

# Not fatal: the app runs without them, only a connect to a server fails, and
# the app looks for them again on each connect, so building them later works.
if [ "$SERVER_NEEDS_BUILD" = 1 ]; then
  info "Building the server binaries: wails3 task build:server in desktop/ (four cross-compiles of orch)"
  if (cd "$DESKTOP_DIR" && wails3 task build:server); then
    ok "server binaries built (desktop/bin/server)"
  else
    warn "wails3 task build:server failed: the app runs, but connecting to a server will fail"
    hint "fix the error above, then run \`wails3 task build:server\` in desktop/; the running app picks it up on the next connect"
  fi
fi

info "Starting wails3 dev in desktop/ (Vite on port $VITE_PORT; Ctrl+C to stop)"
cd "$DESKTOP_DIR"
exec wails3 dev ${PASS[@]+"${PASS[@]}"}
