#!/bin/sh
# Asks the built app what an installed one asks it before putting it in its
# place (docs/RELEASING.md, "The self-check flag is frozen"):
#   sh desktop/scripts/self-check.sh <path/to/orch.app> <tag>
# It must exit 0 with the tag on a line of its own, within SELF_CHECK_SECONDS.
set -eu
app=$1
tag=$2

fail() {
	echo "::error::self-check: $1" >&2
	exit 1
}

# macOS has no timeout(1), and an alarm kept across exec does nothing to a
# program that ignores SIGALRM, as a Go one does. So a parent waits, and then
# SIGKILLs the app's process group: it and whatever it started, also what it
# left behind holding the output after answering.
# shellcheck disable=SC2016 # Perl's variables, not the shell's
limited='
my $seconds = shift;
my $pid = fork // die "$!\n";
if (!$pid) { setpgrp(0, 0); exec @ARGV; die "$!\n" }
setpgrp($pid, $pid);
$SIG{ALRM} = sub { kill "KILL", -$pid };
alarm $seconds;
waitpid $pid, 0;
my $status = $?;
kill "KILL", -$pid;
exit($status ? 1 : 0);
'
out=$(perl -e "$limited" "${SELF_CHECK_SECONDS:-60}" "$app/Contents/MacOS/orch" --self-check) ||
	fail "the app did not answer --self-check"
printf '%s\n' "$out" | grep -Fqx "$tag" || fail "the app answered '$(printf '%s' "$out" | head -c 200)', not $tag"
echo "self-check: $tag"
