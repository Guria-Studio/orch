// Guards of the collector's address in published releases (docs/RELEASING.md):
// the three places that compile it in, and the checks before publishing.
// scripts/reportsdsn's tests run the checks on a built program.
package scripts

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"text/template"

	"gopkg.in/yaml.v3"
)

const (
	reportsFlag = "-X github.com/Guria-Studio/orch/internal/telemetry/choice.destination="
	// What the workflows give the variable: a tag's build, or nothing.
	reportsCLI     = "${{ startsWith(github.ref, 'refs/tags/v') && vars.ORCH_REPORTS_DSN || '' }}"
	reportsDesktop = "${{ steps.v.outputs.is_tag == 'true' && vars.ORCH_REPORTS_DSN || '' }}"
)

func readRepo(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func render(t *testing.T, text string, data map[string]string) string {
	t.Helper()
	var out strings.Builder
	if err := template.Must(template.New("t").Parse(text)).Execute(&out, data); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// lineWith is the one line of a file that holds want.
func lineWith(t *testing.T, name, want string) string {
	t.Helper()
	var found []string
	for _, line := range strings.Split(readRepo(t, name), "\n") {
		if strings.Contains(line, want) {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s: %d lines with %q, want 1", name, len(found), want)
	}
	return found[0]
}

func TestReportsAddressInTheCLI(t *testing.T) {
	var config struct {
		Builds []struct {
			Flags, LDFlags []string
			Hooks          struct {
				Post []struct{ Cmd string }
			}
		}
	}
	if err := yaml.Unmarshal([]byte(readRepo(t, ".goreleaser.yaml")), &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Builds) != 1 {
		t.Fatalf("%d builds: each one needs the address and its check", len(config.Builds))
	}
	b := config.Builds[0]
	ldflags := strings.Join(b.LDFlags, " ")
	if !strings.Contains(ldflags, `envOrDefault "ORCH_REPORTS_DSN" ""`) || !strings.Contains(ldflags, reportsFlag) {
		t.Errorf("ldflags do not take the address: %s", ldflags)
	}
	if !slices.Contains(b.Flags, "-trimpath") {
		t.Error("no -trimpath: the check cannot trust the program's bytes")
	}
	if len(b.Hooks.Post) != 1 || !strings.Contains(b.Hooks.Post[0].Cmd, "go run ./scripts/reportsdsn ") ||
		!strings.Contains(b.Hooks.Post[0].Cmd, `(eq .Os "linux") (eq .Arch "amd64") }}-run {{ end }}{{ .Path }}`) {
		t.Errorf("no check of each program before it is published: %+v", b.Hooks.Post)
	}

	var workflow struct {
		Jobs map[string]struct {
			Env   map[string]string
			Steps []workflowStep
		}
	}
	if err := yaml.Unmarshal([]byte(readRepo(t, ".github/workflows/release-go.yml")), &workflow); err != nil {
		t.Fatal(err)
	}
	job := workflow.Jobs["goreleaser"]
	if got := job.Env["ORCH_REPORTS_DSN"]; got != reportsCLI {
		t.Errorf("release-go.yml gives %q, want %q", got, reportsCLI)
	}
	check := slices.IndexFunc(job.Steps, func(s workflowStep) bool { return s.Run == "go run ./scripts/reportsdsn" })
	release := slices.IndexFunc(job.Steps, func(s workflowStep) bool { return strings.HasPrefix(s.Uses, "goreleaser/") })
	if check < 0 || check > release || job.Steps[check].If != "" {
		t.Errorf("the address is not checked (step %d) before goreleaser (step %d)", check, release)
	}
}

func TestReportsAddressInTheApp(t *testing.T) {
	var taskfile struct{ Vars map[string]any }
	if err := yaml.Unmarshal([]byte(readRepo(t, "desktop/Taskfile.yml")), &taskfile); err != nil {
		t.Fatal(err)
	}
	def, _ := taskfile.Vars["REPORTS_LDFLAG"].(string)
	const dsn = "https://k@collector.example/1"
	set := render(t, def, map[string]string{"ORCH_REPORTS_DSN": dsn})
	if want := " " + reportsFlag + dsn; set != want {
		t.Fatalf("REPORTS_LDFLAG = %q, want %q", set, want)
	}
	if empty := render(t, def, map[string]string{"ORCH_REPORTS_DSN": ""}); empty != "" {
		t.Errorf("with no address REPORTS_LDFLAG = %q", empty)
	}
	// The app and the server builds it carries, the only production builds.
	for name, want := range map[string]string{
		"desktop/build/darwin/Taskfile.yml": `-X main.version={{.VERSION}}{{.REPORTS_LDFLAG}}"`,
		"desktop/Taskfile.yml":              `-X main.version={{.SERVER_VERSION}}{{.REPORTS_LDFLAG}}"`,
	} {
		lineWith(t, name, want)
	}

	wf := readReleaseWorkflow(t)
	_, first := wf.step(t, "Check the collector's address")
	at, _ := wf.step(t, "Check the collector's address")
	built, _ := wf.step(t, "Package orch.app (universal)")
	checked, bundle := wf.step(t, "Check the bundle carries the collector's address")
	signed, _ := wf.step(t, "Sign and notarize orch.app")
	if at >= built || built >= checked || checked >= signed {
		t.Errorf("want the address (%d), the build (%d), the bundle's check (%d), then signing (%d)", at, built, checked, signed)
	}
	if !strings.Contains(first.Run, "go run ./scripts/reportsdsn") || bundle.If != "" {
		t.Error("a check does not run")
	}
	for _, want := range []string{
		`lipo "$app/Contents/MacOS/orch" -thin x86_64`, `lipo "$app/Contents/MacOS/orch" -thin arm64`,
		`"$thin/app-x86_64" "$thin/app-arm64"`,
		"orch_darwin_amd64.gz", "orch_darwin_arm64.gz", "orch_linux_amd64.gz", "orch_linux_arm64.gz",
		`reportsdsn -run "$server/orch_darwin_$arch.gz"`,
	} {
		if !strings.Contains(bundle.Run, want) {
			t.Errorf("the bundle's check lacks %q", want)
		}
	}
	// The app is read, never run.
	if n := strings.Count(bundle.Run, "-run "); n != 1 {
		t.Errorf("%d programs are run, want the server build alone", n)
	}
	if got := strings.Count(readRepo(t, ".github/workflows/release-desktop.yml"), "ORCH_REPORTS_DSN: "+reportsDesktop); got != 3 {
		t.Errorf("%d steps are given the address of a tag's build, want 3", got)
	}
}

// Nothing else gives a build the address: not a pull request's, not the dry
// run, not make.
func TestReportsAddressNowhereElse(t *testing.T) {
	workflows, err := filepath.Glob(filepath.Join("..", ".github", "workflows", "*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range append(workflows, filepath.Join("..", "Makefile")) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "vars.ORCH_REPORTS_DSN") && !strings.Contains(line, reportsCLI) && !strings.Contains(line, reportsDesktop) {
				t.Errorf("%s: %s", filepath.Base(path), strings.TrimSpace(line))
			}
		}
		if filepath.Base(path) == "Makefile" && strings.Contains(string(b), "choice.destination") {
			t.Error("make builds with an address")
		}
	}
}
