package engine

import (
	"fmt"
	"strings"
	"testing"
)

// As contract's TestAnEnvironmentIsNeverPrinted, for the spawn's own field.
func TestASpawnRequestDoesNotPrintItsEnvironment(t *testing.T) {
	sr := SpawnRequest{Env: []string{"SOME_TOKEN=invented-value-7f3a"}}
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		got := fmt.Sprintf(verb, sr)
		if strings.Contains(got, "SOME_TOKEN") || !strings.Contains(got, "1 variables") {
			t.Errorf("%s prints the environment", verb)
		}
	}
}
