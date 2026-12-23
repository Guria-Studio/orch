package doctor

import (
	"os"
	"testing"

	"github.com/Guria-Studio/orch/internal/testenv"
)

// The checks run the CLIs they find: only testdata/fakebin's, never one
// installed on the machine (#826).
func TestMain(m *testing.M) { os.Exit(testenv.Run(m)) }
