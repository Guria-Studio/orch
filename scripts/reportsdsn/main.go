// Command reportsdsn checks, before a release is published, the collector's
// address that ORCH_REPORTS_DSN names and the programs built with it
// (docs/RELEASING.md). With no files it checks the address alone.
//
//	go run ./scripts/reportsdsn [-run [-dev]] [file...]
//
// A file may be gzipped. -run also asks each program, which must run here,
// what it would do; -dev says they are dry-run builds, which must count as no
// release and so send nothing. The desktop app is never given to -run.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
)

var rePreRelease = regexp.MustCompile(`^orch version v\d+\.\d+\.\d+-(rc|beta|alpha)[.0-9]*$`)

// variable holds the address: a repository variable, not a secret.
const variable = "ORCH_REPORTS_DSN"

func main() {
	run := flag.Bool("run", false, "also run each file, which must be an orch built for this computer")
	dev := flag.Bool("dev", false, "with -run: each file must count as a development build, which sends nothing")
	flag.Parse()
	if err := check(os.Getenv(variable), flag.Args(), *run, *dev, os.Stdout); err != nil {
		fmt.Printf("::error::%v\n", err)
		os.Exit(1)
	}
}

func check(dsn string, files []string, run, dev bool, out io.Writer) error {
	if dsn == "" {
		_, err := fmt.Fprintf(out, "::warning::%s is not set: this release has no collector for error reports (docs/RELEASING.md)\n", variable)
		return err
	}
	// The value is not repeated: a mistake may have put something else there.
	if !telemetry.ValidDSN(dsn) {
		return errors.New(variable + " is not a DSN (https://key@host/project-number, nothing around it)")
	}
	if len(files) == 0 {
		_, err := fmt.Fprintf(out, "%s is a DSN\n", variable)
		return err
	}
	for _, file := range files {
		if err := checkFile(dsn, file, run, dev); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if _, err := fmt.Fprintf(out, "%s carries the collector's address\n", file); err != nil {
			return err
		}
	}
	return nil
}

func checkFile(dsn, file string, run, dev bool) error {
	data, err := os.ReadFile(file) // #nosec G304 -- the release names its own artifacts
	if err != nil {
		return err
	}
	if strings.HasSuffix(file, ".gz") {
		z, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return err
		}
		if data, err = io.ReadAll(z); err != nil {
			return err
		}
	}
	// Without -trimpath Go writes the linker flags into the program, and the
	// address would be found there even when -X named no variable.
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("not a Go program: %w", err)
	}
	if !slices.Contains(info.Settings, debug.BuildSetting{Key: "-trimpath", Value: "true"}) {
		return errors.New("built without -trimpath, so its bytes cannot tell whether the address was compiled in")
	}
	if !bytes.Contains(data, []byte(dsn)) {
		return errors.New("does not carry the address in " + variable)
	}
	if !run {
		return nil
	}
	return ask(data, dev)
}

// ask runs the program as a person who has just installed it: an empty HOME
// and nothing in the environment. All that may hold its first report back is
// the notice it has not shown yet; with no address, or one it refuses, it says
// so instead. With dev it must say it is a development build.
func ask(program []byte, dev bool) error {
	home, err := os.MkdirTemp("", "reportsdsn-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(home) }()
	path := filepath.Join(home, "orch")
	if err := os.WriteFile(path, program, 0o700); err != nil { // #nosec G306 G703 -- it is run, in a folder just made
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	orch := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, path, args...) // #nosec G204 -- the artifact under check
		cmd.Dir, cmd.Env = home, []string{"HOME=" + home}
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("orch %s: %w", strings.Join(args, " "), err)
		}
		return out, nil
	}
	body, err := orch("telemetry", "status", "--json")
	if err != nil {
		return err
	}
	var status struct {
		Reason telemetry.Reason `json:"reason"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		return fmt.Errorf("orch telemetry status: %w", err)
	}
	if dev {
		if status.Reason != telemetry.ReasonDevBuild {
			return fmt.Errorf("orch telemetry status gives the reason %q, want %q: this build could send reports", status.Reason, telemetry.ReasonDevBuild)
		}
		return nil
	}
	// A tag with a suffix (v1.2.3-rc1) counts as no release, so it reports
	// nothing; it must not stop that pre-release.
	if status.Reason == telemetry.ReasonDevBuild {
		version, err := orch("--version")
		if err != nil {
			return err
		}
		if rePreRelease.Match(bytes.TrimSpace(version)) {
			return nil
		}
	}
	if status.Reason != telemetry.ReasonNoNotice {
		return fmt.Errorf("orch telemetry status gives the reason %q, want %q", status.Reason, telemetry.ReasonNoNotice)
	}
	return nil
}
