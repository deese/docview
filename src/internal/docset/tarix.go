package docset

import (
	"archive/tar"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const documentsMarker = ".docset/Contents/Resources/Documents/"

// EnsureDocuments converts a tarix-packed docset into cacheDir/<id>/docs.sqlite
// the first time it is needed and opens it as the docset Source. progress,
// when not nil, receives the number of files stored so far.
func (d *Docset) EnsureDocuments(cacheDir string, progress func(files int)) error {
	if d.Ready() {
		return nil
	}
	dir := filepath.Join(cacheDir, d.ID)
	pack := filepath.Join(dir, "docs.sqlite")
	done := filepath.Join(dir, ".complete")

	if _, err := os.Stat(done); err != nil {
		// Start clean so an interrupted run cannot leave a partial pack behind.
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := buildPack(d.tarix, pack, progress); err != nil {
			return fmt.Errorf("pack %s: %w", d.ID, err)
		}
		if err := os.WriteFile(done, nil, 0o644); err != nil {
			return err
		}
	}

	src, err := openPack(pack)
	if err != nil {
		return err
	}
	d.setSource(src)
	return nil
}

func buildPack(archive, pack string, progress func(int)) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zr.Close()

	db, err := sql.Open("sqlite", "file:"+toURIPath(pack)+"?_pragma=journal_mode(off)&_pragma=synchronous(off)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(packSchema); err != nil {
		return err
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after a successful Commit
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO files(path, z, data) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	tr := tar.NewReader(zr)
	var raw, comp bytes.Buffer
	count := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		_, rel, ok := strings.Cut(h.Name, documentsMarker)
		if !ok || rel == "" {
			continue
		}

		raw.Reset()
		if _, err := io.Copy(&raw, tr); err != nil {
			return err
		}
		data, z := raw.Bytes(), 0
		comp.Reset()
		if fw, err := flate.NewWriter(&comp, flate.BestSpeed); err == nil {
			_, werr := fw.Write(data)
			if cerr := fw.Close(); werr == nil && cerr == nil && comp.Len() < len(data) {
				data, z = comp.Bytes(), 1
			}
		}
		if _, err := stmt.Exec(rel, z, data); err != nil {
			return err
		}
		count++
		if progress != nil && count%500 == 0 {
			progress(count)
		}
	}
	return tx.Commit()
}
