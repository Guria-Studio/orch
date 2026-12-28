// Tests for the scripts that publish the desktop app's update
// (.github/workflows/release-desktop.yml): the archive, the manifest, the
// uploads and their order, and the report of a release left without the app.
// The scripts run for real under sh; the macOS tools and `gh` are fakes on
// PATH that log each call.
package scripts

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	appTag  = "v1.2.3"
	appZip  = "orch-desktop_v1.2.3_macos_universal.zip"
	appDMG  = "orch-desktop_v1.2.3_macos_universal.dmg"
	appRepo = "Guria-Studio/orch"
)

// appEnv is a temporary folder with fake tools on PATH. Every fake appends its
// call to the log.
type appEnv struct {
	t         *testing.T
	dir, bin  string
	log       string
	extraVars []string
}

func newAppEnv(t *testing.T) *appEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh scripts")
	}
	dir := t.TempDir()
	e := &appEnv{t: t, dir: dir, bin: filepath.Join(dir, "bin"), log: filepath.Join(dir, "calls")}
	if err := os.MkdirAll(e.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *appEnv) fake(name, body string) {
	e.t.Helper()
	script := "#!/bin/sh\necho \"" + name + " $*\" >> \"$CALLS\"\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(e.bin, name), []byte(script), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

func (e *appEnv) write(path, content string) string {
	e.t.Helper()
	full := filepath.Join(e.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return full
}

func (e *appEnv) remove(path string) {
	e.t.Helper()
	if err := os.Remove(filepath.Join(e.dir, path)); err != nil {
		e.t.Fatal(err)
	}
}

// run runs a script of desktop/scripts and returns stdout, stderr and error.
func (e *appEnv) run(script string, args ...string) (string, string, error) {
	e.t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "desktop", "scripts", script))
	if err != nil {
		e.t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{abs}, args...)...)
	cmd.Dir = e.dir
	cmd.Env = append([]string{
		"PATH=" + e.bin + string(os.PathListSeparator) + "/usr/bin:/bin",
		"CALLS=" + e.log,
		"TMPDIR=" + e.dir,
		"HOME=" + e.dir,
	}, e.extraVars...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	return out.String(), errb.String(), err
}

func (e *appEnv) calls() string {
	b, _ := os.ReadFile(e.log)
	return string(b)
}

func sumOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func TestDesktopReleaseManifest(t *testing.T) {
	e := newAppEnv(t)
	e.write(appZip, "the app")
	out, errOut, err := e.run("update-manifest.sh", appTag, appZip)
	if err != nil {
		t.Fatalf("%v: %s", err, errOut)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	want := `{"archive":{"sha256":"` + sumOf("the app") + `","size":7,"url":"https://github.com/Guria-Studio/orch/releases/download/v1.2.3/` + appZip + `"},"schema":1,"url":"https://github.com/Guria-Studio/orch/releases/tag/v1.2.3","version":"v1.2.3"}`
	if b, _ := json.Marshal(got); string(b) != want {
		t.Errorf("manifest\n got %s\nwant %s", b, want)
	}

	e.write("empty.zip", "")
	for _, args := range [][]string{
		{"v1.2.3-rc1", appZip}, {"v1.2", appZip}, {"1.2.3", appZip}, {"v1.2.3\nv1.2.3", appZip}, {""},
		{appTag}, {appTag, "missing.zip"}, {appTag, "empty.zip"},
	} {
		out, _, err := e.run("update-manifest.sh", args...)
		if err == nil || out != "" {
			t.Errorf("%q: err=%v, printed %q; want a failure and no output", args, err, out)
		}
	}
}

// zipped is one entry of the archive the fake ditto makes.
type zipped struct {
	name string
	mode os.FileMode
	body string
}

// appPlist is an Info.plist that names orch as the program.
const appPlist = `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>orch</string></dict></plist>`

// asBuilt gives each name the mode and content the built app has there.
func asBuilt(names ...string) []zipped {
	var out []zipped
	for _, name := range names {
		z := zipped{name: name, mode: 0o644, body: "x"}
		switch {
		case strings.HasSuffix(name, "/"):
			z = zipped{name: name, mode: os.ModeDir | 0o755}
		case name == "orch.app/Contents/Info.plist":
			z.body = appPlist
		case name == "orch.app/Contents/MacOS/orch":
			z.mode = 0o755
		}
		out = append(out, z)
	}
	return out
}

// archiveEnv fakes ditto: making an archive copies a zip holding the given
// entries, extracting one creates <dir>/orch.app. `go` is the real one, so the
// archive is checked by the app's own code.
func archiveEnv(t *testing.T, entries ...zipped) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	fixture := filepath.Join(e.dir, "fixture.zip")
	f, err := os.Create(fixture)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, entry := range entries {
		h := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		h.SetMode(entry.mode)
		body, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(body, entry.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	e.write("orch.app/Contents/Info.plist", appPlist)
	e.fake("ditto", `case "$1" in
-c) for last; do :; done; cp "`+fixture+`" "$last" ;;
-x) mkdir "$4/orch.app" ;;
esac`)
	e.fake("codesign", `exit ${CODESIGN_EXIT:-0}`)
	e.fake("spctl", `exit ${SPCTL_EXIT:-0}`)
	e.fake("xcrun", `exit ${XCRUN_EXIT:-0}`)
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	// The script's HOME is the test's folder: go keeps its own caches.
	cache, err := exec.Command(goTool, "env", "GOCACHE", "GOMODCACHE", "GOPATH").Output()
	if err != nil {
		t.Fatal(err)
	}
	dirs := strings.Split(strings.TrimSpace(string(cache)), "\n")
	e.extraVars = []string{"GOCACHE=" + dirs[0], "GOMODCACHE=" + dirs[1], "GOPATH=" + dirs[2]}
	e.fake("go", `exec "`+goTool+`" "$@"`)
	return e
}

func TestDesktopReleaseArchive(t *testing.T) {
	good := []string{"orch.app/", "orch.app/Contents/Info.plist", "orch.app/Contents/MacOS/orch"}

	e := archiveEnv(t, asBuilt(good...)...)
	if _, errOut, err := e.run("update-archive.sh", "orch.app", "dist/"+appZip, "--verify"); err != nil {
		t.Fatalf("%v: %s", err, errOut)
	}
	body, err := os.ReadFile(filepath.Join(e.dir, "dist", appZip))
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile(filepath.Join(e.dir, "dist", appZip+".sha256"))
	if err != nil {
		t.Fatal(err)
	}
	if want := sumOf(string(body)) + "  " + appZip + "\n"; string(sum) != want {
		t.Errorf(".sha256 = %q, want %q", sum, want)
	}
	calls := e.calls()
	for _, want := range []string{"ditto -c -k --norsrc --keepParent orch.app", "codesign --verify --deep --strict", "spctl --assess --type execute", "xcrun stapler validate"} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in\n%s", want, calls)
		}
	}
	// What is checked is the copy that came out of the zip, not the source.
	for _, line := range strings.Split(calls, "\n") {
		if (strings.HasPrefix(line, "spctl ") || strings.HasPrefix(line, "xcrun ")) && !strings.Contains(line, "orch-zip.") {
			t.Errorf("checked something else than the extracted app: %s", line)
		}
	}

	// A dry run checks the entries only.
	e = archiveEnv(t, asBuilt(good...)...)
	if _, errOut, err := e.run("update-archive.sh", "orch.app", "dist/"+appZip); err != nil {
		t.Fatalf("%v: %s", err, errOut)
	}
	if c := e.calls(); strings.Contains(c, "spctl") || strings.Contains(c, "stapler") {
		t.Errorf("a dry run assessed the app:\n%s", c)
	}

	refused := func(name string, e *appEnv) {
		t.Helper()
		if _, _, err := e.run("update-archive.sh", "orch.app", "dist/"+appZip, "--verify"); err == nil {
			t.Errorf("%s: accepted", name)
		}
		for _, left := range []string{appZip, appZip + ".sha256"} {
			if _, err := os.Stat(filepath.Join(e.dir, "dist", left)); err == nil {
				t.Errorf("%s: left dist/%s", name, left)
			}
		}
	}
	for _, extra := range []string{"__MACOSX/x", "orch.app/Contents/._Info.plist", "README", "other.app/Contents/Info.plist"} {
		refused(extra, archiveEnv(t, asBuilt(append([]string{extra}, good...)...)...))
	}
	refused("no app inside", archiveEnv(t, asBuilt("orch.app/")...))

	// What the app's own check would refuse on a person's Mac is not published.
	for name, change := range map[string]func([]zipped) []zipped{
		"a program nobody can run": func(z []zipped) []zipped { z[2].mode = 0o644; return z },
		"a group may write":        func(z []zipped) []zipped { z[2].mode = 0o775; return z },
		"anyone may write":         func(z []zipped) []zipped { z[1].mode = 0o646; return z },
		"a link": func(z []zipped) []zipped {
			return append(z, zipped{name: "orch.app/Contents/link", mode: os.ModeSymlink | 0o755, body: "MacOS/orch"})
		},
		"no program": func(z []zipped) []zipped { return z[:2] },
	} {
		refused(name, archiveEnv(t, change(asBuilt(good...))...))
	}

	for _, v := range []string{"CODESIGN_EXIT=1", "SPCTL_EXIT=1", "XCRUN_EXIT=1"} {
		e := archiveEnv(t, asBuilt(good...)...)
		e.extraVars = append(e.extraVars, v)
		refused(v, e)
	}
}

