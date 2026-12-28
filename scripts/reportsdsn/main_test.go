package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"text/template"

	"gopkg.in/yaml.v3"
)

const dsn = "https://public@collector.example/7"

func TestAddressAlone(t *testing.T) {
	var out bytes.Buffer
	if err := check("", nil, false, false, &out); err != nil || !strings.HasPrefix(out.String(), "::warning::") {
		t.Errorf("no address: %q, %v; want a warning and no failure", out.String(), err)
	}
	if err := check(dsn, nil, false, false, &out); err != nil {
		t.Errorf("%q refused: %v", dsn, err)
	}
	for _, bad := range []string{dsn + "\n", "http://public@localhost/7", "https://collector.example/7", "hunter2"} {
		err := check(bad, nil, false, false, &out)
		if err == nil || strings.Contains(err.Error(), bad) {
			t.Errorf("%q: %v; want a failure that does not repeat it", bad, err)
		}
	}
}

// releaseLDFlags is .goreleaser.yaml's ldflags as goreleaser renders them.
func releaseLDFlags(t *testing.T, tag, address string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Builds []struct{ LDFlags []string }
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	funcs := template.FuncMap{"envOrDefault": func(name, other string) string {
		if name == variable && address != "" {
			return address
		}
		return other
	}}
	var out strings.Builder
	tmpl := template.Must(template.New("ldflags").Funcs(funcs).Parse(strings.Join(config.Builds[0].LDFlags, " ")))
	if err := tmpl.Execute(&out, map[string]string{"Tag": tag}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// The flags of the release, on the real program: a renamed variable, a lost
// -trimpath or an address that is not the variable's stops the release.
func TestBuiltProgram(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("builds orch")
	}
	dir := t.TempDir()
	build := func(name string, args ...string) string {
		t.Helper()
		out := filepath.Join(dir, name)
		cmd := exec.Command("go", append(append([]string{"build", "-o", out}, args...), "./cmd/orch")...)
		cmd.Dir = filepath.Join("..", "..")
		if msg, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build: %v\n%s", err, msg)
		}
		return out
	}
	flags := releaseLDFlags(t, "v9.9.9", dsn)
	good := build("good", "-trimpath", "-ldflags="+flags)

	var out bytes.Buffer
	if err := check(dsn, []string{good}, true, false, &out); err != nil {
		t.Fatalf("a release's program: %v", err)
	}
	program, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	if _, err := z.Write(program); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	gz := filepath.Join(dir, "good.gz")
	if err := os.WriteFile(gz, packed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := check(dsn, []string{gz}, true, false, &out); err != nil {
		t.Errorf("the same, gzipped: %v", err)
	}

	refused := func(name, address, file string, run bool, want string) {
		t.Helper()
		if err := check(address, []string{file}, run, false, &out); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v; want a failure saying %q", name, err, want)
		}
	}
	refused("another address", "https://public@other.example/7", good, false, "does not carry")
	refused("no -trimpath", dsn, build("untrimmed", "-ldflags="+flags), false, "without -trimpath")
	// -X of a name that is not there is silently nothing.
	renamed := strings.Replace(flags, "choice.destination=", "choice.gone=", 1)
	refused("no such variable", dsn, build("renamed", "-trimpath", "-ldflags="+renamed), false, "does not carry")
	rc := build("rc", "-trimpath", "-ldflags="+releaseLDFlags(t, "v9.9.9-rc1", dsn))
	if err := check(dsn, []string{rc}, true, false, &out); err != nil {
		t.Errorf("a pre-release: %v", err)
	}
	// A `reports` dry run of release-desktop.yml stamps `git describe --long`:
	// it carries the address and, by -dev, is proven to send nothing.
	dry := build("dry", "-trimpath", "-ldflags="+releaseLDFlags(t, "v9.9.9-0-gabc1234", dsn))
	if err := check(dsn, []string{dry}, true, true, &out); err != nil {
		t.Errorf("a dry run's program: %v", err)
	}
	if err := check(dsn, []string{good}, true, true, &out); err == nil || !strings.Contains(err.Error(), "could send") {
		t.Errorf("a release taken for a dry run: %v", err)
	}
	// Carried, and yet not a release: only running it tells.
	refused("not a release", dsn, build("dev", "-trimpath", "-ldflags="+releaseLDFlags(t, "dev", dsn)), true, "dev-build")
}
