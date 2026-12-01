// Package catalog lists the official Dash docsets and installs them. It uses
// the same endpoints as Zeal: the api.zealdocs.org index and the
// go.zealdocs.org redirector in front of Kapeli's mirrors.
package catalog

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	defaultIndexURL    = "https://api.zealdocs.org/v1/docsets"
	defaultDownloadURL = "https://go.zealdocs.org/d/com.kapeli"
	defaultTTL         = 24 * time.Hour

	// maxExtracted bounds the unpacked size so a corrupt or hostile archive
	// cannot fill the disk.
	maxExtracted = 3 << 30
)

// validName restricts docset names to what the index uses, since the name ends
// up in a URL and a directory name.
var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// Entry is a docset offered by the catalog.
type Entry struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Versions []string `json:"versions"`
	Size     int64    `json:"size"`
	Extra    struct {
		Keywords []string `json:"keywords"`
	} `json:"extra"`
	// Icon and Icon2x are base64 PNGs. Official Kapeli archives do not carry
	// their own icon, so the index is where they come from.
	Icon   string `json:"icon"`
	Icon2x string `json:"icon2x"`
}

// Latest returns the newest version listed, or "" when the index has none.
func (e Entry) Latest() string {
	if len(e.Versions) == 0 {
		return ""
	}
	return e.Versions[0]
}

// Client talks to the catalog. The zero value is not usable; use New.
type Client struct {
	mu          sync.RWMutex // guards HTTP, which SetTransport can replace while requests run
	HTTP        *http.Client
	CacheFile   string        // where the index is cached between runs
	TTL         time.Duration // how long a cached index stays fresh
	IndexURL    string
	DownloadURL string
}

// New returns a client that caches the index at cacheFile.
func New(cacheFile string) *Client {
	return &Client{
		HTTP:        &http.Client{}, // no overall timeout: docsets are large
		CacheFile:   cacheFile,
		TTL:         defaultTTL,
		IndexURL:    defaultIndexURL,
		DownloadURL: defaultDownloadURL,
	}
}

// httpClient is the client to use for the next request.
func (c *Client) httpClient() *http.Client {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.HTTP
}

// SetTransport changes how the client reaches the network, for example to go
// through a proxy. Requests already in flight keep the old one. There is still
// no overall timeout: docsets are large.
func (c *Client) SetTransport(rt http.RoundTripper) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.HTTP = &http.Client{Transport: rt}
}

// Probe fetches the first kilobyte of the catalog index to check that the
// network (and the proxy, if there is one) works, and returns how long it took.
func (c *Client) Probe(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.IndexURL, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusProxyAuthRequired:
		return 0, errors.New("the proxy asked for credentials that were not accepted (407)")
	default:
		return 0, fmt.Errorf("the catalog answered %s", resp.Status)
	}
	if _, err := io.CopyN(io.Discard, resp.Body, 1024); err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	return time.Since(start), nil
}

// List returns the catalog, from the cache when fresh. If the network fails
// it falls back to a stale cache so the catalog still opens offline.
func (c *Client) List(ctx context.Context) ([]Entry, error) {
	if st, err := os.Stat(c.CacheFile); err == nil && time.Since(st.ModTime()) < c.TTL {
		if entries, err := readIndex(c.CacheFile); err == nil {
			return entries, nil
		}
	}

	data, err := c.fetchIndex(ctx)
	if err != nil {
		if entries, cacheErr := readIndex(c.CacheFile); cacheErr == nil {
			return entries, nil
		}
		return nil, err
	}
	return c.parseAndCache(data)
}

// Refresh refetches the index whatever the age of the cache. Unlike List it
// never falls back to a stale copy: the caller asked for fresh data and should
// hear about a failure.
func (c *Client) Refresh(ctx context.Context) ([]Entry, error) {
	data, err := c.fetchIndex(ctx)
	if err != nil {
		return nil, err
	}
	return c.parseAndCache(data)
}

func (c *Client) parseAndCache(data []byte) ([]Entry, error) {
	var entries []Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parse catalog: %w", err)
	}
	_ = writeAtomic(c.CacheFile, data) // a failed cache write only costs a refetch
	return entries, nil
}

