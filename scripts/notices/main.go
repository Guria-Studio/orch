// Command notices writes THIRD_PARTY_NOTICES.md: the third-party code and
// assets shipped inside the orch release archives (the CLI with its embedded
// dashboard and stakeholder bundles) and the desktop app.
//
// It reads the real dependency sets, never a hand-kept list:
//
//   - Go: the modules linked into ./cmd/orch and ./desktop, for linux and
//     darwin (`go list -deps`), with their license files from the module cache;
//   - JavaScript: the production dependencies of web/ and desktop/frontend
//     (`pnpm licenses list --prod --json`), with the license files from
//     node_modules (fonts included: the @fontsource packages are OFL-1.1);
//   - the Simple Icons marks copied into desktop/frontend/src/agentBrand.ts.
//
// Run from the repository root, after `pnpm install` in web/ and in
// desktop/frontend (needs go, pnpm and a module cache that can download):
//
//	go run scripts/notices/main.go > THIRD_PARTY_NOTICES.md
//
// Use pnpm 9 or 10, as CI does: pnpm 12 drops @types/* packages that 9 and 10
// list as production dependencies, so the file would change with the tool.
//
// The output is deterministic, so CI or a reviewer can rerun it and diff.
//
// It has no build tag, so `go test ./...` and the linter cover it (main_test.go).
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type component struct {
	name, version, origin string
	spdx                  string
	copyrights            []string
	text                  string   // main license text, copyright lines removed
	extra                 []string // other license/notice files, verbatim
}

func main() {
	var comps []component
	comps = append(comps, goStdlib())
	comps = append(comps, goModules()...)
	comps = append(comps, npmPackages("web", "web/ (dashboard and stakeholder bundles)")...)
	comps = append(comps, npmPackages("desktop/frontend", "desktop app")...)
	if _, err := os.Stdout.Write(render(comps)); err != nil {
		fmt.Fprintf(os.Stderr, "notices: write: %v\n", err)
		os.Exit(1)
	}
}

func run(dir string, env []string, name string, args ...string) []byte {
	cmd := exec.Command(name, args...) //nolint:gosec // a release-time tool: runs go and pnpm with arguments fixed in this file
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "notices: %s %s in %s: %v\n", name, strings.Join(args, " "), dir, err)
		os.Exit(1)
	}
	return out
}

func goStdlib() component {
	goroot := strings.TrimSpace(string(run(".", nil, "go", "env", "GOROOT")))
	c := component{name: "Go standard library and runtime", origin: "desktop app, orch CLI"}
	readLicenseDir(&c, goroot, false)
	if c.text == "" {
		// Some distributions (Homebrew) drop LICENSE from GOROOT. The Go
		// project's golang.org/x modules carry the same text, word for word.
		out := run(".", nil, "go", "mod", "download", "-json", "golang.org/x/sys")
		var info struct{ Dir string }
		if err := json.Unmarshal(out, &info); err == nil && info.Dir != "" {
			readLicenseDir(&c, info.Dir, false)
		}
	}
	return c
}

// goModules is the union, over both binaries and both release OSes, of the
// modules whose packages are linked in.
func goModules() []component {
	type key struct{ path, version string }
	seen := map[key][]string{}
	// cgo matches how each is built: goreleaser sets CGO_ENABLED=0 for the
	// CLI, the desktop app (Wails) needs cgo.
	targets := []struct{ dir, pkg, label, cgo string }{
		{".", "./cmd/orch", "orch CLI", "0"},
		{"desktop", ".", "desktop app", "1"},
	}
	for _, t := range targets {
		for _, goos := range []string{"linux", "darwin"} {
			env := []string{"GOOS=" + goos, "CGO_ENABLED=" + t.cgo}
			out := run(t.dir, env, "go", "list", "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}}{{end}}", t.pkg)
			for _, line := range strings.Split(string(out), "\n") {
				f := strings.Fields(line)
				if len(f) != 2 || strings.HasPrefix(f[0], "github.com/Guria-Studio/orch") {
					continue
				}
				k := key{f[0], f[1]}
				if !contains(seen[k], t.label) {
					seen[k] = append(seen[k], t.label)
				}
			}
		}
	}
	var comps []component
	for k, labels := range seen {
		var info struct{ Dir string }
		out := run("desktop", nil, "go", "mod", "download", "-json", k.path+"@"+k.version)
		if err := json.Unmarshal(out, &info); err != nil || info.Dir == "" {
			fmt.Fprintf(os.Stderr, "notices: no module dir for %s@%s\n", k.path, k.version)
			os.Exit(1)
		}
		sort.Strings(labels)
		c := component{name: k.path, version: k.version, origin: strings.Join(labels, ", ")}
		readLicenseDir(&c, info.Dir, true)
		comps = append(comps, c)
	}
	// seen is a map: sort, so nothing downstream sees its iteration order.
	sort.SliceStable(comps, func(i, j int) bool { return less(comps[i], comps[j]) })
	return comps
}

