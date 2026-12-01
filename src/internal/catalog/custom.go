package catalog

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Docsets that are not in the catalog: a URL that points either straight at a
// docset archive (.tgz) or at a Dash feed, a small XML file that names the
// current version and where to download it. Feeds are what Kapeli's user
// contributed docsets and most third-party docset repositories publish.

const (
	// maxFeedBytes bounds a feed document; real ones are a few hundred bytes.
	maxFeedBytes = 1 << 20
	// maxRedirects bounds how many redirects a download follows.
	maxRedirects = 10
	sourceFile   = "source.json"
)

var gzipMagic = []byte{0x1f, 0x8b}

// Source records where a custom docset came from, so it can be updated. It is
// stored in the docset folder as source.json.
type Source struct {
	// URL is what the user entered: an archive or a feed.
	URL string `json:"url"`
	// Version is the feed's version at install time; empty for a plain archive.
	Version string `json:"version,omitempty"`
	// Feed is true when URL is a feed, the only kind whose updates can be detected.
	Feed bool `json:"feed,omitempty"`
}

// Staged is a downloaded docset waiting in a ".partial" folder inside the library.
type Staged struct {
	Dir    string // the staging folder
	Name   string // the name the docset will have: its folder is <Name>.docset
	Source Source
}

// Discard deletes the staging folder.
func (s *Staged) Discard() { _ = os.RemoveAll(s.Dir) }

// ParseSourceURL checks a URL a user typed. Only https is accepted, so a
// download cannot be tampered with in transit, and credentials in the URL are
// refused because the URL is stored next to the docset.
func ParseSourceURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, errors.New("that is not a valid URL")
	}
	if u.Scheme != "https" {
		return nil, errors.New("only https:// addresses are accepted")
	}
	if u.User != nil {
		return nil, errors.New("the address must not contain a user name or password")
	}
	return u, nil
}

// httpsOnly is a redirect policy that never follows a link down to plain http.
func httpsOnly(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != "https" {
		return fmt.Errorf("refusing a redirect to %s://", req.URL.Scheme)
	}
	return nil
}

func (c *Client) getSource(ctx context.Context, raw string) (*http.Response, error) {
	u, err := ParseSourceURL(raw)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	client := *c.httpClient() // a copy: the redirect policy is ours, the transport (proxy) is shared
	client.CheckRedirect = httpsOnly
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", u.Host, resp.Status)
	}
	return resolveGateway(ctx, &client, resp)
}

// Fetch downloads the docset behind raw into a staging folder in libDir. raw is
// an archive or a Dash feed; which one is told by the content, not by the name.
// progress receives bytes downloaded and the total (-1 when unknown). The caller
// either commits the result (Commit, Replace) or discards it.
func (c *Client) Fetch(ctx context.Context, raw, libDir string, progress func(done, total int64)) (*Staged, error) {
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		return nil, err
	}
	resp, err := c.getSource(ctx, raw)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body := bufio.NewReader(resp.Body)
	if head, _ := body.Peek(len(gzipMagic)); bytes.Equal(head, gzipMagic) {
		return stageArchive(body, resp.ContentLength, raw, libDir, Source{URL: raw}, progress)
	}

	data, err := io.ReadAll(io.LimitReader(body, maxFeedBytes+1))
	if err != nil {
		return nil, err
	}
	feed, err := parseFeed(data)
	if err != nil {
		return nil, err
	}
	src := Source{URL: raw, Version: feed.Version, Feed: true}
	var lastErr error
	for _, mirror := range feed.URLs {
		st, err := c.fetchArchive(ctx, mirror, libDir, src, progress)
		if err == nil {
			return st, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		lastErr = err
	}
	return nil, lastErr
}

func (c *Client) fetchArchive(ctx context.Context, raw, libDir string, src Source, progress func(done, total int64)) (*Staged, error) {
	resp, err := c.getSource(ctx, raw)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return stageArchive(resp.Body, resp.ContentLength, raw, libDir, src, progress)
}

// feed is the part of a Dash feed that matters: the version, and one or more
// download addresses (mirrors, tried in order).
type feed struct {
	Version string   `xml:"version"`
	URLs    []string `xml:"url"`
}

