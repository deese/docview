package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeDocsets creates "<name>.docset" folders with one file each, plus a stray
// file that is not a docset.
func makeDocsets(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, name+".docset", "Contents")
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "data.txt"), []byte("content of "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not a docset"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func noProgress(int, int, string) {}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestRelocateByRename(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	makeDocsets(t, src, "a", "b")

	var seen []string
	r, err := relocate(src, dst, func(done, total int, name string) { seen = append(seen, name) })
	if err != nil {
		t.Fatal(err)
	}
	if err := r.commit(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		got, err := os.ReadFile(filepath.Join(dst, name+".docset", "Contents", "data.txt"))
		if err != nil || string(got) != "content of "+name {
			t.Errorf("%s was not moved intact: %q, %v", name, got, err)
		}
		if exists(filepath.Join(src, name+".docset")) {
			t.Errorf("%s is still in the old folder", name)
		}
	}
	if !exists(filepath.Join(src, "notes.txt")) || exists(filepath.Join(dst, "notes.txt")) {
		t.Error("files that are not docsets must stay where they are")
	}
	if len(seen) != 3 { // a, b, and the final report
		t.Errorf("progress reported %v", seen)
	}
}

func TestRelocateFallsBackToCopyAndKeepsOriginalsUntilCommit(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	makeDocsets(t, src, "a")
	renameFn = func(string, string) error { return errors.New("cross-device link") }
	t.Cleanup(func() { renameFn = os.Rename })

	r, err := relocate(src, dst, noProgress)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(src, "a.docset")) || !exists(filepath.Join(dst, "a.docset", "Contents", "data.txt")) {
		t.Fatal("after a copy both the original and the copy must exist until commit")
	}
	if exists(filepath.Join(dst, "a.docset.partial")) {
		t.Error("the temporary copy folder must be gone")
	}
	if err := r.commit(); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(src, "a.docset")) {
		t.Error("commit must remove the original of a copied docset")
	}
}

func TestRelocateRefusesToOverwrite(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	makeDocsets(t, src, "a", "b")
	makeDocsets(t, dst, "b") // already there
	if _, err := relocate(src, dst, noProgress); err == nil || !strings.Contains(err.Error(), "b.docset") {
		t.Fatalf("expected a refusal naming b.docset, got %v", err)
	}
	if !exists(filepath.Join(src, "a.docset")) || exists(filepath.Join(dst, "a.docset")) {
		t.Error("nothing may be moved when the move is refused")
	}
}

func TestRelocateRollsBackWhenALaterDocsetFails(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	makeDocsets(t, src, "first", "second")
	// "first" renames fine; "second" cannot be renamed and then cannot be copied either.
	renameFn = func(from, to string) error {
		if strings.Contains(from, "second") {
			return errors.New("cross-device link")
		}
		return os.Rename(from, to)
	}
	copyFn = func(string, string) error { return errors.New("disk full") }
	t.Cleanup(func() { renameFn, copyFn = os.Rename, copyTree })

	if _, err := relocate(src, dst, noProgress); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("expected the copy failure, got %v", err)
	}
	for _, name := range []string{"first", "second"} {
		if !exists(filepath.Join(src, name+".docset", "Contents", "data.txt")) {
			t.Errorf("%s must be back in the old folder", name)
		}
		if exists(filepath.Join(dst, name+".docset")) {
			t.Errorf("%s must not be left in the new folder", name)
		}
	}
}

func TestChangeDirRefusesWhileBusy(t *testing.T) {
	tmp := t.TempDir()
	l := New(Config{CacheDir: filepath.Join(tmp, "cache"), Dirs: []string{filepath.Join(tmp, "lib")}})
	t.Cleanup(l.Close)
	persist := func() error { return nil }

	l.installing.Store("Other", true) // an install is running
	if err := l.ChangeDir(filepath.Join(tmp, "x"), true, persist); err == nil || !strings.Contains(err.Error(), "install") {
		t.Fatalf("a change during an install must be refused, got %v", err)
	}
	l.installing.Delete("Other")

	l.libraryBusy.Store(true) // a change is running: installs and uninstalls wait
	if err := l.Uninstall("fake"); err == nil || !strings.Contains(err.Error(), "being changed") {
		t.Errorf("uninstall must wait while the library is being changed, got %v", err)
	}
	if err := l.Install("Fake"); err == nil || !strings.Contains(err.Error(), "being changed") {
		t.Errorf("install must wait while the library is being changed, got %v", err)
	}
	l.libraryBusy.Store(false)
}
