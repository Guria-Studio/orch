# orch desktop

orch's desktop app (phase 1): every project's dashboard in one window, a tray
icon with the number of running tasks, system notifications when a project
gets a blocked task or finishes a run, and conversations with ACP agents
(Claude, Codex, Gemini, OpenCode… — any agent in `acp.agents` or orch's ACP
registry) inside the window, where you answer each permission request.

It is its own Go module so the `orch` CLI stays free of cgo and of Wails.
Wails v3 builds with `-tags purego`, so no C toolchain is needed either, on
any OS.

## Use

1. Open the app and pick your projects in **Setup**: a folder or a glob of
   folders with orch projects, e.g. `~/code/*`. The list is saved in
   `orch/desktop.json` under your user config directory.
2. **Projects** is the portfolio dashboard (`orch dashboard --portfolio`),
   served inside the app: there is no listener, nothing is reachable from
   outside the window.
3. **Conversation**: choose a project and an agent (`<id>[/<model>]`, e.g.
   `claude-acp` or `codex-acp/gpt-5.6-luna`), then Start. The agent works in
   the project's folder with orch's MCP tools when `orch` is on your PATH.
   Each permission request shows as a card with the agent's own options;
   *always allow* is kept by the agent, not by orch. **Stop** cancels the
   turn, **End** stops the agent.

The app takes your login shell's PATH at start, so agents installed with
Homebrew, npm or uv are found when it is opened from the Finder.

## Build

```sh
make web                                    # the dashboard's SPA, embedded
sh desktop/scripts/package-macos.sh 0.1.0   # desktop/dist/orch.app and orch-macos.zip
```

On macOS the binary is universal (arm64 + amd64). Elsewhere the script builds
the arm64 app only, as a check. Tests:

```sh
cd desktop && CGO_ENABLED=0 go test -tags purego ./...
```

## Signing and notarization (CI)

`.github/workflows/desktop.yml` builds `orch.app` on macOS for every PR that
touches the app, and uploads `orch-macos.zip` as the run's artifact. PR
builds are always unsigned: the secrets never run next to code under review.
A push to main signs the app with your Developer ID and notarizes it
(`desktop/scripts/sign-macos.sh`), with these repository secrets visible to
that one step only; without them it stays unsigned and macOS asks for
right-click → Open the first time.

| Secret | What |
| --- | --- |
| `MACOS_CERT_P12` | Developer ID Application certificate with its private key, exported as .p12, then `base64 -i cert.p12` |
| `MACOS_CERT_PASSWORD` | the .p12's export password |
| `MACOS_SIGN_IDENTITY` | e.g. `Developer ID Application: Your Name (TEAMID)` |
| `APPLE_API_KEY_P8` | App Store Connect API key (Users and Access → Integrations, role Developer), `base64 -i AuthKey_XXXX.p8` |
| `APPLE_API_KEY_ID` | the key's id |
| `APPLE_API_ISSUER` | the issuer id shown above the keys |

The bundle id is `us.tryorch.desktop` (`desktop/Info.plist`).