func parseFeed(data []byte) (feed, error) {
	if len(data) > maxFeedBytes {
		return feed{}, errors.New("the address is neither a docset archive nor a feed: the file is too large")
	}
	var f feed
	if err := xml.Unmarshal(data, &f); err != nil {
		return feed{}, errors.New("the address is neither a docset archive (.tgz) nor a Dash feed (XML)")
	}
	f.Version = strings.TrimSpace(f.Version)
	if f.Version == "" && len(f.URLs) == 0 {
		return feed{}, errors.New("the address is neither a docset archive (.tgz) nor a Dash feed (XML)")
	}
	var urls []string
	for _, u := range f.URLs {
		if _, err := ParseSourceURL(u); err == nil {
			urls = append(urls, strings.TrimSpace(u))
		}
	}
	if len(urls) == 0 {
		return feed{}, errors.New("the feed lists no https download address")
	}
	f.URLs = urls
	return f, nil
}

// FeedVersion reads the current version a feed announces.
func (c *Client) FeedVersion(ctx context.Context, raw string) (string, error) {
	resp, err := c.getSource(ctx, raw)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes+1))
	if err != nil {
		return "", err
	}
	f, err := parseFeed(data)
	return f.Version, err
}

func stageArchive(r io.Reader, total int64, raw, libDir string, src Source, progress func(done, total int64)) (*Staged, error) {
	partial, err := os.MkdirTemp(libDir, "install-*.partial")
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Staged, error) {
		_ = os.RemoveAll(partial)
		return nil, err
	}

	top, err := extract(&countingReader{r: r, total: total, progress: progress}, partial)
	if err != nil {
		return fail(fmt.Errorf("unpack the docset: %w", err))
	}
	if _, err := os.Stat(filepath.Join(partial, "Contents", "Info.plist")); err != nil {
		return fail(errors.New("the archive is not a docset (no Contents/Info.plist)"))
	}
	name, err := docsetName(top, raw)
	if err != nil {
		return fail(err)
	}

	// Zeal-style metadata, unless the archive brought its own.
	if _, err := os.Stat(filepath.Join(partial, "meta.json")); err != nil {
		meta := map[string]any{"name": name}
		if src.Version != "" {
			meta["version"] = src.Version
		}
		data, _ := json.MarshalIndent(meta, "", "    ")
		if err := os.WriteFile(filepath.Join(partial, "meta.json"), data, 0o644); err != nil {
			return fail(err)
		}
	}
	data, _ := json.MarshalIndent(src, "", "    ")
	if err := os.WriteFile(filepath.Join(partial, sourceFile), data, 0o644); err != nil {
		return fail(err)
	}
	return &Staged{Dir: partial, Name: name, Source: src}, nil
}

var (
	unsafeNameChars = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)
	docsetSuffix    = regexp.MustCompile(`(?i)\.docset$`)
)

// docsetName works out the name for a downloaded docset: the archive's own
// folder name when it is usable, or else the last part of the URL. The name ends
// up as a folder name, so anything outside letters, digits, "_", "." and "-" is
// replaced.
func docsetName(top, raw string) (string, error) {
	candidates := []string{docsetSuffix.ReplaceAllString(top, "")}
	if u, err := url.Parse(raw); err == nil {
		base := path.Base(u.Path)
		base = strings.TrimSuffix(strings.TrimSuffix(base, ".gz"), ".tar")
		base = strings.TrimSuffix(base, ".tgz")
		candidates = append(candidates, docsetSuffix.ReplaceAllString(base, ""))
	}
	for _, c := range candidates {
		c = strings.TrimLeft(unsafeNameChars.ReplaceAllString(c, "_"), "_.-")
		if c != "" && validName.MatchString(c) {
			return c, nil
		}
	}
	return "", errors.New("could not work out a name for the docset")
}

// Commit moves a staged docset to libDir/<Name>.docset and returns that folder.
// It refuses to overwrite an existing docset.
func Commit(libDir string, s *Staged) (string, error) {
	final := filepath.Join(libDir, s.Name+".docset")
	if _, err := os.Stat(final); err == nil {
		s.Discard()
		return "", fmt.Errorf("%s is already installed", s.Name)
	}
	if err := renameRetry(s.Dir, final); err != nil {
		s.Discard()
		return "", err
	}
	return final, nil
}

// Replace swaps the staged docset in place of the installed folder final. See swap.
func Replace(final string, s *Staged, beforeSwap func() error) error {
	return swap(final, s.Dir, beforeSwap)
}

// ReadSource returns where the docset in dir came from, if it was installed from a URL.
func ReadSource(dir string) (Source, bool) {
	data, err := os.ReadFile(filepath.Join(dir, sourceFile))
	if err != nil {
		return Source{}, false
	}
	var s Source
	if json.Unmarshal(data, &s) != nil || s.URL == "" {
		return Source{}, false
	}
	return s, true
}
