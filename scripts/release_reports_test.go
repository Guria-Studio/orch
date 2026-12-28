// Guards of the collector's address in published releases (docs/RELEASING.md):
// the three places that compile it in, and the checks before publishing.
// scripts/reportsdsn's tests run the checks on a built program.
package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"text/template"

	"github.com/Guria-Studio/orch/internal/update"
	"gopkg.in/yaml.v3"
)

const (
	reportsFlag = "-X github.com/Guria-Studio/orch/internal/telemetry/choice.destination="
	// What the workflows give the variable: a tag's build, or nothing.
	reportsCLI     = "${{ startsWith(github.ref, 'refs/tags/v') && vars.ORCH_REPORTS_DSN || '' }}"
	reportsDesktop = "${{ (steps.v.outputs.is_tag == 'true' || steps.v.outputs.reports == 'true') && vars.ORCH_REPORTS_DSN || '' }}"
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
	if want := "steps.v.outputs.is_tag == 'true' || steps.v.outputs.reports == 'true'"; first.If != want {
		t.Errorf("the address is checked if %q, want %q", first.If, want)
	}
	for _, s := range []workflowStep{first, bundle} {
		if got := s.Env["REPORTS"]; got != "${{ steps.v.outputs.reports }}" {
			t.Errorf("%s: REPORTS is %q", s.Name, got)
		}
	}
	for _, want := range []string{
		`lipo "$app/Contents/MacOS/orch" -thin x86_64`, `lipo "$app/Contents/MacOS/orch" -thin arm64`,
		`"$thin/app-x86_64" "$thin/app-arm64"`,
		"orch_darwin_amd64.gz", "orch_darwin_arm64.gz", "orch_linux_amd64.gz", "orch_linux_arm64.gz",
		`reportsdsn -run $dev "$server/orch_darwin_$arch.gz"`,
		"dev=\"\"\n", `if [ "$REPORTS" = true ]; then dev=-dev; fi`,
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

// The dry run with the address: off unless asked for, never published, and its
// version is no release, so what it builds reports nothing. The step's script
// is run as the runner would, in a repository of its own.
func TestReportsDryRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a POSIX shell")
	}
	var on struct {
		On struct {
			Dispatch struct {
				Inputs map[string]struct {
					Type    string
					Default any
				}
			} `yaml:"workflow_dispatch"`
		}
	}
	if err := yaml.Unmarshal([]byte(readRepo(t, ".github/workflows/release-desktop.yml")), &on); err != nil {
		t.Fatal(err)
	}
	if in := on.On.Dispatch.Inputs["reports"]; in.Type != "boolean" || in.Default != false {
		t.Errorf("the reports input is %+v, want a boolean that is off", in)
	}
	wf := readReleaseWorkflow(t)
	if got := wf.Jobs["publish"].If; !strings.Contains(got, "!inputs.reports &&") {
		t.Errorf("the publish job can run for a reports build: %q", got)
	}
	if got := wf.Jobs["missing"].If; !strings.Contains(got, "inputs.publish && !inputs.reports") {
		t.Errorf("a refused reports run opens an issue for a missing app: %q", got)
	}
	_, version := wf.step(t, "Version")
	if got := version.Env["REPORTS_INPUT"]; got != "${{ inputs.reports }}" {
		t.Errorf("REPORTS_INPUT is %q", got)
	}

	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "c"},
		{"-c", "tag.gpgsign=false", "tag", "v1.2.3"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run := func(event, ref, publish, reports string) (map[string]string, string, error) {
		t.Helper()
		output := filepath.Join(t.TempDir(), "output")
		cmd := exec.Command("bash", "-c", version.Run)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+output, "GITHUB_REF=refs/tags/v1.2.3",
			"EVENT="+event, "REF_INPUT="+ref, "PUBLISH_INPUT="+publish, "REPORTS_INPUT="+reports)
		log, err := cmd.CombinedOutput()
		values := map[string]string{}
		b, _ := os.ReadFile(output)
		for _, line := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				values[k] = v
			}
		}
		return values, string(log), err
	}

	for _, ref := range []string{"", "v1.2.3"} {
		got, log, err := run("workflow_dispatch", ref, "true", "true")
		if err == nil || !strings.Contains(log, "never published") || len(got) != 0 {
			t.Errorf("publish and reports, ref %q: %v, %v\n%s", ref, err, got, log)
		}
		got, log, err = run("workflow_dispatch", ref, "false", "true")
		if err != nil || got["reports"] != "true" || got["publish"] != "false" || got["is_tag"] != "false" {
			t.Errorf("reports, ref %q: %v, %v\n%s", ref, err, got, log)
		}
		if v := got["version"]; !strings.HasPrefix(v, "v1.2.3-0-g") || update.IsRelease(v) {
			t.Errorf("reports, ref %q: version %q would report as a release", ref, v)
		}
	}
	for _, c := range []struct{ event, ref, publish, reports string }{
		{"workflow_dispatch", "", "false", "false"}, {"workflow_dispatch", "v1.2.3", "true", "false"},
		{"push", "", "", "true"}, {"pull_request", "", "", "true"},
	} {
		got, log, err := run(c.event, c.ref, c.publish, c.reports)
		if err != nil || got["reports"] != "false" {
			t.Errorf("%+v: %v, reports %q\n%s", c, err, got["reports"], log)
		}
		if c.event != "push" && c.ref == "" && got["is_tag"] != "false" {
			t.Errorf("%+v: counts as a tag, so it would get the address", c)
		}
	}

	// Asked for and not there: the run stops, where a tag's only warns.
	_, check := wf.step(t, "Check the collector's address")
	for _, address := range []string{"", "https://k@collector.example/1"} {
		cmd := exec.Command("bash", "-c", check.Run)
		cmd.Dir = t.TempDir() // no scripts/reportsdsn
		cmd.Env = append(os.Environ(), "REPORTS=true", "ORCH_REPORTS_DSN="+address)
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "::error::reports needs") {
			t.Errorf("address %q, no check in the ref: %v\n%s", address, err, out)
		}
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "scripts", "reportsdsn"), 0o750); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", check.Run)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "REPORTS=true", "ORCH_REPORTS_DSN=")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "::error::reports needs") {
		t.Errorf("reports with no address: %v\n%s", err, out)
	}
}
