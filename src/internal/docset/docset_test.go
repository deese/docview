package docset

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zealTerraform points at a locally installed tarix docset; the test is
// skipped when it is not present.
func zealTerraform(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Zeal", "Zeal", "docsets", "Terraform_Contrib.docset")
	if _, err := os.Stat(dir); err != nil {
		t.Skip("Terraform_Contrib.docset not installed")
	}
	return dir
}

func TestLoadTarixDocset(t *testing.T) {
	d, err := Load(zealTerraform(t))
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "terraform-contrib" || len(d.Entries) < 1000 || d.Ready() {
		t.Fatalf("unexpected docset: id=%s entries=%d ready=%v", d.ID, len(d.Entries), d.Ready())
	}
	if !d.Matches("terraform") {
		t.Fatalf("keywords not matched: %v", d.Keywords)
	}
	t.Logf("%s (%s): %d entries, keywords=%v, index=%s", d.Title, d.ID, len(d.Entries), d.Keywords, d.IndexPath)
}

// TestDiscoverZeal loads every docset Zeal has installed and reports load times.
func TestDiscoverZeal(t *testing.T) {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Zeal", "Zeal", "docsets")
	if _, err := os.Stat(dir); err != nil {
		t.Skip("Zeal docsets folder not present")
	}
	start := time.Now()
	found, failed := Discover(dir)
	for _, d := range found {
		defer d.Close()
		t.Logf("%s: %d entries, keywords=%v, ready=%v", d.ID, len(d.Entries), d.Keywords, d.Ready())
	}
	for path, err := range failed {
		t.Errorf("failed to load %s: %v", path, err)
	}
	t.Logf("discovered %d docsets in %s", len(found), time.Since(start))
}

func TestExtract(t *testing.T) {
	d, err := Load(zealTerraform(t))
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	if err := d.EnsureDocuments(cache, nil); err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	page, _, _ := strings.Cut(d.Entries[0].Path, "#")
	data, err := d.Read(page)
	if err != nil || len(data) == 0 {
		t.Fatalf("first entry %q not readable: %v", page, err)
	}
	if _, err := d.Read("../escape.html"); err == nil {
		t.Fatal("path traversal must not resolve")
	}
	if _, err := d.Read("does/not/exist.html"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing file should be ErrNotFound, got %v", err)
	}
}