func npmPackages(dir, label string) []component {
	out := run(dir, nil, "pnpm", "licenses", "list", "--prod", "--json")
	var groups map[string][]struct {
		Name     string
		Versions []string
		Paths    []string
		License  string
	}
	if err := json.Unmarshal(out, &groups); err != nil {
		fmt.Fprintf(os.Stderr, "notices: pnpm licenses in %s: %v\n", dir, err)
		os.Exit(1)
	}
	var comps []component
	for _, pkgs := range groups {
		for _, p := range pkgs {
			c := component{name: p.Name, version: strings.Join(p.Versions, ", "), origin: label}
			if len(p.Paths) > 0 {
				readLicenseDir(&c, p.Paths[0], true)
			}
			// The package's own declaration wins over the text heuristic.
			c.spdx = p.License
			comps = append(comps, c)
		}
	}
	return comps
}

var (
	licenseFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice)([-._].*)?$`)
	copyrightRe = regexp.MustCompile(`^\s*(#+|\*|//)?\s*(\([cC]\)|©)?\s*(Copyright|COPYRIGHT)\b`)
	notANotice  = regexp.MustCompile(`(?i)^\s*(#+|\*|//)?\s*copyright\s+(\[yyyy\]|holders?|owners?|notice|license|and\b|law)`)
)

// readLicenseDir fills spdx, copyrights and text from the main license file in
// dir, and keeps any other license or notice file verbatim.
func readLicenseDir(c *component, dir string, others bool) {
	entries, _ := os.ReadDir(dir)
	var files []string
	for _, e := range entries {
		if !e.IsDir() && licenseFile.MatchString(e.Name()) {
			files = append(files, e.Name())
		}
	}
	sort.Slice(files, func(i, j int) bool { return mainRank(files[i]) < mainRank(files[j]) })
	for i, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f)) //nolint:gosec // a license file in the module cache or node_modules, named by go and pnpm
		if err != nil {
			continue
		}
		if i == 0 && mainRank(f) < 2 {
			c.spdx = classify(string(b))
			c.copyrights, c.text = splitCopyrights(string(b))
			continue
		}
		if others && len(bytes.TrimSpace(b)) > 0 {
			c.extra = append(c.extra, fmt.Sprintf("%s:\n\n%s", f, strings.TrimSpace(string(b))))
		}
	}
	if c.spdx == "" {
		c.spdx = "UNKNOWN"
	}
}

// mainRank orders LICENSE before LICENSE.md before LICENSE-FOO and NOTICE.
func mainRank(name string) int {
	n := strings.ToLower(name)
	switch {
	case n == "license" || n == "licence" || n == "copying":
		return 0
	case strings.HasPrefix(n, "licen") && !strings.ContainsAny(n[7:], "-_") || strings.HasPrefix(n, "copying."):
		return 1
	case strings.HasPrefix(n, "notice"):
		return 3
	}
	return 2
}

