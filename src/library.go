package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// renameFn and copyFn are what relocate uses to move a docset folder. Tests
// replace them to exercise the fallback and the rollback.
var (
	renameFn = os.Rename
	copyFn   = copyTree
)

// relocation is a docset move in progress: everything is already in the new
// place, but nothing has been thrown away yet.
type relocation struct {
	done []movedDocset
}

type movedDocset struct {
	from, to string
	copied   bool // true when it was copied (the original is still there)
}

// commit finishes the move by deleting the originals of the folders that had to
// be copied (a rename leaves nothing behind).
func (r *relocation) commit() error {
	var errs []error
	for _, m := range r.done {
		if m.copied {
			if err := os.RemoveAll(m.from); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// rollback puts everything back as it was.
func (r *relocation) rollback() {
	for i := len(r.done) - 1; i >= 0; i-- {
		m := r.done[i]
		if m.copied {
			_ = os.RemoveAll(m.to)
		} else {
			_ = renameFn(m.to, m.from)
		}
	}
	r.done = nil
}

// relocate moves every "*.docset" folder from src to dst. A folder is renamed
// when possible (instant, same volume) and copied otherwise, keeping the
// original until commit. If anything fails, what was already moved is put back
// and the error is returned, so a failure never leaves the library half moved.
// A docset that already exists in dst makes it refuse before touching anything.
func relocate(src, dst string, progress func(done, total int, name string)) (*relocation, error) {
	entries, err := os.ReadDir(src)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".docset") {
			names = append(names, e.Name())
		}
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(dst, name)); err == nil {
			return nil, fmt.Errorf("%s already exists in the new folder", name)
		}
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return nil, err
	}

	r := &relocation{}
	for i, name := range names {
		progress(i, len(names), name)
		from, to := filepath.Join(src, name), filepath.Join(dst, name)
		if err := renameFn(from, to); err == nil {
			r.done = append(r.done, movedDocset{from: from, to: to})
			continue
		}
		// Another volume, or the rename was refused: copy, and delete the
		// original only at commit.
		partial := to + ".partial"
		_ = os.RemoveAll(partial)
		if err := copyFn(from, partial); err != nil {
			_ = os.RemoveAll(partial)
			r.rollback()
			return nil, fmt.Errorf("copy %s: %w", name, err)
		}
		if err := os.Rename(partial, to); err != nil {
			_ = os.RemoveAll(partial)
			r.rollback()
			return nil, fmt.Errorf("move %s: %w", name, err)
		}
		r.done = append(r.done, movedDocset{from: from, to: to, copied: true})
	}
	progress(len(names), len(names), "")
	return r, nil
}

// copyTree copies a directory tree. Symlinks and special files are skipped.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type().IsRegular():
			return copyFile(path, target)
		}
		return nil
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// samePath compares two paths the way Windows does: ignoring case.
func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// nested reports whether one of the two folders is inside the other.
func nested(a, b string) bool {
	a = strings.ToLower(filepath.Clean(a)) + string(filepath.Separator)
	b = strings.ToLower(filepath.Clean(b)) + string(filepath.Separator)
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

// ensureWritableDir creates dir if needed and checks that files can be created in it.
func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".docview-write-test-*")
	if err != nil {
		return fmt.Errorf("%s is not writable: %w", dir, err)
	}
	name := probe.Name()
	probe.Close()
	return os.Remove(name)
}

// checkLibraryFree refuses install, update and uninstall while the library is
// being moved to another folder.
func (a *App) checkLibraryFree() error {
	if a.libraryBusy.Load() {
		return errors.New("the docset library is being changed; try again in a moment")
	}
	return nil
}

// DocsetsDir is the folder docsets are installed into and read from.
func (a *App) DocsetsDir() string { return a.library() }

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
// default. With move set, the docsets of the current library go along (see
// relocate); without it the new folder is used as it is, and the docsets left
// in the old one are simply not seen any more. Nothing changes if it fails.
func (a *App) ChangeDocsetsDir(dir string, move bool) error {
	if !a.libraryBusy.CompareAndSwap(false, true) {
		return errors.New("the docset library is already being changed")
	}
	defer a.libraryBusy.Store(false)

	target, custom, err := a.resolveLibrary(dir)
	if err != nil {
		return err
	}
	old := a.library()
	if samePath(old, target) {
		return nil
	}
	if nested(old, target) {
		return errors.New("the new folder cannot be inside the current one, or contain it")
	}
	busy := false
	a.installing.Range(func(any, any) bool { busy = true; return false })
	if busy {
		return errors.New("wait for the running install or update to finish")
	}
	if err := ensureWritableDir(target); err != nil {
		return err
	}

	a.ensureLoaded()
	a.loadMu.Lock()
	defer a.loadMu.Unlock()

	// Windows will not move a folder while its files are open.
	a.mu.Lock()
	for _, d := range a.docsets {
		d.Close()
	}
	a.mu.Unlock()

	var moved *relocation
	if move {
		moved, err = relocate(old, target, func(done, total int, name string) {
			a.emit("library:move", map[string]any{"done": done, "total": total, "name": name})
		})
		if err != nil {
			a.reload() // reopen what was closed
			return fmt.Errorf("move docsets: %w", err)
		}
	}

	a.setLibrary(target)
	next := a.Settings()
	next.General.DocsetsDir = ""
	if custom {
		next.General.DocsetsDir = target
	}
	if err := a.SaveSettings(next); err != nil {
		a.setLibrary(old)
		if moved != nil {
			moved.rollback()
		}
		a.reload()
		return err
	}
	a.reload()
	if moved != nil {
		if err := moved.commit(); err != nil {
			fmt.Fprintln(os.Stderr, "docview: the old docset copies could not all be removed:", err)
		}
	}
	return nil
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
	return target, !samePath(target, a.defaultLibrary), nil
}

func (a *App) setLibrary(dir string) {
	a.dirsMu.Lock()
	defer a.dirsMu.Unlock()
	a.dirs = []string{dir}
}
