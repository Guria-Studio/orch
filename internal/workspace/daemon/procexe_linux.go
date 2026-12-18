package daemon

import "os"

// runningExes lists the executables this user's processes run from, read
// from /proc/<pid>/exe (the version GC's process lookup).
func runningExes() ([]string, error) { return procExes("/proc", os.Getuid()) }
