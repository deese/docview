//go:build !windows

package main

// systemIsDark has no source off Windows; assuming dark keeps the native dark mode there.
func systemIsDark() bool { return true }
