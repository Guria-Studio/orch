package appcapture

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDocumentedLimits(t *testing.T) {
	doc, err := os.ReadFile("../../../../docs/TELEMETRY.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{
		fmt.Sprintf("| Errors the app's window reports in a minute, at most | %d |", windowPerMinute),
		fmt.Sprintf("| The app's first send after it starts | %d min |", int(First/time.Minute)),
		fmt.Sprintf("| ... and then it tries again every | %d min |", int(Every/time.Minute)),
	} {
		if !strings.Contains(string(doc), "\n"+row+"\n") {
			t.Errorf("docs/TELEMETRY.md lacks the row %q", row)
		}
	}
}
