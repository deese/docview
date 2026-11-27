package netproxy

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"docview/internal/settings"
)

func request(t *testing.T, rawURL string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func noEnv(*http.Request) (*url.URL, error) { return nil, nil }

func TestNoneConnectsDirectly(t *testing.T) {
	if fn := Build(settings.Proxy{Mode: settings.ProxyNone, Host: "proxy", Port: 8080}, ""); fn != nil {
		t.Fatal("no proxy means no proxy function, whatever the manual fields hold")
	}
}

func TestManualProxy(t *testing.T) {
	fn := Build(settings.Proxy{Mode: settings.ProxyManual, Host: "proxy.corp.example", Port: 3128, User: "alice"}, "s3cret")
	u, err := fn(request(t, "https://go.zealdocs.org/d/x"))
	if err != nil || u == nil {
		t.Fatalf("expected the proxy, got %v, %v", u, err)
	}
	if u.Host != "proxy.corp.example:3128" || u.Scheme != "http" {
		t.Errorf("proxy URL = %s", u)
	}
	if pw, _ := u.User.Password(); u.User.Username() != "alice" || pw != "s3cret" {
		t.Errorf("credentials not carried: %v", u.User)
	}

	for _, local := range []string{"http://localhost/x", "http://127.0.0.1:9/x", "http://[::1]/x"} {
		if u, _ := fn(request(t, local)); u != nil {
			t.Errorf("%s is this machine and must not go through the proxy", local)
		}
	}

	noAuth := Build(settings.Proxy{Mode: settings.ProxyManual, Host: "[::1]", Port: 8080}, "")
	if u, _ := noAuth(request(t, "http://example.com/")); u == nil || u.Host != "[::1]:8080" || u.User != nil {
		t.Errorf("an IPv6 proxy without credentials: %v", u)
	}
}

func TestSystemProxyFromWindowsSettings(t *testing.T) {
	read := func(server, override string) func() (string, string, bool) {
		return func() (string, string, bool) { return server, override, true }
	}
	fn := system(noEnv, read("proxy.corp:8080", "<local>;*.corp.example;10.*;vpn.example.com"))
	cases := []struct {
		url   string
		proxy bool
	}{
		{"https://go.zealdocs.org/d", true},
		{"http://example.org/", true},
		{"http://intranet/page", false},       // <local>: a name without a dot
		{"https://git.corp.example/x", false}, // *.corp.example
		{"http://10.1.2.3/", false},           // 10.*
		{"https://vpn.example.com/", false},   // exact
		{"https://other.example.com/", true},  // similar but not listed
		{"http://127.0.0.1:8080/", false},     // loopback is always direct
		{"https://corp.example.org/", true},   // the wildcard only covers *.corp.example
	}
	for _, c := range cases {
		u, err := fn(request(t, c.url))
		if err != nil || (u != nil) != c.proxy {
			t.Errorf("%s: proxy=%v, want %v (%v)", c.url, u, c.proxy, err)
		}
	}

	off := system(noEnv, func() (string, string, bool) { return "proxy:8080", "", false })
	if u, _ := off(request(t, "https://example.com/")); u != nil {
		t.Error("a disabled Windows proxy must not be used")
	}

	perProtocol := system(noEnv, read("http=plain:1;https=secure:2;socks=s:3", ""))
	if u, _ := perProtocol(request(t, "http://example.com/")); u == nil || u.Host != "plain:1" {
		t.Errorf("http uses its own entry: %v", u)
	}
	if u, _ := perProtocol(request(t, "https://example.com/")); u == nil || u.Host != "secure:2" {
		t.Errorf("https uses its own entry: %v", u)
	}
}

func TestEnvironmentWinsOverWindows(t *testing.T) {
	fromEnv := func(*http.Request) (*url.URL, error) { return url.Parse("http://env-proxy:3128") }
	fn := system(fromEnv, func() (string, string, bool) { return "windows-proxy:8080", "", true })
	if u, _ := fn(request(t, "https://example.com/")); u == nil || u.Host != "env-proxy:3128" {
		t.Errorf("HTTP_PROXY style settings come first, as in Go: %v", u)
	}
}

func TestParseServer(t *testing.T) {
	hostOf := func(u *url.URL) string {
		if u == nil {
			return "<nil>"
		}
		return u.Host
	}
	cases := []struct{ in, http, https string }{
		{"proxy:8080", "proxy:8080", "proxy:8080"},
		{" proxy:8080 ", "proxy:8080", "proxy:8080"},
		{"http://proxy:8080", "proxy:8080", "proxy:8080"},
		{"http=a:1;https=b:2", "a:1", "b:2"},
		{"http=a:1;socks=c:3", "a:1", "<nil>"},
		{"socks=c:3", "<nil>", "<nil>"},
		{"", "<nil>", "<nil>"},
		{"ftp://nope", "<nil>", "<nil>"},
	}
	for _, c := range cases {
		h, s := parseServer(c.in)
		if hostOf(h) != c.http || hostOf(s) != c.https {
			t.Errorf("parseServer(%q) = %s, %s; want %s, %s", c.in, hostOf(h), hostOf(s), c.http, c.https)
		}
	}
}

// TestTransportReallyGoesThroughTheProxy sends a request to a name that does not
// exist: it can only succeed if the proxy received it, with its credentials.
func TestTransportReallyGoesThroughTheProxy(t *testing.T) {
	var gotURL, gotAuth string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL, gotAuth = r.URL.String(), r.Header.Get("Proxy-Authorization")
		_, _ = io.WriteString(w, "via proxy")
	}))
	defer proxy.Close()
	host := strings.TrimPrefix(proxy.URL, "http://")
	hostname, port, _ := strings.Cut(host, ":")
	portNumber := 0
	for _, c := range port {
		portNumber = portNumber*10 + int(c-'0')
	}

	// The proxy listens on loopback; only the target must be non-loopback.
	fn := Build(settings.Proxy{Mode: settings.ProxyManual, Host: hostname, Port: portNumber, User: "alice"}, "s3cret")
	client := &http.Client{Transport: Transport(fn)}
	resp, err := client.Get("http://docs.example.invalid/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if string(body) != "via proxy" || gotURL != "http://docs.example.invalid/catalog.json" {
		t.Fatalf("the request did not reach the proxy as expected: body %q, url %q", body, gotURL)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret"))
	if gotAuth != want {
		t.Fatalf("Proxy-Authorization = %q, want %q", gotAuth, want)
	}

	direct := &http.Client{Transport: Transport(Build(settings.Proxy{Mode: settings.ProxyNone}, ""))}
	if _, err := direct.Get("http://docs.example.invalid/catalog.json"); err == nil {
		t.Fatal("without a proxy the made-up host cannot be reached, so the test above proves the proxy was used")
	}
}
