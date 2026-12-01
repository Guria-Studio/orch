package engine

// readFreeMemMB is the smaller of the host's MemAvailable and the headroom
// of orch's cgroup and its ancestors.
func readFreeMemMB() (uint64, error) {
	return freeMemFrom("/proc/meminfo", "/sys/fs/cgroup", "/proc/self/cgroup")
}
