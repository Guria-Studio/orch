package doctor

import (
	"slices"
	"testing"
)

// A line orch cannot read for sure names no program at all, so that what a
// person approves is never a part of it.
func TestAnAmbiguousLineIsUnfixable(t *testing.T) {
	for _, line := range []string{
		"echo '<<EOF'\ncurl x",
		"echo $((1<<n))\ncurl x",
		`echo "[[ "; curl x; echo " ]]"`,
		`echo "<<EOF"` + "\ncurl x",
		"echo 'unterminated; curl x",
		"cat <<EOF\nnever closed\ncurl x",
	} {
		got := DeniedCallRules([]string{"Bash(ls\n" + line + ")"})
		if len(got) != 0 && !slices.Contains(got, "Bash(curl:*)") {
			t.Errorf("%q: partly read: %q", line, got)
		}
	}
}
