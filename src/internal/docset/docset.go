// Package docset reads Dash-compatible docsets (searchIndex and Core Data
// index variants, plain and tarix-packed documentation).
package docset

import (
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, no CGO required
)

// Entry is a single indexed symbol.
type Entry struct {
	Name string
	Type string
	Path string // relative to the docset document root, may include #anchor
}

// Docset is an opened docset bundle.
type Docset struct {
	ID       string
	Name     string
	Title    string
	Version  string // from meta.json; empty when the docset has none
	Dir      string
	Icon     string // path to the bundle's icon (icon@2x.png preferred); empty when it has none
	Keywords []string
	Entries  []Entry

	IndexPath string // landing page, relative to the document root

	// source serves the documentation files. It is nil while the docset is
	// still tarix-packed; call EnsureDocuments before reading. It is guarded
	// by srcMu because packing runs in the background while pages are served.
	srcMu  sync.RWMutex
	source Source
	tarix  string

	iconMu   sync.Mutex // guards iconData, the cached result of IconPNG
	iconData []byte
}

var dashEntryTag = regexp.MustCompile(`<dash_entry_[^>]*>`)

// Load opens the docset bundle in dir and reads its symbol index.
func Load(dir string) (*Docset, error) {
	res := filepath.Join(dir, "Contents", "Resources")
	plist, err := readPlist(filepath.Join(dir, "Contents", "Info.plist"))
	if err != nil {
		return nil, fmt.Errorf("read Info.plist: %w", err)
	}

	stem := strings.TrimSuffix(filepath.Base(dir), ".docset")
	d := &Docset{
		ID:        Slug(stem),
		Name:      firstNonEmpty(plist["CFBundleName"], stem),
		Dir:       dir,
		IndexPath: plist["dashIndexFilePath"],
	}
	d.Title = d.Name

	var meta struct {
		Title   string `json:"title"`
		Version string `json:"version"`
		Extra   struct {
			Keywords []string `json:"keywords"`
		} `json:"extra"`
	}
	for _, name := range []string{"meta.json", "docset.json"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			_ = json.Unmarshal(b, &meta)
		}
	}
	d.Title = firstNonEmpty(meta.Title, d.Title)
	d.Version = meta.Version
	for _, name := range []string{"icon@2x.png", "icon.png"} {
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && !st.IsDir() {
			d.Icon = filepath.Join(dir, name)
			break
		}
	}
	d.Keywords = buildKeywords(stem, d.Name, plist["DocSetPlatformFamily"], plist["CFBundleIdentifier"], meta.Extra.Keywords)

	docs := filepath.Join(res, "Documents")
	if st, err := os.Stat(docs); err == nil && st.IsDir() {
		if d.source, err = openDirSource(docs); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(filepath.Join(res, "tarix.tgz")); err == nil {
		d.tarix = filepath.Join(res, "tarix.tgz")
	} else {
		return nil, errors.New("no Documents folder and no tarix.tgz")
	}

	if d.Entries, err = readEntries(filepath.Join(res, "docSet.dsidx")); err != nil {
		return nil, fmt.Errorf("read index: %w", err)
	}
	return d, nil
}

func readEntries(path string) ([]Entry, error) {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro&immutable=1")
	if err != nil {
		return nil, err
	}
	defer db.Close()

	// Newer docsets use searchIndex; older ones use a Core Data schema.
	queries := []string{
		`SELECT name, type, path FROM searchIndex`,
		`SELECT t.ZTOKENNAME, tt.ZTYPENAME, f.ZPATH, COALESCE(m.ZANCHOR, '')
		 FROM ZTOKEN t
		 JOIN ZTOKENMETAINFORMATION m ON t.ZMETAINFORMATION = m.Z_PK
		 JOIN ZFILEPATH f ON m.ZFILE = f.Z_PK
		 JOIN ZTOKENTYPE tt ON t.ZTOKENTYPE = tt.Z_PK`,
	}
	var lastErr error
	for _, q := range queries {
		entries, err := scanEntries(db, q)
		if err == nil {
			return entries, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func scanEntries(db *sql.DB, query string) ([]Entry, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, _ := rows.Columns()
	var entries []Entry
	for rows.Next() {
		var name, typ, path sql.NullString
		var anchor sql.NullString
		dest := []any{&name, &typ, &path}
		if len(cols) == 4 {
			dest = append(dest, &anchor)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		p := dashEntryTag.ReplaceAllString(path.String, "")
		if anchor.String != "" {
			p += "#" + anchor.String
		}
		entries = append(entries, Entry{Name: name.String, Type: NormalizeType(typ.String), Path: p})
	}
	return entries, rows.Err()
}

// Matches reports whether a "prefix:" scope selects this docset.
func (d *Docset) Matches(prefix string) bool {
	prefix = strings.ToLower(prefix)
	for _, k := range d.Keywords {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func buildKeywords(parts ...any) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, p := range parts {
		switch v := p.(type) {
		case string:
			add(v)
			// "Terraform_Contrib" also answers to "terraform".
			if words := strings.FieldsFunc(v, func(r rune) bool { return r == '_' || r == ' ' || r == '-' }); len(words) > 0 {
				add(words[0])
			}
		case []string:
			for _, s := range v {
				add(s)
			}
		}
	}
	for _, k := range out[:len(out):len(out)] {
		if alias, ok := keywordAliases[k]; ok {
			add(alias)
		}
	}
	return out
}

// keywordAliases adds the short scope prefixes people actually type.
var keywordAliases = map[string]string{
	"python": "py", "terraform": "tf", "javascript": "js", "typescript": "ts",
	"kubernetes": "k8s", "postgresql": "pg", "golang": "go", "bash": "sh",
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug converts a docset name or folder stem into its ID: "Python_3" becomes
// "python-3".
func Slug(s string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// readPlist extracts top-level string/bool values from a simple Info.plist.
func readPlist(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	out := map[string]string{}
	dec := xml.NewDecoder(f)
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	var key string
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "key":
			var s string
			if err := dec.DecodeElement(&s, &start); err != nil {
				return out, err
			}
			key = s
		case "string":
			var s string
			if err := dec.DecodeElement(&s, &start); err != nil {
				return out, err
			}
			if key != "" {
				out[key] = strings.TrimSpace(s)
				key = ""
			}
		case "true", "false":
			if key != "" {
				out[key] = start.Name.Local
				key = ""
			}
		}
	}
}
