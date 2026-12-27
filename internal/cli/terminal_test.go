package cli

import (
	"os"
	"testing"
)

// /dev/null is a character device and nobody reads it: `2>/dev/null` must not
// count as a person who was shown something.
func TestDevNullIsNoTerminal(t *testing.T) {
	f, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if isTerminal(f) {
		t.Error(os.DevNull + " reads as a terminal")
	}
}