// publishEnv is a dist/ folder as the package job leaves it and a fake gh. A
// download returns the uploaded zip, or REMOTE_ZIP's content when set.
func publishEnv(t *testing.T) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.write("dist/"+appDMG, "dmg")
	e.write("dist/"+appDMG+".sha256", "sum")
	e.write("dist/"+appZip, "the app")
	e.write("dist/"+appZip+".sha256", "sum")
	out, errOut, err := e.run("update-manifest.sh", appTag, "dist/"+appZip)
	if err != nil {
		t.Fatalf("manifest: %v: %s", err, errOut)
	}
	e.write("dist/desktop.json", out)
	e.fake("gh", `case "$1 $2" in
"release view")
	case "$*" in
	*isPrerelease*) echo "${PRERELEASE:-false}" ;;
	*) printf '%s\n' ${ASSETS:-} ;;
	esac ;;
"release upload") case "$*" in *"${FAIL_UPLOAD:-nothing-fails}"*) exit 1 ;; esac ;;
"release download")
	while [ $# -gt 0 ]; do [ "$1" = --dir ] && dir=$2; shift; done
	if [ -n "${REMOTE_ZIP:-}" ]; then printf %s "$REMOTE_ZIP" > "$dir/`+appZip+`"; else cp "dist/`+appZip+`" "$dir/"; fi ;;
esac`)
	e.extraVars = []string{"TAG=" + appTag, "DMG=" + appDMG, "GH_REPO=" + appRepo}
	return e
}

// ghWrites returns the gh calls that change the release, in order.
func ghWrites(e *appEnv) []string {
	var out []string
	for _, l := range strings.Split(e.calls(), "\n") {
		if strings.HasPrefix(l, "gh release upload") || strings.HasPrefix(l, "gh release delete") {
			out = append(out, l)
		}
	}
	return out
}

func TestDesktopReleasePublishOrder(t *testing.T) {
	e := publishEnv(t)
	e.extraVars = append(e.extraVars, "ASSETS=desktop.json "+appDMG)
	if _, errOut, err := e.run("publish-release.sh", "dist"); err != nil {
		t.Fatalf("%v: %s", err, errOut)
	}
	want := []string{
		"gh release delete-asset v1.2.3 desktop.json --yes",
		"gh release upload v1.2.3 dist/" + appDMG + " dist/" + appDMG + ".sha256 --clobber",
		"gh release upload v1.2.3 dist/" + appZip + " dist/" + appZip + ".sha256 --clobber",
		"gh release upload v1.2.3 dist/desktop.json --clobber",
	}
	if got := ghWrites(e); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// The uploaded archive is read back before the manifest names it.
	c := e.calls()
	if d, m := strings.Index(c, "gh release download"), strings.Index(c, "gh release upload v1.2.3 dist/desktop.json"); d < 0 || d > m {
		t.Errorf("the zip was not checked before the manifest:\n%s", c)
	}
}

