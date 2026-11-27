//go:build windows

package main

import "github.com/wailsapp/wails/v3/pkg/w32"

// systemIsDark reports whether Windows is set to dark mode for apps.
func systemIsDark() bool { return w32.IsCurrentlyDarkMode() }
