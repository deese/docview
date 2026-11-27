//go:build !windows

package main

// pointOnMonitor trusts the remembered position on platforms where docview has
// no way to ask the system (it is a Windows application).
func pointOnMonitor(x, y int) bool { return true }
