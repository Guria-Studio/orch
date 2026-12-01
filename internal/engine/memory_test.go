package engine

import (
	"context"
	"os"
	"path/filepath"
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

// Review of #639: a process in a cgroup gets OOM-killed at the cgroup's
// limit, however much memory the host has. The effective free memory is the
// smaller of MemAvailable and the headroom of every limited cgroup from the
// process's own up to the root (an ancestor's limit binds too).
func TestFreeMemHonoursCgroupLimits(t *testing.T) {
	const meminfo = "MemTotal: 16000000 kB\nMemAvailable: 8192000 kB\n" // 8000 MB
	cases := []struct {
		name  string
		files map[string]string // path under the cgroup root → content
		self  string            // /proc/self/cgroup
		want  uint64
	}{
		{
			name: "host has plenty, cgroup is near its limit",
			files: map[string]string{
				"memory.max":   "max",
				"a/memory.max": "2147483648", "a/memory.current": "1610612736", // 512 MB left
				"a/b/memory.max": "max", "a/b/memory.current": "1000",
			},
			self: "0::/a/b\n", want: 512,
		},
		{
			name:  "no limit anywhere",
			files: map[string]string{"memory.max": "max", "a/memory.max": "max", "a/memory.current": "1"},
			self:  "0::/a\n", want: 8000,
		},
		{
			name:  "limit at the root, as in a container (this server: 10 GiB)",
			files: map[string]string{"memory.max": "10737418240", "memory.current": "5368709120"},
			self:  "0::/\n", want: 5120,
		},
		{
			name:  "a path that climbs out of the cgroup root is not followed",
			files: map[string]string{"memory.max": "max"},
			self:  "0::/../../etc\n", want: 8000,
		},
		{
			name: "cgroup v1",
			files: map[string]string{
				"memory/x/memory.limit_in_bytes": "1073741824", "memory/x/memory.usage_in_bytes": "805306368", // 256 MB left
				"memory/memory.limit_in_bytes": "9223372036854771712", "memory/memory.usage_in_bytes": "1",
			},
			self: "12:memory:/x\n3:cpu:/x\n", want: 256,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			root := filepath.Join(dir, "cgroup")
			for p, body := range c.files {
				full := filepath.Join(root, p)
				if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(body+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			mi, self := filepath.Join(dir, "meminfo"), filepath.Join(dir, "self-cgroup")
			if err := os.WriteFile(mi, []byte(meminfo), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(self, []byte(c.self), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := freeMemFrom(mi, root, self)
			if err != nil || got != c.want {
				t.Errorf("freeMemFrom = %d, %v; want %d MB", got, err, c.want)
			}
		})
	}
}
