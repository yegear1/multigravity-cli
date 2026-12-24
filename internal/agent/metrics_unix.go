//go:build !windows

package agent

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// ReadProcessMetrics returns best-effort resident memory usage (bytes) and CPU percent
// for the given process ID without spawning external subprocesses.
func ReadProcessMetrics(pid int) (memoryBytes uint64, cpuPercent float64) {
	if pid <= 0 {
		return 0, 0
	}

	if runtime.GOOS != "linux" {
		return 0, 0
	}

	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid))
	if err != nil {
		return 0, 0
	}

	fields := strings.Fields(string(raw))
	if len(fields) < 2 {
		return 0, 0
	}

	rssPages, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return 0, 0
	}

	pageSize := os.Getpagesize()
	if pageSize <= 0 {
		pageSize = 4096
	}

	return rssPages * uint64(pageSize), 0
}
