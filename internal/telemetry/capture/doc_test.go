package capture

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDocumentedLimits(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/TELEMETRY.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{
		fmt.Sprintf("| Least time between two sends from one computer | %d hour |", int(every/time.Hour)),
		fmt.Sprintf("| On a server, a command's question to the daemon as it starts | %g s |", startWait.Seconds()),
		fmt.Sprintf("| ... and when an error happens | %g s |", askWait.Seconds()),
		fmt.Sprintf("| A crash of a server's daemon waits for an answer at most | %d hours |", int(unanswered/time.Hour)),
	} {
		if !strings.Contains(string(doc), "\n"+row+"\n") {
			t.Errorf("docs/TELEMETRY.md lacks the row %q", row)
		}
	}
}
