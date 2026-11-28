package core

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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

// SamePath compares two paths the way Windows does: ignoring case.
func SamePath(a, b string) bool {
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

// checkFree refuses install, update and uninstall while the library is being
// moved to another folder.
func (l *Library) checkFree() error {
	if l.libraryBusy.Load() {
		return errors.New("the docset library is being changed; try again in a moment")
	}
	return nil
}

// ChangeDir points the library at another folder, an absolute path. With move
// set, the docsets of the current library go along (see relocate); without it
// the new folder is used as it is, and the docsets left in the old one are
// simply not seen any more. persist runs once the new folder is in use, to
// record it; if it fails, everything is put back. Nothing changes on failure.
// "library:move" events report the progress of a move.
func (l *Library) ChangeDir(target string, move bool, persist func() error) error {
	if !l.libraryBusy.CompareAndSwap(false, true) {
		return errors.New("the docset library is already being changed")
	}
	defer l.libraryBusy.Store(false)

	old := l.Dir()
	if SamePath(old, target) {
		return nil
	}
	if nested(old, target) {
		return errors.New("the new folder cannot be inside the current one, or contain it")
	}
	busy := false
	l.installing.Range(func(any, any) bool { busy = true; return false })
	if busy {
		return errors.New("wait for the running install or update to finish")
	}
	if err := ensureWritableDir(target); err != nil {
		return err
	}

	l.EnsureLoaded()
	l.loadMu.Lock()
	defer l.loadMu.Unlock()

	// Windows will not move a folder while its files are open.
	l.Close()

	var moved *relocation
	if move {
		var err error
		moved, err = relocate(old, target, func(done, total int, name string) {
			l.emit("library:move", map[string]any{"done": done, "total": total, "name": name})
		})
		if err != nil {
			l.reload() // reopen what was closed
			return fmt.Errorf("move docsets: %w", err)
		}
	}

	l.setDir(target)
	if err := persist(); err != nil {
		l.setDir(old)
		if moved != nil {
			moved.rollback()
		}
		l.reload()
		return err
	}
	l.reload()
	if moved != nil {
		if err := moved.commit(); err != nil {
			fmt.Fprintln(os.Stderr, "docview: the old docset copies could not all be removed:", err)
		}
	}
	return nil
}
