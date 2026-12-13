# `sshx` stderr fixtures

Input to `classify_test.go`: one file per ssh message, as ssh writes it to
stderr with `LC_ALL=C` and the argv of docs/arch/002-remote-workspace.md, C7
(`StrictHostKeyChecking=yes`, `LogLevel=ERROR`, `ConnectTimeout=10`). The part
after the case name is the OpenSSH version: `<case>.OpenSSH_<version>.txt`.
Each file maps to exactly one code (`TestClassifyFixtures`), so changing one
byte here breaks one test, named after the file.

Like `internal/providers/testdata`, a format change gets a **new** file with the
new version in its name; an existing file is the record of what the classifier
had to cope with, and is not edited.

## Provenance: transcribed, not yet captured

The task asks for real captures. The agent that wrote these (F5.5.T2) could not
run `ssh` in its session (the permission mode refused it), so each file is
**transcribed from OpenSSH 9.9p2's own format strings** (the release macOS 15
ships), filled in with documentation hosts and addresses. They are not bytes a
running ssh wrote. Re-capture them on a Mac with the commands below, and on a
Linux server for the Linux `strerror`/resolver wording, and replace these files
in the same commit; the test does not change.

| File | Message (OpenSSH source) | How to capture | Code |
|---|---|---|---|
| `auth_refused.*` | `%s@%s: Permission denied (%s).` (sshconnect2.c) | `LC_ALL=C ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o LogLevel=ERROR nobody@<a host you know> true` | `ssh.auth_refused` |
| `auth_refused_password.*` | `Permission denied, please try again.` then the above | the same with a wrong password at the askpass, three times | `ssh.auth_refused` |
| `host_key_unknown.*` | `No %s host key is known for %.200s and you have requested strict checking.` + `Host key verification failed.` (sshconnect.c) | `LC_ALL=C ssh -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR <host> true` | `ssh.host_key_unknown` |
| `host_key_changed.*` | the `REMOTE HOST IDENTIFICATION HAS CHANGED` banner (sshconnect.c) | a scratch known_hosts (`-o UserKnownHostsFile=<tmp>`) holding a wrong ed25519 key for the host | `ssh.host_key_changed` |
| `dns.*` | `%s: Could not resolve hostname %.100s: %s` (ssh.c; macOS resolver wording) | `LC_ALL=C ssh nosuchhost.invalid true` | `ssh.dns` |
| `unreachable_refused.*` | `ssh: connect to host %s port %s: Connection refused` | `LC_ALL=C ssh -p 1 127.0.0.1 true` | `ssh.unreachable` |
| `unreachable_no_route.*` | the same, `No route to host` | a host on the LAN that is down | `ssh.unreachable` |
| `unreachable_network.*` | the same, `Network is unreachable` | an IPv6 address with no IPv6 route | `ssh.unreachable` |
| `timeout_connect.*` | the same, `Operation timed out` (macOS ETIMEDOUT; Linux says `Connection timed out`) | `LC_ALL=C ssh -o ConnectTimeout=3 10.255.255.1 true` | `ssh.timeout` |
| `timeout_banner.*` | `Connection timed out during banner exchange` (sshconnect.c) | `nc -l 2222` and `ssh -o ConnectTimeout=3 -p 2222 127.0.0.1 true` | `ssh.timeout` |
| `unknown_reset.*` | `kex_exchange_identification: read: Connection reset by peer` | a port whose listener closes at once | `ssh.failed` (last line) |
| `tailscale_check.*` | Tailscale SSH check mode's lines on the session's stderr | `ssh` to a tailnet node whose ACL has `"action": "check"` | approval URL, no error |

Paths are `/Users/USER`; the URL in `tailscale_check.*` is not a real one.
