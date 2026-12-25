//go:build !windows

package agent

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type cpuSample struct {
	ticks uint64
	at    time.Time
}

const linuxClockTicksPerSecond = 100.0

var (
	cpuSampleMu    sync.Mutex
	prevCPUSamples = make(map[int]cpuSample)
)

// parseProcStatTicks extracts utime+stime clock ticks from Linux /proc/<pid>/stat.
func parseProcStatTicks(raw string) (uint64, bool) {
	closeIdx := strings.LastIndexByte(raw, ')')
	if closeIdx < 0 || closeIdx+1 >= len(raw) {
		return 0, false
	}
	fields := strings.Fields(raw[closeIdx+1:])
	if len(fields) <= 12 {
		return 0, false
	}
	utime, err1 := strconv.ParseUint(fields[11], 10, 64)
	stime, err2 := strconv.ParseUint(fields[12], 10, 64)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return utime + stime, true
}

func computeCPUPercent(pid int, ticks uint64, now time.Time) float64 {
	cpuSampleMu.Lock()
	defer cpuSampleMu.Unlock()

	prev, ok := prevCPUSamples[pid]
	prevCPUSamples[pid] = cpuSample{ticks: ticks, at: now}
	if !ok || ticks < prev.ticks {
		return 0
	}
	dt := now.Sub(prev.at).Seconds()
	if dt <= 0 {
		return 0
	}
	pct := (float64(ticks-prev.ticks) / (linuxClockTicksPerSecond * dt)) * 100.0
	return math.Round(pct*10) / 10
}

// ReadProcessMetrics returns best-effort resident memory usage (bytes) and CPU percent
// for the given process ID without spawning external subprocesses.
func ReadProcessMetrics(pid int) (memoryBytes uint64, cpuPercent float64) {
	if pid <= 0 {
		return 0, 0
	}

	if runtime.GOOS != "linux" {
		return 0, 0
	}

	if raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid)); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) >= 2 {
			if rssPages, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				pageSize := os.Getpagesize()
				if pageSize <= 0 {
					pageSize = 4096
				}
				memoryBytes = rssPages * uint64(pageSize)
			}
		}
	}

	if statRaw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		if ticks, ok := parseProcStatTicks(string(statRaw)); ok {
			cpuPercent = computeCPUPercent(pid, ticks, time.Now())
		}
	} else {
		cpuSampleMu.Lock()
		delete(prevCPUSamples, pid)
		cpuSampleMu.Unlock()
	}

	return memoryBytes, cpuPercent
}
