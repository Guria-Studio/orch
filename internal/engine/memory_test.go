package engine

import (
	"context"
	"testing"
)

// A ready task waits while the machine's available memory is below
// dispatch.min_free_mem_mb, says why once, and goes once memory is back.
// Agents, not orch, fill the memory (a running agent CLI holds hundreds of
// MB), and several projects' runs on one machine add up: the check reads the
// machine, so it protects them all.
func TestLowMemoryHoldsANewDispatch(t *testing.T) {
	f, _, _, _ := prFixture(t)
	f.s.Opts.Cfg.Dispatch.MinFreeMemMB = 1024
	free := uint64(300)
	old := freeMemMB
	freeMemMB = func() (uint64, error) { return free, nil }
	t.Cleanup(func() { freeMemMB = old })

	for i := range 2 {
		if started, err := f.s.Refill(context.Background()); err != nil || started != 0 {
			t.Fatalf("Refill %d at %d MB free: started %d, %v; want 0", i, free, started, err)
		}
	}
	if got := f.s.DeferReasons()["C-1"]; got != "low-memory" {
		t.Errorf("defer reason = %q, want low-memory", got)
	}

	free = 4096
	if started, err := f.s.Refill(context.Background()); err != nil || started != 1 {
		t.Errorf("with memory back: started %d, %v; want 1", started, err)
	}
}

// 0, the default for a config without the key, never reads the memory.
func TestLowMemoryOffByDefault(t *testing.T) {
	f, _, _, _ := prFixture(t)
	old := freeMemMB
	freeMemMB = func() (uint64, error) { t.Fatal("memory read with min_free_mem_mb 0"); return 0, nil }
	t.Cleanup(func() { freeMemMB = old })
	if started, err := f.s.Refill(context.Background()); err != nil || started != 1 {
		t.Errorf("started %d, %v; want 1", started, err)
	}
}

// Linux: MemAvailable is the kernel's estimate of what a new process can get
// without swapping (proc(5)); MemFree alone ignores reclaimable cache.
func TestParseMeminfo(t *testing.T) {
	const meminfo = "MemTotal:       15218496 kB\nMemFree:         1574400 kB\nMemAvailable:    8282112 kB\nBuffers:          123456 kB\n"
	got, err := parseMeminfo([]byte(meminfo))
	if err != nil || got != 8088 {
		t.Errorf("parseMeminfo = %d, %v; want 8088 MB", got, err)
	}
	if _, err := parseMeminfo([]byte("MemTotal: 1 kB\n")); err == nil {
		t.Error("no MemAvailable line: want an error, so the dispatch is not held on a guess")
	}
}

// macOS: vm_stat reports pages; free, inactive, speculative and purgeable
// pages are what can be handed out without swapping.
func TestParseVMStat(t *testing.T) {
	const vmstat = `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               10000.
Pages active:                            500000.
Pages inactive:                           50000.
Pages speculative:                         2000.
Pages throttled:                              0.
Pages wired down:                        100000.
Pages purgeable:                           3000.
`
	got, err := parseVMStat([]byte(vmstat))
	// (10000 + 50000 + 2000 + 3000) pages × 16384 bytes = 1015.625 MiB
	if err != nil || got != 1015 {
		t.Errorf("parseVMStat = %d, %v; want 1015 MB", got, err)
	}
	if _, err := parseVMStat([]byte("Pages free: 1.\n")); err == nil {
		t.Error("no page size: want an error")
	}
}
