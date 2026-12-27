package dashboard

import (
	"os"
	"strings"
	"testing"
)

// Every HTTP server here reports a handler's panic: each http.Server's Handler
// is wrapped in capture.HTTP, which has its own tests.
func TestServersReportPanics(t *testing.T) {
	for _, file := range []string{"server.go", "portfolioserver.go", "welcome.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if n, wrapped := strings.Count(string(b), "Handler:"), strings.Count(string(b), "Handler:           capture.HTTP(")+strings.Count(string(b), "Handler: capture.HTTP("); n == 0 || n != wrapped {
			t.Errorf("%s: %d of %d servers report", file, wrapped, n)
		}
	}
}
