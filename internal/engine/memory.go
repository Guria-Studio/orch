package engine

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// freeMemMB is the memory, in MB, a new process can get on this machine
// without swapping. A var so a test can fill the memory; readFreeMemMB is
// per platform.
var freeMemMB = readFreeMemMB

// lowMemory reports whether taskID waits for memory: an agent CLI holds
// hundreds of MB while it works, and the runs of several projects on one
// machine add up, so a dispatch that starts with too little free fails or
// swaps for reasons unrelated to its code. The check reads the whole
// machine, so it protects every project running on it. The task waits like
// one over its budget, once logged, and goes when memory is back. Memory that
// cannot be read dispatches.
func (s *Scheduler) lowMemory(taskID string) bool {
	minMB := s.Opts.Cfg.Dispatch.MinFreeMemMB
	if minMB <= 0 {
		return false
	}
	const reason = "low-memory"
	free, err := freeMemMB()
	if err != nil || free >= uint64(minMB) {
		if s.deferReasons[taskID] == reason {
			delete(s.deferReasons, taskID)
		}
		return false
	}
	s.noteSkip(taskID, reason, "deferred: low memory; wait for running agents to finish, lower concurrency, or lower dispatch.min_free_mem_mb",
		"free_mb", free, "min_free_mem_mb", minMB)
	return true
}

// parseMeminfo reads MemAvailable from Linux's /proc/meminfo: the kernel's
// estimate of what a new process can get without swapping (proc(5)).
func parseMeminfo(b []byte) (uint64, error) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "MemAvailable:" {
			kb, err := strconv.ParseUint(f[1], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("reading MemAvailable: %w", err)
			}
			return kb >> 10, nil
		}
	}
	return 0, errors.New("no MemAvailable line in /proc/meminfo")
}

var vmStatPageSize = regexp.MustCompile(`page size of (\d+) bytes`)

// parseVMStat reads macOS's vm_stat: free, inactive, speculative and
// purgeable pages are what can be handed out without swapping.
func parseVMStat(b []byte) (uint64, error) {
	m := vmStatPageSize.FindSubmatch(b)
	if m == nil {
		return 0, errors.New("no page size in vm_stat's output")
	}
	page, err := strconv.ParseUint(string(m[1]), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("reading vm_stat's page size: %w", err)
	}
	var pages uint64
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		name, val, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(name) {
		case "Pages free", "Pages inactive", "Pages speculative", "Pages purgeable":
			n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(val), "."), 10, 64)
			if err != nil {
				return 0, fmt.Errorf("reading vm_stat's %s: %w", name, err)
			}
			pages += n
		}
	}
	return pages * page >> 20, nil
}

// freeMemFrom is the memory, in MB, a new agent can get on Linux: the
// smaller of the host's MemAvailable (meminfo) and the headroom of every
// limited cgroup from this process's own (selfCgroup, /proc/self/cgroup) up
// to cgroupRoot. A process is killed at its cgroup's limit however much the
// host has free, and orch's agents share orch's cgroup. A cgroup that cannot
// be read leaves the host's figure.
func freeMemFrom(meminfo, cgroupRoot, selfCgroup string) (uint64, error) {
	b, err := os.ReadFile(meminfo) // #nosec G304 -- a fixed /proc path, or a test's file
	if err != nil {
		return 0, err
	}
	free, err := parseMeminfo(b)
	if err != nil {
		return 0, err
	}
	if room, ok := cgroupHeadroomMB(cgroupRoot, selfCgroup); ok && room < free {
		return room, nil
	}
	return free, nil
}

// cgroupHeadroomMB is the smallest limit-minus-usage, in MB, over this
// process's memory cgroup and its ancestors: cgroup v2 (memory.max,
// memory.current; "max" is no limit) or v1 (memory.limit_in_bytes,
// memory.usage_in_bytes; a limit near 2^63 is no limit). ok is false when no
// level has a limit, or nothing can be read.
func cgroupHeadroomMB(root, selfCgroup string) (mb uint64, ok bool) {
	b, err := os.ReadFile(selfCgroup) // #nosec G304 -- a fixed /proc path, or a test's file
	if err != nil {
		return 0, false
	}
	dir, maxFile, curFile := "", "", ""
	for _, line := range strings.Split(string(b), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		if parts[0] == "0" && parts[1] == "" { // v2
			dir, maxFile, curFile = filepath.Join(root, parts[2]), "memory.max", "memory.current"
			break
		}
		if slices.Contains(strings.Split(parts[1], ","), "memory") { // v1
			dir, maxFile, curFile = filepath.Join(root, "memory", parts[2]), "memory.limit_in_bytes", "memory.usage_in_bytes"
			root = filepath.Join(root, "memory")
			break
		}
	}
	// The path comes from /proc/self/cgroup; one that climbs out of the
	// cgroup root ("..") is not followed.
	if dir == "" || !strings.HasPrefix(filepath.Clean(dir)+string(filepath.Separator), filepath.Clean(root)+string(filepath.Separator)) {
		return 0, false
	}
	for {
		if limit, lok := readCgroupUint(filepath.Join(dir, maxFile)); lok && limit < 1<<62 {
			used, _ := readCgroupUint(filepath.Join(dir, curFile))
			room := uint64(0)
			if limit > used {
				room = (limit - used) >> 20
			}
			if !ok || room < mb {
				mb, ok = room, true
			}
		}
		if filepath.Clean(dir) == filepath.Clean(root) {
			return mb, ok
		}
		parent := filepath.Dir(dir)
		if parent == dir || !strings.HasPrefix(parent, filepath.Clean(root)) {
			return mb, ok
		}
		dir = parent
	}
}

// readCgroupUint reads a cgroup file holding one number; "max" or anything
// unreadable is not a limit.
func readCgroupUint(path string) (uint64, bool) {
	b, err := os.ReadFile(path) // #nosec G304 G703 -- under the cgroup root: cgroupHeadroomMB refuses a path that leaves it
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return n, err == nil
}
