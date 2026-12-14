# install stderr fixtures

What `InstallScript` leaves on stderr when a step fails on a server, for
`ClassifyInstall` (install_test.go). Each file is the failing tool's message
followed by the script's own `ORCH-INSTALL <reason>` line.

- `no_space.stderr` — GNU coreutils `cat` hitting a full disk while it writes
  the upload (`cat: write error: No space left on device`), then the `write`
  marker. Written from coreutils' message format, not captured on a full disk.
- `quota.stderr` — GNU `mkdir` over quota (`Disk quota exceeded`, EDQUOT),
  then the `home_not_writable` marker. Written from the same format.

The other failures (read-only `~/.orch/bin`, noexec, bad checksum, a cut
upload) are produced live by running the script with the local `sh` in the
tests, not read from here.
