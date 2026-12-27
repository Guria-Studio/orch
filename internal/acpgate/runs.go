package acpgate

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/approvals"
)

// loaders run whatever their arguments, their folder or their environment say:
// interpreters, shells, build tools, package managers and wrappers.
var loaders = []string{
	"node", "nodejs", "deno", "bun", "tsx", "ts-node", "python", "pypy", "ruby", "perl", "php", "lua", "java",
	"julia", "elixir", "groovy", "scala", "kotlin", "r", "rscript", "awk", "gawk", "osascript", "swift", "dotnet",
	"sh", "bash", "zsh", "dash", "fish", "ksh", "csh", "tcsh", "pwsh", "powershell", "cmd",
	"make", "gmake", "just", "task", "rake", "gradle", "gradlew", "mvn", "mvnw", "ant", "cmake", "ninja", "bazel",
	"cargo", "go",
	"npm", "npx", "pnpm", "yarn", "bunx", "corepack", "uv", "uvx", "pip", "pipx", "poetry", "pipenv", "pdm",
	"hatch", "rye", "conda", "bundle", "gem", "composer", "mix", "nix", "mise", "asdf", "volta",
	"env", "xargs", "nohup", "time", "timeout", "nice", "ionice", "stdbuf", "setsid", "sudo", "doas", "command",
	"exec", "flock", "script", "arch", "xcrun", "docker", "podman",
}

// scriptRunners run the file named as their first argument, and load no code
// that a configuration in their working folder names; bun, deno, tsx, ts-node
// and lua do.
var scriptRunners = []string{
	"node", "nodejs", "python", "pypy", "ruby", "perl", "php",
	"sh", "bash", "zsh", "dash", "fish", "ksh",
}

var (
	programVersion = regexp.MustCompile(`[-.]?[0-9][0-9.]*$`)
	npmName        = `(@[A-Za-z0-9][A-Za-z0-9._~-]*/)?[A-Za-z0-9][A-Za-z0-9._~-]*`
	npmExact       = regexp.MustCompile(`^` + npmName + `@[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)
	npmAny         = regexp.MustCompile(`^` + npmName + `(@[0-9A-Za-z.^~*<>=| +-]*)?$`)
	pyName         = `[A-Za-z0-9][A-Za-z0-9._-]*(\[[A-Za-z0-9._,-]+\])?`
	pyExact        = regexp.MustCompile(`^` + pyName + `(==|@)[0-9]+(\.[0-9]+)*((a|b|rc|\.post|\.dev)[0-9]+)*$`)
	pyAny          = regexp.MustCompile(`^` + pyName + `([=<>!~@].*)?$`)
)

// runsOutside says whether orch can tell that what argv runs is outside the
// project: a script given by its path, or a package of a fixed version. A
// loader in any other form is refused; false with no error is a program of
// which orch cannot know it.
func runsOutside(argv []string) (bool, error) {
	if len(argv) == 0 {
		return false, nil
	}
	name := filepath.Base(argv[0])
	if base := programVersion.ReplaceAllString(name, ""); base != "" {
		name = base
	}
	name = strings.ToLower(name)
	if !slices.Contains(loaders, name) {
		return false, nil
	}
	args := argv[1:]
	switch {
	case name == "npx" || name == "bunx":
		for len(args) > 0 && (args[0] == "-y" || args[0] == "--yes") {
			args = args[1:]
		}
		return fixedPackage(argv[0], args, npmExact, npmAny)
	case name == "uvx":
		return fixedPackage(argv[0], args, pyExact, pyAny)
	case name == "pnpm" && len(args) > 0 && args[0] == "dlx":
		return fixedPackage(argv[0], args[1:], npmExact, npmAny)
	case name == "java" && len(args) > 1 && args[0] == "-jar":
		if isFile(args[1]) {
			return true, nil
		}
	case slices.Contains(scriptRunners, name) && len(args) > 0 && isFile(args[0]):
		return true, nil
	}
	return false, unverifiable(argv[0])
}

func fixedPackage(program string, args []string, exact, some *regexp.Regexp) (bool, error) {
	switch {
	case len(args) == 0:
	case exact.MatchString(args[0]):
		if err := relativeArg(args[1:]); err != nil {
			return false, err
		}
		return true, nil
	case some.MatchString(args[0]):
		return false, acp.Coded(acp.ProblemNoFixedVersion, "package", approvals.Printable(args[0]),
			fmt.Errorf("the command runs %s without an exact version, so a project or a registry can change what runs: "+
				"name the version", approvals.Printable(args[0])))
	}
	return false, unverifiable(program)
}

// relativeArg refuses an argument that is a relative path: a package runner
// starts in a folder of orch's, where it would not name the project's.
func relativeArg(args []string) error {
	for _, arg := range args {
		v := arg
		if _, after, ok := strings.Cut(arg, "="); ok {
			v = after
		}
		if v == "." || v == ".." || !strings.HasPrefix(v, "@") && !filepath.IsAbs(v) &&
			strings.ContainsRune(v, '/') && !strings.Contains(v, "://") {
			return acp.Coded(acp.ProblemProjectFile, "path", approvals.Printable(v),
				fmt.Errorf("the command takes %s, a relative path, and a package runner starts in a folder of orch's: "+
					"give an absolute path outside the project", approvals.Printable(v)))
		}
	}
	return nil
}

func unverifiable(program string) error {
	return acp.Coded(acp.ProblemUnverifiableCommand, "program", approvals.Printable(program),
		fmt.Errorf("orch cannot tell that what %s runs is outside the project: give the absolute path of a file outside it "+
			"as the first argument, or a package of a fixed version through npx, uvx, pnpm dlx or bunx",
			approvals.Printable(program)))
}

// isFile reports whether p is an absolute path of a regular file. That it is
// outside the project, pin has already checked.
func isFile(p string) bool {
	info, err := os.Stat(p)
	return filepath.IsAbs(p) && err == nil && info.Mode().IsRegular()
}
