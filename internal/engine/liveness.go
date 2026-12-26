package engine

import (
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/worktree"
)

// EventAgentWaiting is an agent whose log is silent past watch.stall_after_s
// while its processes or its files show it working (#524): downloading data,
// running a long build. It is information, not a warning; only a silence with
// no sign of life at all is agent_stalled.
const EventAgentWaiting = "agent_waiting"

const (
	// ioMinBytes is the I/O per watch that counts as the agent's processes
	// working. An idle CLI's keep-alives and polls stay far below it.
	ioMinBytes = 1 << 20
)

// walkMaxEntries caps one directory walk; past it the walk stops, at the same
// place every time, so the totals still compare. A test lowers it.
var walkMaxEntries = 100_000

// procStats is what the operating system says about one agent's process
// group: the agent's CLI and everything it started.
type procStats struct {
	// Procs is how many live processes are in the group.
	Procs int
	// CPU is the CPU time the group has used, its reaped children included.
	CPU time.Duration
	// Read and Written are bytes moved through read and write calls —
	// sockets as well as files, so a download counts. Zero with HasIO false
	// where the system does not say (macOS).
	Read, Written int64
	HasCPU, HasIO bool
}

// liveSample is the agent's signs of life at one watch.
type liveSample struct {
	at    time.Time
	proc  procStats
	files fileStats
}

// fileStats sums the regular files under the watched directories.
type fileStats struct {
	Bytes  int64
	Count  int
	Newest time.Time
	// Sig is a sum over every entry's name, and every file's size and time:
	// what moves when one file changes and the three above do not. Touched is
	// the newest time of a file or a directory, which a new, removed or
	// renamed entry moves. Partial says the walk did not see all of dir.
	// Liveness reads none of the three.
	Sig     uint64
	Touched time.Time
	Partial bool
}

// sampleLiveness reads e's signs of life: its process group (pgid is the
// inFlight key, the child's pid) and the files in its worktree and in
// watch.data_dirs.
func (s *Scheduler) sampleLiveness(pgid int, e *InFlight, now time.Time) liveSample {
	probe := s.procProbe
	if probe == nil {
		probe = readProcGroup
	}
	out := liveSample{at: now}
	if st, err := probe(pgid); err == nil {
		out.proc = st
	}
	for _, dir := range s.watchedDirs(e) {
		f := walkFiles(dir, s.Opts.StateDir)
		out.files.Bytes += f.Bytes
		out.files.Count += f.Count
		if f.Newest.After(out.files.Newest) {
			out.files.Newest = f.Newest
		}
	}
	return out
}

// watchedDirs is the attempt's working directory plus watch.data_dirs,
// relative ones against the project root.
func (s *Scheduler) watchedDirs(e *InFlight) []string {
	var dirs []string
	if e.Dispatch.Cwd != "" {
		dirs = append(dirs, e.Dispatch.Cwd)
	}
	for _, d := range s.Opts.Cfg.Watch.DataDirs {
		if d == "" {
			continue
		}
		if !filepath.IsAbs(d) {
			d = filepath.Join(s.Opts.Cwd, d)
		}
		dirs = append(dirs, d)
	}
	return dirs
}