func classify(t string) string {
	lower := strings.ToLower(t)
	switch {
	case strings.Contains(t, "SPDX-License-Identifier: BSD-3-Clause OR GPL-2.0-only"):
		return "BSD-3-Clause" // dual licensed; orch takes the BSD option
	case strings.Contains(t, "covered by two different licenses: MIT and Apache"):
		return "MIT AND Apache-2.0"
	case strings.Contains(t, "Apache License") && strings.Contains(t, "Version 2.0"):
		return "Apache-2.0"
	case strings.Contains(t, "Mozilla Public License"):
		return "MPL-2.0"
	case strings.Contains(strings.ToUpper(t), "SIL OPEN FONT LICENSE"):
		return "OFL-1.1"
	case strings.Contains(lower, "permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(t, "Permission to use, copy, modify, and/or distribute"):
		if strings.Contains(t, "provided that the above copyright notice") {
			return "ISC"
		}
		return "0BSD"
	case strings.Contains(t, "Redistribution and use in source and binary forms"):
		if strings.Contains(t, "Neither the name") || strings.Contains(t, "names of its contributors") {
			return "BSD-3-Clause"
		}
		return "BSD-2-Clause"
	}
	return ""
}

func splitCopyrights(t string) ([]string, string) {
	var cr, rest []string
	for _, line := range strings.Split(strings.ReplaceAll(t, "\r\n", "\n"), "\n") {
		if copyrightRe.MatchString(line) && !notANotice.MatchString(line) {
			cr = append(cr, strings.TrimSpace(line))
			continue
		}
		rest = append(rest, line)
	}
	return cr, strings.TrimSpace(strings.Join(rest, "\n"))
}

// less orders components by name, then version, then where they ship, so a
// package in both web/ and the desktop app at one version has a fixed place.
func less(a, b component) bool {
	if a.name != b.name {
		return a.name < b.name
	}
	if a.version != b.version {
		return a.version < b.version
	}
	return a.origin < b.origin
}

func normalize(t string) string { return strings.Join(strings.Fields(t), " ") }

func render(comps []component) []byte {
	var b bytes.Buffer
	b.WriteString(header)

	bySPDX := map[string][]component{}
	for _, c := range comps {
		bySPDX[c.spdx] = append(bySPDX[c.spdx], c)
	}
	ids := make([]string, 0, len(bySPDX))
	for id := range bySPDX {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	b.WriteString("## Summary\n\n| License | Components |\n|---|---|\n")
	for _, id := range ids {
		fmt.Fprintf(&b, "| %s | %d |\n", id, len(bySPDX[id]))
	}
	b.WriteString("\n")

	for _, id := range ids {
		cs := bySPDX[id]
		sort.SliceStable(cs, func(i, j int) bool { return less(cs[i], cs[j]) })
		fmt.Fprintf(&b, "## %s\n\n", id)
		if id == "OFL-1.1" {
			b.WriteString(oflNote)
		}
		b.WriteString("| Component | Version | Shipped in | Copyright |\n|---|---|---|---|\n")
		for _, c := range cs {
			cr := strings.Join(c.copyrights, "<br>")
			if cr == "" {
				cr = "see the component's license"
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", c.name, orDash(c.version), c.origin, escape(cr))
		}
		b.WriteString("\n")

		// Each distinct license text once (copyright lines are in the table).
		type textGroup struct {
			text  string
			names []string
		}
		var groups []*textGroup
		idx := map[string]*textGroup{}
		for _, c := range cs {
			if c.text == "" {
				continue
			}
			k := normalize(c.text)
			g := idx[k]
			if g == nil {
				g = &textGroup{text: c.text}
				idx[k] = g
				groups = append(groups, g)
			}
			g.names = appendUnique(g.names, c.name)
		}
		for _, g := range groups {
			f := fence(g.text)
			fmt.Fprintf(&b, "<details><summary>%s license text, for: %s</summary>\n\n%stext\n%s\n%s\n\n</details>\n\n",
				id, strings.Join(g.names, ", "), f, g.text, f)
		}
		if missing := namesWithoutText(cs); len(missing) > 0 {
			fmt.Fprintf(&b, "No license file ships inside: %s. Their declared license is %s; its standard text is at https://spdx.org/licenses/.\n\n",
				strings.Join(missing, ", "), id)
		}
	}

	var extras []component
	for _, c := range comps {
		if len(c.extra) > 0 {
			extras = append(extras, c)
		}
	}
	sort.SliceStable(extras, func(i, j int) bool { return less(extras[i], extras[j]) })
	if len(extras) > 0 {
		b.WriteString("## Additional notices\n\nNOTICE files and further license files that components ship beside their main license, reproduced verbatim.\n\n")
		for _, c := range extras {
			for _, e := range c.extra {
				f := fence(e)
				fmt.Fprintf(&b, "<details><summary>%s %s</summary>\n\n%stext\n%s\n%s\n\n</details>\n\n", c.name, c.version, f, e, f)
			}
		}
	}
	b.WriteString(simpleIcons)
	return b.Bytes()
}

// fence returns the backtick fence for a code block around text: at least
// three backticks, and longer than any backtick run inside it, so a license
// file that is itself markdown cannot close the block early (CommonMark).
func fence(text string) string {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

func namesWithoutText(cs []component) []string {
	var out []string
	for _, c := range cs {
		if c.text == "" {
			out = appendUnique(out, c.name)
		}
	}
	return out
}

func appendUnique(s []string, v string) []string {
	if contains(s, v) {
		return s
	}
	return append(s, v)
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func escape(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

const header = `# Third-party notices

orch is MIT licensed (see LICENSE). The release archives (the orch binary,
with the operator dashboard and the stakeholder bundle embedded) and the
desktop app also contain the third-party software and assets listed here,
each under its own license. A component appears once per license; the
copyright lines are in each table and every distinct license text follows
it once.

This file is generated; do not edit it by hand. To regenerate it from the
repository root, after ` + "`pnpm install`" + ` in web/ and in desktop/frontend:

    go run scripts/notices/main.go > THIRD_PARTY_NOTICES.md

`

const oflNote = `The fonts below are bundled into the dashboard and the desktop app through
their @fontsource packages. They are licensed under the SIL Open Font
License 1.1 (https://openfontlicense.org); the license text follows the
table. The fonts are not sold on their own, and their Reserved Font Names
are not used by orch for any modified version.

`

const simpleIcons = `## Simple Icons (brand marks)

The desktop app draws the marks of some AI agents (slugs claude,
googlegemini, opencode and pi) from SVG paths copied from Simple Icons
(https://simpleicons.org, simple-icons 16.39.0), released under CC0 1.0
Universal (https://creativecommons.org/publicdomain/zero/1.0/). See
desktop/frontend/src/agentBrand.ts.

CC0 covers the drawings only. The logos and names are trademarks of their
respective owners, who do not endorse orch; they are shown only to identify
which agent a session runs. Use of a mark is subject to its owner's brand
guidelines.
`
