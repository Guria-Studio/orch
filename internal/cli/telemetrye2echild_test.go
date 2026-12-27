package cli

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
)

// The environment that makes the test binary a server's orch (E2EChild).
const (
	E2EChildEnv = "ORCH_E2E_CHILD"
	E2EDSNEnv   = "ORCH_E2E_DSN"
	E2ECertEnv  = "ORCH_E2E_CERT"
	E2EVersion  = "v1.2.3"
)

// E2EPoison is what the daemon's crash says, and no report may.
var E2EPoison = []string{"hunter2", "acme-secret"}

//go:noinline
func boomInTheDaemon() { panic(strings.Join(E2EPoison, " ")) }

// E2EChild runs orch as a release on a server would, its collector the test's.
// SIGUSR1 crashes it.
func E2EChild(args []string) int {
	cert, err := base64.StdEncoding.DecodeString(os.Getenv(E2ECertEnv))
	if err != nil {
		return 3
	}
	parsed, err := x509.ParseCertificate(cert)
	if err != nil {
		return 3
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	capture.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	here := func(release, off bool, err error) telemetry.Conditions {
		c := choice.Current(release, off, err)
		c.Testing, c.CI, c.Destination = false, false, os.Getenv(E2EDSNEnv)
		return c
	}
	capture.Current, telemetryConditions = here, here

	crash := make(chan os.Signal, 1)
	signal.Notify(crash, syscall.SIGUSR1)
	go func() {
		<-crash
		boomInTheDaemon()
	}()
	return Run(E2EVersion, args)
}
