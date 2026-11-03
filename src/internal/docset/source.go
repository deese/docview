package docset

import (
	"bytes"
	"compress/flate"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

// ErrNotFound is returned when a documentation file does not exist.
var ErrNotFound = fs.ErrNotExist

// ErrNotReady is returned when a tarix docset has not been packed yet.
var ErrNotReady = errors.New("docset documentation is not prepared yet")

// Ready reports whether the documentation can be read.
func (d *Docset) Ready() bool {
	d.srcMu.RLock()
	defer d.srcMu.RUnlock()
	return d.source != nil
}

// Read returns a documentation file by docset-relative path.
func (d *Docset) Read(rel string) ([]byte, error) {
	d.srcMu.RLock()
	defer d.srcMu.RUnlock()
	if d.source == nil {
		return nil, ErrNotReady
	}
	return d.source.Read(rel)
}

func (d *Docset) setSource(s Source) {
	d.srcMu.Lock()
	d.source = s
	d.srcMu.Unlock()
}

// Source serves documentation files addressed by docset-relative path.
type Source interface {
	Read(rel string) ([]byte, error)
	Close() error
}

type dirSource struct{ root *os.Root }

func openDirSource(dir string) (Source, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &dirSource{root: root}, nil
}

// Read rejects any path escaping the root, including via "..".
func (s *dirSource) Read(rel string) ([]byte, error) {
	f, err := s.root.Open(path.Clean(strings.TrimPrefix(rel, "/")))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.IsDir() {
		return nil, ErrNotFound
	}
	return io.ReadAll(f)
}

func (s *dirSource) Close() error { return s.root.Close() }

// packSource reads from a single SQLite file holding deflate-compressed
// documents. One file avoids the per-file cost of writing tens of thousands
// of small files on Windows.
type packSource struct {
	db   *sql.DB
	stmt *sql.Stmt
}

const packSchema = `CREATE TABLE IF NOT EXISTS files (
	path TEXT PRIMARY KEY COLLATE NOCASE,
	z    INTEGER NOT NULL,
	data BLOB NOT NULL
) WITHOUT ROWID`

func openPack(file string) (Source, error) {
	db, err := sql.Open("sqlite", "file:"+toURIPath(file)+"?mode=ro&immutable=1")
	if err != nil {
		return nil, err
	}
	stmt, err := db.Prepare(`SELECT z, data FROM files WHERE path = ?`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &packSource{db: db, stmt: stmt}, nil
}

func (s *packSource) Read(rel string) ([]byte, error) {
	var z int
	var data []byte
	err := s.stmt.QueryRow(path.Clean(strings.TrimPrefix(rel, "/"))).Scan(&z, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if z == 0 {
		return data, nil
	}
	return io.ReadAll(flate.NewReader(bytes.NewReader(data)))
}

func (s *packSource) Close() error {
	s.stmt.Close()
	return s.db.Close()
}

func toURIPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if len(p) > 1 && p[1] == ':' {
		p = "/" + p
	}
	return p
}