// walkFiles sums the regular files under dir. It skips .git, the directories
// named in skip, and orch's own state and feedback file (the watch's events
// land in orch.db, which must not read as the agent's work), and what it
// cannot read. It follows no link.
func walkFiles(dir, stateDir string, skip ...string) fileStats {
	var out fileStats
	n := 0
	errStop := errors.New("stop")
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// What is gone since it was listed changes the sum by itself.
			if path == dir || !errors.Is(err, fs.ErrNotExist) {
				out.Partial = true
			}
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if n++; n > walkMaxEntries {
			out.Partial = true
			return errStop
		}
		if d.IsDir() {
			if path != dir && (d.Name() == ".git" || d.Name() == ".orchestrator" || (stateDir != "" && path == stateDir) || slices.Contains(skip, d.Name())) {
				return fs.SkipDir
			}
		} else if d.Name() == CIFeedbackFile || d.Name() == worktree.PackageDiffFile || strings.HasPrefix(d.Name(), "orch.db") {
			return nil
		}
		if !d.Type().IsRegular() {
			// A directory or a link counts by its name alone.
			out.Sig += entrySig(path, 0, 0)
			if d.IsDir() {
				if info, err := d.Info(); err == nil && info.ModTime().After(out.Touched) {
					out.Touched = info.ModTime()
				}
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out.Bytes += info.Size()
		out.Count++
		out.Sig += entrySig(path, info.Size(), info.ModTime().UnixNano())
		if info.ModTime().After(out.Newest) {
			out.Newest = info.ModTime()
		}
		if info.ModTime().After(out.Touched) {
			out.Touched = info.ModTime()
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStop) {
		// The callback returns nothing else; a walk that failed some other
		// way says nothing about growth.
		return fileStats{Partial: true}
	}
	return out
}

// entrySig is one entry's part of fileStats.Sig.
func entrySig(path string, size, mtime int64) uint64 {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%s\x00%d\x00%d", path, size, mtime) // a hash never fails
	return h.Sum64()
}

// active reports whether cur shows work since prev: files that grew, shrank
// or changed, CPU above minCPUPct of one core, or I/O above ioMinBytes.
func active(prev, cur liveSample, minCPUPct float64) bool {
	if cur.files.Bytes != prev.files.Bytes || cur.files.Count != prev.files.Count || cur.files.Newest.After(prev.files.Newest) {
		return true
	}
	if prev.proc.HasCPU && cur.proc.HasCPU {
		cpu, elapsed := cur.proc.CPU-prev.proc.CPU, cur.at.Sub(prev.at)
		if cpu > 0 && float64(cpu) >= float64(elapsed)*max(minCPUPct, 0)/100 {
			return true
		}
	}
	if prev.proc.HasIO && cur.proc.HasIO && (cur.proc.Read-prev.proc.Read)+(cur.proc.Written-prev.proc.Written) >= ioMinBytes {
		return true
	}
	return false
}

// waitEvidence is what the agent did between base and cur, in the words
// the dashboard and the client page show: the activity and a figure.
type waitEvidence struct {
	// Activity is download | write | read | compute | edit.
	Activity   string
	FilesBytes int64
	ReadBytes  int64
	CPU        time.Duration
	Window     time.Duration
}

func evidence(base, cur liveSample) waitEvidence {
	ev := waitEvidence{
		FilesBytes: cur.files.Bytes - base.files.Bytes,
		Window:     cur.at.Sub(base.at),
	}
	if base.proc.HasIO && cur.proc.HasIO {
		ev.ReadBytes = cur.proc.Read - base.proc.Read
	}
	if base.proc.HasCPU && cur.proc.HasCPU {
		ev.CPU = cur.proc.CPU - base.proc.CPU
	}
	switch {
	case ev.FilesBytes > 0 && ev.ReadBytes >= ioMinBytes:
		ev.Activity = "download"
	case ev.FilesBytes > 0:
		ev.Activity = "write"
	case ev.ReadBytes >= ioMinBytes:
		ev.Activity = "read"
	case ev.CPU > 0 && cur.files.Bytes == base.files.Bytes && !cur.files.Newest.After(base.files.Newest):
		ev.Activity = "compute"
	default:
		ev.Activity = "edit"
	}
	return ev
}

// String is the evidence as one line: "downloading data: +163 MB in 1h0m0s".
func (ev waitEvidence) String() string {
	in := ev.Window.Round(time.Second)
	switch ev.Activity {
	case "download":
		return fmt.Sprintf("downloading data: +%s in %s", humanBytes(ev.FilesBytes), in)
	case "write":
		return fmt.Sprintf("writing files: +%s in %s", humanBytes(ev.FilesBytes), in)
	case "read":
		return fmt.Sprintf("receiving data: %s in %s", humanBytes(ev.ReadBytes), in)
	case "compute":
		return fmt.Sprintf("computing: %s of CPU in %s", ev.CPU.Round(time.Second), in)
	default:
		return fmt.Sprintf("changing files in %s", in)
	}
}

// extra is the evidence as an event's extra fields.
func (ev waitEvidence) extra() map[string]any {
	return map[string]any{
		"activity":    ev.Activity,
		"files_bytes": ev.FilesBytes,
		"read_bytes":  ev.ReadBytes,
		"cpu_s":       int(ev.CPU.Seconds()),
		"window_s":    int(ev.Window.Seconds()),
	}
}

// procInfo is one process as /proc or ps reports it. Start is its start
// time, as the system spells it: with the pid it says which process this is,
// since a pid is used again.
type procInfo struct {
	PID, PPID, PGID int
	CPU             time.Duration
	Start           string
	Zombie          bool
}

// agentProcs are the processes of the agent started as pid: its group, and by
// parent pid what they started in other groups (pi starts every command in
// one of its own). One whose parents have all exited is not found.
func agentProcs(all []procInfo, pid int) []procInfo {
	in := map[int]bool{}
	var out []procInfo
	for more := true; more; {
		more = false
		for _, p := range all {
			if !in[p.PID] && (p.PID == pid || p.PGID == pid || in[p.PPID]) {
				in[p.PID], more = true, true
				out = append(out, p)
			}
		}
	}
	return out
}

// sumProcs is the live processes of ps and the CPU they used; ps reports no
// I/O.
func sumProcs(ps []procInfo) procStats {
	st := procStats{HasCPU: true}
	for _, p := range ps {
		if !p.Zombie {
			st.Procs++
		}
		st.CPU += p.CPU
	}
	return st
}

// parsePS reads `ps -A -o pid=,ppid=,pgid=,state=,time=,lstart=`. time is
// [[dd-]hh:]mm:ss with optional hundredths, as BSD and procps print it;
// lstart is five words.
func parsePS(out []byte) []procInfo {
	var procs []procInfo
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 10 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		pgid, err3 := strconv.Atoi(f[2])
		d, ok := parsePSTime(f[4])
		if err1 != nil || err2 != nil || err3 != nil || !ok {
			continue
		}
		procs = append(procs, procInfo{PID: pid, PPID: ppid, PGID: pgid, CPU: d,
			Start: strings.Join(f[5:], " "), Zombie: strings.HasPrefix(f[3], "Z")})
	}
	return procs
}

// parsePSTime reads ps's cumulative CPU time: "1-02:03:04", "02:03:04",
// "3:04.56".
func parsePSTime(s string) (time.Duration, bool) {
	var days int64
	if d, rest, ok := strings.Cut(s, "-"); ok {
		n, err := strconv.ParseInt(d, 10, 64)
		if err != nil {
			return 0, false
		}
		days, s = n, rest
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	secs, err := strconv.ParseFloat(parts[len(parts)-1], 64)
	if err != nil {
		return 0, false
	}
	total := time.Duration(secs * float64(time.Second))
	for i, unit := range []time.Duration{time.Minute, time.Hour} {
		idx := len(parts) - 2 - i
		if idx < 0 {
			break
		}
		n, err := strconv.ParseInt(parts[idx], 10, 64)
		if err != nil {
			return 0, false
		}
		total += time.Duration(n) * unit
	}
	return total + time.Duration(days)*24*time.Hour, true
}

// humanBytes is n in decimal units, one decimal under 10: "163 MB", "1.5 GB".
func humanBytes(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1000 && i < len(units)-1 {
		f /= 1000
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	if f < 10 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0") + " " + units[i]
	}
	return fmt.Sprintf("%.0f %s", f, units[i])
}
