package workspace

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every code the seam emits has a message in en, es and pt (rule: desktop
// user-facing messages are Coded, in en, es and pt). The page translates
// code.<code> from desktop/frontend/src/i18n/parts/*.ts; the seam's own codes
// live in parts/remote.ts (arch 002, *Coded messages*), while files.* and
// git.* codes that travel through it keep their existing parts. This is the
// pattern of desktop/taskdiff_test.go TestTaskDiffCodesAreTranslated, over
// every part, so a code moved here from the desktop is still found.
func TestSeamCodesAreTranslated(t *testing.T) {
	emit := regexp.MustCompile(`NewCoded\(\s*"([a-z]+\.[a-z_.]+)"`)
	codes := map[string]bool{}
	// Walked and read through one root-scoped fs.FS, not by pathname (gosec G122).
	src := os.DirFS(".")
	err := fs.WalkDir(src, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := fs.ReadFile(src, path)
		if err != nil {
			return err
		}
		for _, m := range emit.FindAllStringSubmatch(string(b), -1) {
			codes[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !codes["remote.bad_target"] { // the regexp still finds what the sources emit
		t.Fatalf("found no remote.bad_target among %v", codes)
	}

	parts, err := filepath.Glob(filepath.Join("..", "..", "desktop", "frontend", "src", "i18n", "parts", "*.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) == 0 {
		t.Fatal("no i18n parts under desktop/frontend/src/i18n/parts")
	}
	dict := map[string]string{} // language -> its blocks of every part
	for _, f := range parts {
		b, err := os.ReadFile(f) // #nosec G304 -- the repo's own i18n parts
		if err != nil {
			t.Fatal(err)
		}
		for _, lang := range []string{"en", "es", "pt"} {
			dict[lang] += langBlock(string(b), lang)
		}
	}
	for code := range codes {
		for _, lang := range []string{"en", "es", "pt"} {
			if !strings.Contains(dict[lang], `"code.`+code+`":`) {
				t.Errorf("%s has no message for %s (desktop/frontend/src/i18n/parts)", lang, code)
			}
		}
	}

	// remote.bad_target's sentence names the root it refuses in every language.
	remote, err := os.ReadFile(filepath.Join("..", "..", "desktop", "frontend", "src", "i18n", "parts", "remote.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "es", "pt"} {
		line := `"code.remote.bad_target":`
		block := langBlock(string(remote), lang)
		i := strings.Index(block, line)
		if i < 0 {
			t.Errorf("remote.ts %s has no remote.bad_target", lang)
			continue
		}
		msg := block[i:]
		if j := strings.IndexByte(msg, '\n'); j >= 0 {
			msg = msg[:j]
		}
		if !strings.Contains(msg, "{target}") {
			t.Errorf("remote.ts %s remote.bad_target = %s, want a {target}", lang, msg)
		}
	}
}

// langBlock is the `export const <lang> = { … }` object of a part, or "".
func langBlock(part, lang string) string {
	// With or without a type: "export const es = {", "export const es: Shape<typeof en> = {".
	at := regexp.MustCompile(`export const ` + lang + `(: [^=\n]+)? = \{`).FindStringIndex(part)
	if at == nil {
		return ""
	}
	block := part[at[0]:]
	if end := strings.Index(block, "\n}"); end >= 0 {
		block = block[:end]
	}
	return block
}
