package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"docview/internal/settings"
)

// onTwoMonitors fakes "is this point on a monitor" for two 1920x1040 screens side by side.
func onTwoMonitors(x, y int) bool { return y >= 0 && y < 1040 && x >= 0 && x < 3840 }

func TestWindowOptions(t *testing.T) {
	general := settings.Default().General

	opts := windowOptions(onTwoMonitors, general, settings.WindowState{}, false)
	if opts.Width != defaultWidth || opts.Height != defaultHeight || opts.InitialPosition == application.WindowXY {
		t.Fatalf("without a remembered state the defaults apply: %+v", opts)
	}

	saved := settings.WindowState{X: 200, Y: 150, Width: 1000, Height: 640, Maximised: true}
	opts = windowOptions(onTwoMonitors, general, saved, true)
	if opts.Width != 1000 || opts.Height != 640 || opts.X != 200 || opts.Y != 150 ||
		opts.InitialPosition != application.WindowXY || opts.StartState != application.WindowStateMaximised {
		t.Fatalf("the remembered state must be restored: %+v", opts)
	}

	onSecond := settings.WindowState{X: 2000, Y: 50, Width: 1000, Height: 640}
	if opts = windowOptions(onTwoMonitors, general, onSecond, true); opts.InitialPosition != application.WindowXY || opts.X != 2000 {
		t.Fatalf("a position on the second monitor is valid: %+v", opts)
	}

	offScreen := settings.WindowState{X: 9000, Y: 150, Width: 1000, Height: 640}
	if opts = windowOptions(onTwoMonitors, general, offScreen, true); opts.InitialPosition == application.WindowXY || opts.Width != 1000 {
		t.Fatalf("an off-screen position is dropped but the size is kept: %+v", opts)
	}

	tiny := settings.WindowState{X: 0, Y: 0, Width: 100, Height: 100}
	if opts = windowOptions(onTwoMonitors, general, tiny, true); opts.Width != defaultWidth {
		t.Fatalf("a size below the minimum must be ignored: %+v", opts)
	}
}

func TestStartMinimized(t *testing.T) {
	g := settings.Default().General
	g.StartMinimized = true
	if opts := windowOptions(onTwoMonitors, g, settings.WindowState{}, false); opts.StartState != application.WindowStateMinimised || opts.Hidden {
		t.Errorf("without a tray the window starts minimized to the taskbar: %+v", opts)
	}
	g.Tray = true
	if opts := windowOptions(onTwoMonitors, g, settings.WindowState{}, false); !opts.Hidden {
		t.Errorf("with a tray the window starts hidden in it: %+v", opts)
	}
}
