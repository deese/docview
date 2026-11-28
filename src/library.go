package main

import (
	"docview/internal/core"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// DocsetsDir is the folder docsets are installed into and read from.
func (a *App) DocsetsDir() string { return a.lib.Dir() }

// DefaultDocsetsDir is where the library lives when the settings do not say otherwise.
func (a *App) DefaultDocsetsDir() string { return a.defaultLibrary }

// PickFolder opens the system folder chooser. It returns "" if the user cancels.
func (a *App) PickFolder(title string) (string, error) {
	dialog := application.Get().Dialog.OpenFile().
		SetTitle(title).
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(true)
	if a.window != nil {
		dialog.AttachToWindow(a.window)
	}
	return dialog.PromptForSingleSelection()
}

// ChangeDocsetsDir points docview at another docsets folder; "" means the
// default. With move set, the docsets of the current library go along; without
// it the new folder is used as it is, and the docsets left in the old one are
// simply not seen any more. Nothing changes if it fails.
func (a *App) ChangeDocsetsDir(dir string, move bool) error {
	target, custom, err := a.resolveLibrary(dir)
	if err != nil {
		return err
	}
	return a.lib.ChangeDir(target, move, func() error {
		next := a.Settings()
		next.General.DocsetsDir = ""
		if custom {
			next.General.DocsetsDir = target
		}
		return a.SaveSettings(next)
	})
}

// resolveLibrary turns the requested folder into an absolute path. custom is
// false when it is the default one.
func (a *App) resolveLibrary(dir string) (target string, custom bool, err error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return a.defaultLibrary, false, nil
	}
	if !filepath.IsAbs(dir) {
		return "", false, fmt.Errorf("the docsets folder %q must be an absolute path", dir)
	}
	target = filepath.Clean(dir)
	return target, !core.SamePath(target, a.defaultLibrary), nil
}
