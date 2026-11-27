//go:build windows

package main

import "syscall"

var procMonitorFromPoint = syscall.NewLazyDLL("user32.dll").NewProc("MonitorFromPoint")

// monitorDefaultToNull makes MonitorFromPoint return NULL for a point that is
// not on any monitor, instead of the nearest one.
const monitorDefaultToNull = 0

// pointOnMonitor reports whether the point lies on a connected monitor. Wails
// does not know the screens before the application runs, which is when the
// window has to be placed, so this asks Windows directly.
func pointOnMonitor(x, y int) bool {
	// POINT is two int32 values, passed by value in a single 64-bit register.
	point := uintptr(uint32(int32(x))) | uintptr(uint32(int32(y)))<<32
	monitor, _, _ := procMonitorFromPoint.Call(point, monitorDefaultToNull)
	return monitor != 0
}
