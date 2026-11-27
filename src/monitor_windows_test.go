//go:build windows

package main

import "testing"

func TestPointOnMonitor(t *testing.T) {
	if pointOnMonitor(-100000, -100000) {
		t.Error("a point far outside every monitor must not count as on screen")
	}
	// Whether (100, 100) is on a monitor depends on the machine, so it is only logged.
	t.Logf("(100,100) on a monitor: %v", pointOnMonitor(100, 100))
}