func (c *Client) fetchIndex(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.IndexURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("catalog: %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func readIndex(file string) ([]Entry, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	return entries, json.Unmarshal(data, &entries)
}

func writeAtomic(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// Folder renames are retried because on Windows an antivirus or indexer that
// is scanning the freshly unpacked files makes them fail with "Access is
// denied" or a sharing violation until the scan lets go.
var (
	renameFn     = os.Rename
	renameTries  = 20
	renameDelay  = 500 * time.Millisecond
	errSharingNo = syscall.Errno(32) // ERROR_SHARING_VIOLATION
)

func renameRetry(from, to string) error {
	var err error
	for i := 0; i < renameTries; i++ {
		if err = renameFn(from, to); err == nil {
			return nil
		}
		if runtime.GOOS != "windows" || !(errors.Is(err, fs.ErrPermission) || errors.Is(err, errSharingNo)) {
			return err
		}
		time.Sleep(renameDelay)
	}
	return err
}

// Install downloads the latest version of e into libDir/<name>.docset.
// progress receives bytes downloaded and the total (-1 when unknown). The
// docset appears atomically: it is unpacked to a ".partial" folder and renamed
// only after the whole archive has been read and verified by gzip's checksum.
func (c *Client) Install(ctx context.Context, e Entry, libDir string, progress func(done, total int64)) error {
	if !validName.MatchString(e.Name) {
		return fmt.Errorf("invalid docset name %q", e.Name)
	}
	final := filepath.Join(libDir, e.Name+".docset")
	if _, err := os.Stat(final); err == nil {
		return fmt.Errorf("%s is already installed", e.Name)
	}
	partial, err := c.stage(ctx, e, final, progress)
	if err != nil {
		return err
	}
	if err := renameRetry(partial, final); err != nil {
		_ = os.RemoveAll(partial)
		return err
	}
	return nil
}

// Update replaces the installed copy of e in libDir with the latest version.
// The old docset is left untouched until the new one has downloaded and
// verified; beforeSwap (may be nil) then runs so the caller can release open
// files, and the old folder is restored if the swap fails.
func (c *Client) Update(ctx context.Context, e Entry, libDir string, progress func(done, total int64), beforeSwap func() error) error {
	if !validName.MatchString(e.Name) {
		return fmt.Errorf("invalid docset name %q", e.Name)
	}
	final := filepath.Join(libDir, e.Name+".docset")
	if _, err := os.Stat(final); err != nil {
		return fmt.Errorf("%s is not installed", e.Name)
	}
	partial, err := c.stage(ctx, e, final, progress)
	if err != nil {
		return err
	}
	return swap(final, partial, beforeSwap)
}

// swap replaces the folder final with the staged folder partial. beforeSwap (may
// be nil) runs first so the caller can release open files; the old folder is
// restored if the swap fails. partial is gone afterwards, whatever the outcome.
func swap(final, partial string, beforeSwap func() error) error {
	if beforeSwap != nil {
		if err := beforeSwap(); err != nil {
			_ = os.RemoveAll(partial)
			return err
		}
	}
	old := final + ".old"
	if err := os.RemoveAll(old); err != nil {
		_ = os.RemoveAll(partial)
		return err
	}
	if err := renameRetry(final, old); err != nil {
		_ = os.RemoveAll(partial)
		return err
	}
	if err := renameRetry(partial, final); err != nil {
		_ = renameRetry(old, final) // put the previous version back
		_ = os.RemoveAll(partial)
		return err
	}
	_ = os.RemoveAll(old) // best effort: a leftover ".old" folder is never loaded
	return nil
}

// stage downloads e into "<final>.partial" and returns that path. On failure
// nothing is left behind.
func (c *Client) stage(ctx context.Context, e Entry, final string, progress func(done, total int64)) (string, error) {
	partial := final + ".partial"
	if err := os.RemoveAll(partial); err != nil {
		return "", err
	}
	if err := os.MkdirAll(partial, 0o755); err != nil {
		return "", err
	}
	if err := c.download(ctx, e, partial, progress); err != nil {
		_ = os.RemoveAll(partial)
		return "", err
	}
	return partial, nil
}

func (c *Client) download(ctx context.Context, e Entry, dest string, progress func(done, total int64)) error {
	src := c.DownloadURL + "/" + url.PathEscape(e.Name) + "/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return err
	}
	client := c.httpClient()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusOK {
		resp, err = resolveGateway(ctx, client, resp)
		if err != nil {
			return fmt.Errorf("download %s: %w", e.Name, err)
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", e.Name, resp.Status)
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		return errWebPage(e.Name)
	}

	body := &countingReader{r: resp.Body, total: resp.ContentLength, progress: progress}
	if _, err := extract(body, dest); err != nil {
		return fmt.Errorf("unpack %s: %w", e.Name, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "Contents", "Info.plist")); err != nil {
		return fmt.Errorf("%s: archive is not a docset (no Contents/Info.plist)", e.Name)
	}
	_ = writeIcons(dest, e) // cosmetic: a missing icon must not fail the install
	return writeMeta(dest, e)
}

// maxIconBytes bounds an icon taken from the index.
const maxIconBytes = 1 << 20

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// writeIcons stores the icons from the index in the docset folder, as
// icon.png and icon@2x.png, unless the archive already shipped its own.
// Entries that are not valid base64 PNGs are skipped.
func writeIcons(dir string, e Entry) error {
	for _, ic := range []struct{ name, data string }{{"icon.png", e.Icon}, {"icon@2x.png", e.Icon2x}} {
		path := filepath.Join(dir, ic.name)
		if ic.data == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(ic.data)
		if err != nil || len(raw) > maxIconBytes || !bytes.HasPrefix(raw, pngMagic) {
			continue
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// writeMeta records the catalog metadata next to the docset, in the format
// Zeal uses, so titles, versions and keywords survive without the network.
func writeMeta(dir string, e Entry) error {
	meta := map[string]any{"name": e.Name, "title": e.Title, "version": e.Latest()}
	if len(e.Extra.Keywords) > 0 {
		meta["extra"] = map[string]any{"keywords": e.Extra.Keywords}
	}
	data, err := json.MarshalIndent(meta, "", "    ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "meta.json"), data, 0o644)
}

type countingReader struct {
	r        io.Reader
	done     int64
	total    int64
	progress func(done, total int64)
	lastEmit int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if c.progress != nil && (c.done-c.lastEmit >= 256<<10 || err != nil) {
		c.lastEmit = c.done
		c.progress(c.done, c.total)
	}
	return n, err
}

// extract unpacks a gzip'd tar into dest, dropping the archive's top-level
// "<Name>.docset" folder, whose name it returns. Writes go through os.Root,
// which rejects any path that would escape dest.
func extract(r io.Reader, dest string) (string, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return "", err
	}
	defer zr.Close()

	root, err := os.OpenRoot(dest)
	if err != nil {
		return "", err
	}
	defer root.Close()

	tr := tar.NewReader(zr)
	var written int64
	var top string
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			// Drain so gzip verifies its trailing checksum.
			_, err := io.Copy(io.Discard, zr)
			return top, err
		}
		if err != nil {
			return "", err
		}
		clean := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			return "", fmt.Errorf("unsafe path in archive: %q", h.Name)
		}
		first, rel, ok := strings.Cut(clean, "/")
		if top == "" {
			top = first
		} else if first != top {
			return "", fmt.Errorf("the archive has more than one top-level folder (%q and %q)", top, first)
		}
		if !ok || rel == "" {
			continue // the top-level folder itself
		}

		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(rel, 0o755); err != nil {
				return "", err
			}
		case tar.TypeReg:
			if dir := path.Dir(rel); dir != "." {
				if err := root.MkdirAll(dir, 0o755); err != nil {
					return "", err
				}
			}
			out, err := root.Create(rel)
			if err != nil {
				return "", err
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, maxExtracted-written+1))
			if closeErr := out.Close(); copyErr == nil {
				copyErr = closeErr
			}
			if copyErr != nil {
				return "", copyErr
			}
			if written += n; written > maxExtracted {
				return "", fmt.Errorf("archive exceeds %d bytes unpacked", int64(maxExtracted))
			}
		}
		// Symlinks, devices and pax headers are skipped on purpose.
	}
}
