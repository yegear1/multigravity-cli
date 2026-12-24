//go:build windows

package agent

// ReadProcessMetrics returns (0, 0) on platforms where /proc is unavailable.
func ReadProcessMetrics(pid int) (memoryBytes uint64, cpuPercent float64) {
	return 0, 0
}
