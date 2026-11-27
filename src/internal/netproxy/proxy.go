// Package netproxy decides which proxy docview uses for the catalog and docset
// downloads, and keeps the proxy password encrypted at rest. It does not
// support PAC scripts or WPAD, nor proxies that authenticate with NTLM or
// Kerberos: only a fixed HTTP proxy, optionally with Basic credentials.
package netproxy

import (
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"docview/internal/settings"
)

// Func picks the proxy for a request. A nil URL means connect directly. It is
// what http.Transport.Proxy expects.
type Func = func(*http.Request) (*url.URL, error)

// Build returns the proxy function for the settings, or nil to connect
// directly. password is the clear-text proxy password, used in manual mode.
func Build(p settings.Proxy, password string) Func {
	switch p.Mode {
	case settings.ProxyNone:
		return nil
	case settings.ProxyManual:
		return manual(p, password)
	default:
		return system(http.ProxyFromEnvironment, readSystemProxy)
	}
}

// Transport returns an HTTP transport that uses fn, with the standard
// transport's timeouts and connection handling.
func Transport(fn Func) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = fn
	return t
}

func manual(p settings.Proxy, password string) Func {
	u := &url.URL{Scheme: "http", Host: net.JoinHostPort(strings.Trim(p.Host, "[]"), strconv.Itoa(p.Port))}
	if p.User != "" {
		u.User = url.UserPassword(p.User, password)
	}
	return func(req *http.Request) (*url.URL, error) {
		if isLoopback(req.URL.Hostname()) {
			return nil, nil // sending traffic for this very machine to a proxy never helps
		}
		return u, nil
	}
}

// system follows the usual environment variables first (HTTP_PROXY, HTTPS_PROXY,
// NO_PROXY, as Go does by default) and then the proxy configured in Windows.
// env and read are parameters so tests can fake both: Go reads the environment
// only once per process, so the real one cannot be varied in a test.
func system(env Func, read func() (server, override string, enabled bool)) Func {
	return func(req *http.Request) (*url.URL, error) {
		if u, err := env(req); u != nil || err != nil {
			return u, err
		}
		server, override, enabled := read()
		if !enabled {
			return nil, nil
		}
		if bypassed(req.URL.Hostname(), override) {
			return nil, nil
		}
		httpProxy, httpsProxy := parseServer(server)
		if req.URL.Scheme == "https" {
			return httpsProxy, nil
		}
		return httpProxy, nil
	}
}

// parseServer reads the ProxyServer value of Windows: either "host:port" for
// every protocol, or "http=host:port;https=host:port;socks=...". SOCKS entries
// are ignored.
func parseServer(server string) (httpProxy, httpsProxy *url.URL) {
	server = strings.TrimSpace(server)
	if server == "" {
		return nil, nil
	}
	if !strings.Contains(server, "=") {
		u := proxyURL(server)
		return u, u
	}
	for _, part := range strings.FieldsFunc(server, func(r rune) bool { return r == ';' || r == ' ' }) {
		scheme, addr, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(scheme) {
		case "http":
			httpProxy = proxyURL(addr)
		case "https":
			httpsProxy = proxyURL(addr)
		}
	}
	return httpProxy, httpsProxy
}

// proxyURL turns "host:port" (optionally with a scheme) into a URL, or nil if it is not one.
func proxyURL(addr string) *url.URL {
	addr = strings.TrimSpace(addr)
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	u, err := url.Parse(addr)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	return u
}

// bypassed reports whether a host skips the proxy according to the Windows
// ProxyOverride list: patterns separated by ';' where '*' matches any text and
// "<local>" stands for names without a dot.
func bypassed(host, override string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if isLoopback(host) {
		return true
	}
	for _, pattern := range strings.FieldsFunc(strings.ToLower(override), func(r rune) bool { return r == ';' || r == ',' }) {
		pattern = strings.TrimSpace(pattern)
		switch {
		case pattern == "":
		case pattern == "<local>":
			if !strings.Contains(host, ".") && net.ParseIP(host) == nil {
				return true
			}
		default:
			if ok, _ := path.Match(pattern, host); ok {
				return true
			}
		}
	}
	return false
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