func TestDesktopReleasePublishNoManifest(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*appEnv)
		fails bool
	}{
		{"the zip upload fails", func(e *appEnv) { e.extraVars = append(e.extraVars, "FAIL_UPLOAD="+appZip) }, true},
		{"the DMG upload fails", func(e *appEnv) { e.extraVars = append(e.extraVars, "FAIL_UPLOAD="+appDMG) }, true},
		{"the release has other bytes", func(e *appEnv) { e.extraVars = append(e.extraVars, "REMOTE_ZIP=other") }, true},
		{"the manifest is another version's", func(e *appEnv) { e.extraVars = append(e.extraVars, "TAG=v1.2.4") }, true},
		{"a manifest and no zip", func(e *appEnv) { e.remove("dist/" + appZip) }, true},
		{"a fork", func(e *appEnv) { e.extraVars = append(e.extraVars, "GH_REPO=someone/orch") }, false},
		{"a pre-release", func(e *appEnv) { e.extraVars = append(e.extraVars, "PRERELEASE=true") }, false},
	}
	for _, c := range cases {
		e := publishEnv(t)
		c.setup(e)
		_, errOut, err := e.run("publish-release.sh", "dist")
		if (err != nil) != c.fails {
			t.Errorf("%s: err=%v (%s), want failure %v", c.name, err, errOut, c.fails)
		}
		if strings.Contains(e.calls(), "dist/desktop.json") {
			t.Errorf("%s: published a manifest:\n%s", c.name, e.calls())
		}
	}

	// An unsigned run has only the DMG, and leaves an earlier signed run's
	// archive and manifest alone.
	e := publishEnv(t)
	for _, f := range []string{appZip, appZip + ".sha256", "desktop.json"} {
		e.remove("dist/" + f)
	}
	e.extraVars = append(e.extraVars, "ASSETS=desktop.json")
	if _, errOut, err := e.run("publish-release.sh", "dist"); err != nil {
		t.Fatalf("unsigned: %v: %s", err, errOut)
	}
	if got := ghWrites(e); len(got) != 1 || !strings.Contains(got[0], appDMG) {
		t.Errorf("unsigned: %q, want the DMG's upload only", got)
	}
}

func TestDesktopReleaseMissingIssue(t *testing.T) {
	for _, existing := range []string{"", "7"} {
		e := newAppEnv(t)
		e.fake("gh", `[ "$1 $2" = "issue list" ] && printf '%s\n' "`+existing+`"; exit 0`)
		e.extraVars = []string{"TAG=" + appTag, "GH_REPO=" + appRepo, "RUN_URL=https://example.test/run/1", "RUN_ID=1"}
		out, errOut, err := e.run("report-missing-app.sh")
		if err != nil {
			t.Fatalf("%v: %s", err, errOut)
		}
		if !strings.Contains(out, "::error::") {
			t.Errorf("no ::error:: in %q", out)
		}
		c := e.calls()
		for _, want := range []string{"The macOS app of v1.2.3 was not published", "https://example.test/run/1", "gh run rerun 1 --failed"} {
			if !strings.Contains(c, want) {
				t.Errorf("no %q in\n%s", want, c)
			}
		}
		created, commented := strings.Contains(c, "gh issue create"), strings.Contains(c, "gh issue comment 7")
		if existing == "" && (!created || commented) || existing != "" && (created || !commented) {
			t.Errorf("open issue %q: created=%v commented=%v", existing, created, commented)
		}
	}
}

// The logic above only counts if the workflow goes through it.
func TestDesktopReleaseWorkflow(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "release-desktop.yml"))
	if err != nil {
		t.Fatal(err)
	}
	wf := string(b)
	for _, want := range []string{
		"sh desktop/scripts/update-archive.sh", "sh desktop/scripts/update-manifest.sh",
		"sh desktop/scripts/publish-release.sh dist", "sh desktop/scripts/report-missing-app.sh",
		"needs: [package, publish]",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("release-desktop.yml has no %q", want)
		}
	}
	if strings.Contains(wf, "gh release upload") {
		t.Error("release-desktop.yml uploads by itself: publish-release.sh keeps the manifest last")
	}
}

type workflowStep struct {
	Name string            `yaml:"name"`
	ID   string            `yaml:"id"`
	If   string            `yaml:"if"`
	Uses string            `yaml:"uses"`
	Run  string            `yaml:"run"`
	Env  map[string]string `yaml:"env"`
}

