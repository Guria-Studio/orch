package engine

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"regexp"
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
