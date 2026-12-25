//go:build !windows

package agent

import (
	"os"
	"runtime"
	"testing"
	"time"
)

func TestParseProcStatTicks(t *testing.T) {
	// Field 2 (comm) may contain spaces and nested parentheses.
	raw := "1234 (my (weird) proc) S 1 1234 1234 0 -1 4194304 100 0 0 0 250 75 0 0 20 0 1 0 99999\n"
	ticks, ok := parseProcStatTicks(raw)
	if !ok {
		t.Fatalf("expected parseProcStatTicks to succeed")
	}
	if ticks != 325 {
		t.Fatalf("expected 325 ticks (250+75), got %d", ticks)
	}

	if _, ok := parseProcStatTicks("bad line"); ok {
		t.Fatalf("expected malformed stat line to fail")
	}
}

func TestComputeCPUPercent(t *testing.T) {
	const testPID = 999991
	defer func() {
		cpuSampleMu.Lock()
		delete(prevCPUSamples, testPID)
		cpuSampleMu.Unlock()
	}()

	t0 := time.Unix(1000, 0)
	if got := computeCPUPercent(testPID, 100, t0); got != 0 {
		t.Fatalf("expected first sample CPU percent to be 0, got %v", got)
	}
	// +50 ticks over 1 second at 100 Hz = 50% CPU.
	if got := computeCPUPercent(testPID, 150, t0.Add(time.Second)); got != 50 {
		t.Fatalf("expected 50%% CPU, got %v", got)
	}
}

func TestReadProcessMetricsSelf(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux /proc only")
	}
	mem, _ := ReadProcessMetrics(os.Getpid())
	if mem == 0 {
		t.Fatalf("expected positive RSS memory for current process")
	}
}