type releaseWorkflow struct {
	Concurrency struct {
		Group string `yaml:"group"`
	} `yaml:"concurrency"`
	Jobs map[string]struct {
		If    string         `yaml:"if"`
		Steps []workflowStep `yaml:"steps"`
	} `yaml:"jobs"`
}

func readReleaseWorkflow(t *testing.T) releaseWorkflow {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "release-desktop.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf releaseWorkflow
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

// step returns the package job's step of that name, and its position.
func (wf releaseWorkflow) step(t *testing.T, name string) (int, workflowStep) {
	t.Helper()
	for i, s := range wf.Jobs["package"].Steps {
		if s.Name == name || (s.Name == "" && strings.HasPrefix(s.Uses, name)) {
			return i, s
		}
	}
	t.Fatalf("the package job has no step %q", name)
	return 0, workflowStep{}
}

// A tag's own run and a repair dispatched for it write the same release, so
// they queue behind each other.
func TestDesktopReleaseOneRunPerTag(t *testing.T) {
	// ref_name is the tag name on a tag push, as the dispatch's `ref` is.
	if got, want := readReleaseWorkflow(t).Concurrency.Group, "release-desktop-${{ inputs.ref || github.ref_name }}"; got != want {
		t.Errorf("concurrency group %q, want %q", got, want)
	}
}

// A zip that fails leaves the run red and the DMG published; a signature that
// fails publishes nothing.
func TestDesktopReleaseDMGDoesNotDependOnTheZip(t *testing.T) {
	wf := readReleaseWorkflow(t)
	sign, _ := wf.step(t, "Sign and notarize orch.app")
	dmg, dmgStep := wf.step(t, "Make the DMG")
	zip, _ := wf.step(t, "Zip the app and write the update manifest")
	uploaded, upload := wf.step(t, "actions/upload-artifact@")
	// The sourcemaps are kept last: failing to keep them stops nothing.
	maps, mapsStep := wf.step(t, "Keep the window's sourcemaps")
	if maps <= uploaded || !strings.Contains(mapsStep.If, "!cancelled()") {
		t.Errorf("want the sourcemaps (%d) after the DMG's upload (%d), with a condition of their own: if %q", maps, uploaded, mapsStep.If)
	}
	if sign >= dmg || dmg >= zip {
		t.Errorf("want sign (%d), then DMG (%d), then zip (%d)", sign, dmg, zip)
	}
	// Without a condition of its own, a step is skipped once one has failed.
	if dmgStep.If != "" {
		t.Errorf("the DMG step runs after a failed signature: if %q", dmgStep.If)
	}
	for _, want := range []string{"!cancelled()", "steps.dmg.outputs.name != ''"} {
		if !strings.Contains(upload.If, want) {
			t.Errorf("the artifact upload's if %q lacks %q", upload.If, want)
		}
	}
	for _, want := range []string{"!cancelled()", "needs.package.outputs.publish == 'true'", "needs.package.outputs.dmg != ''"} {
		if !strings.Contains(wf.Jobs["publish"].If, want) {
			t.Errorf("publish's if %q lacks %q", wf.Jobs["publish"].If, want)
		}
	}
}

// No secret at all is a fork: unsigned, as before. Some of them is a mistake
// that must not end in a green, unsigned release.
func TestDesktopReleaseSigningSecrets(t *testing.T) {
	_, step := readReleaseWorkflow(t).step(t, "Sign and notarize orch.app")
	names := []string{"MACOS_CERT_P12", "MACOS_CERT_PASSWORD", "MACOS_SIGN_IDENTITY", "APPLE_API_KEY_P8", "APPLE_API_KEY_ID", "APPLE_API_ISSUER"}
	run := func(set []string) (output, calls string, err error) {
		e := newAppEnv(t)
		e.write("desktop/scripts/sign-macos.sh", `echo sign-macos >> "$CALLS"`)
		script := e.write("step.sh", step.Run)
		out := e.write("output", "")
		cmd := exec.Command("bash", "-e", script)
		cmd.Dir = e.dir
		cmd.Env = []string{"PATH=/usr/bin:/bin", "CALLS=" + e.log, "GITHUB_OUTPUT=" + out}
		for _, n := range names {
			value := ""
			for _, s := range set {
				if s == n {
					value = "x"
				}
			}
			cmd.Env = append(cmd.Env, n+"="+value)
		}
		err = cmd.Run()
		b, readErr := os.ReadFile(out)
		if readErr != nil {
			t.Fatal(readErr)
		}
		return string(b), e.calls(), err
	}
	if out, calls, err := run(names); err != nil || out != "signed=true\n" || !strings.Contains(calls, "sign-macos") {
		t.Errorf("all secrets: %q %q %v", out, calls, err)
	}
	if out, calls, err := run(nil); err != nil || out != "signed=false\n" || calls != "" {
		t.Errorf("no secrets: %q %q %v", out, calls, err)
	}
	for i := range names {
		missing := append(append([]string{}, names[:i]...), names[i+1:]...)
		for _, set := range [][]string{missing, {names[i]}} {
			if out, calls, err := run(set); err == nil || out != "" || calls != "" {
				t.Errorf("only %v set: %q %q %v; want a failure", set, out, calls, err)
			}
		}
	}
}

// The app just built answers the self-check installed apps will ask it, with
// the tag: a release that would not is one no installed app can move to.
func TestDesktopReleaseSelfCheck(t *testing.T) {
	for name, c := range map[string]struct {
		program string
		ok      bool
	}{
		"the tag":               {program: "echo a warning; echo v1.2.3", ok: true},
		"another version":       {program: "echo v1.2.2"},
		"the tag inside a line": {program: "echo orch v1.2.3"},
		"a failure":             {program: "echo v1.2.3; exit 1"},
		"no answer":             {program: "exec sleep 30"},
		// Signals a program can ignore, as a Go one ignores SIGALRM; the
		// sleep is a child that holds the output.
		"signals ignored":          {program: "trap '' ALRM TERM HUP INT; sleep 30; echo v1.2.3"},
		"a child left on the pipe": {program: "sleep 30 & echo v1.2.3", ok: true},
		"the flag ignored":         {program: `[ "$1" = --self-check ] || echo v1.2.3`},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAppEnv(t)
			if err := os.Chmod(e.write("orch.app/Contents/MacOS/orch", "#!/bin/sh\n"+c.program+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			e.extraVars = []string{"SELF_CHECK_SECONDS=2"}
			began := time.Now()
			out, errs, err := e.run("self-check.sh", "orch.app", appTag)
			if took := time.Since(began); took > 15*time.Second {
				t.Errorf("took %s with a limit of 2 s", took)
			}
			if (err == nil) != c.ok {
				t.Errorf("self-check.sh: %v\n%s%s", err, out, errs)
			}
		})
	}
}

// Before the manifest, and after the DMG, which does not depend on it.
func TestDesktopReleaseSelfChecksBeforeTheManifest(t *testing.T) {
	_, zip := readReleaseWorkflow(t).step(t, "Zip the app and write the update manifest")
	check := strings.Index(zip.Run, "sh desktop/scripts/self-check.sh desktop/bin/orch.app \"$VERSION\"")
	if check < 0 || check > strings.Index(zip.Run, "update-manifest.sh") {
		t.Errorf("the app is not self-checked before the manifest is written:\n%s", zip.Run)
	}
}

// A step that hangs must not take the job, and the DMG, with it.
func TestDesktopReleaseZipStepIsBounded(t *testing.T) {
	data, err := os.ReadFile("../.github/workflows/release-desktop.yml")
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		Jobs map[string]struct {
			Steps []struct {
				Name, Uses, If string
				Timeout        int `yaml:"timeout-minutes"`
			}
		}
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	bounded, uploaded := false, false
	for _, s := range w.Jobs["package"].Steps {
		if s.Name == "Zip the app and write the update manifest" {
			bounded = s.Timeout > 0 && s.Timeout <= 15
		} else if bounded && strings.HasPrefix(s.Uses, "actions/upload-artifact@") {
			uploaded = strings.Contains(s.If, "!cancelled()")
		}
	}
	if !bounded || !uploaded {
		t.Errorf("zip step bounded %v, DMG uploaded after it fails %v", bounded, uploaded)
	}
}
