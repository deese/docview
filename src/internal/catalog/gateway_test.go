package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// gatewayServer mimics a web gateway that scans the archive for a few polls
// before it releases the file.
func gatewayServer(t *testing.T, archive []byte, pollsUntilReady int32) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var polls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/d/Fake/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mwg-internal/tok/progress?id=abc,", http.StatusFound)
	})
	mux.HandleFunc("/mwg-internal/tok/progress", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Has("dl"):
			if polls.Load() < pollsUntilReady {
				http.Error(w, "not ready", http.StatusConflict)
				return
			}
			w.Header().Set("Content-Type", "application/x-tar")
			_, _ = w.Write(archive)
		case q.Has("a"):
			ready := 0
			if polls.Add(1) >= pollsUntilReady {
				ready = 1
			}
			fmt.Fprintf(w, "1 MB;1 MB;100;%d;%d", ready, polls.Load())
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<!DOCTYPE html><html>Download in progress</html>"))
		}
	})
	srv := httptest.NewTLSServer(mux) // Fetch only accepts https
	t.Cleanup(srv.Close)
	return srv, &polls
}

func fastGateway(t *testing.T) {
	t.Helper()
	oldEvery, oldMax := gatewayPollEvery, gatewayMaxWait
	t.Cleanup(func() { gatewayPollEvery, gatewayMaxWait = oldEvery, oldMax })
	gatewayPollEvery = time.Millisecond
}

func TestInstallWaitsForWebGatewayScan(t *testing.T) {
	fastGateway(t)
	srv, polls := gatewayServer(t, goodArchive(t), 3)
	c := newClient(t, srv)
	c.HTTP = srv.Client() // trusts the test certificate
	lib := t.TempDir()

	var reports []int
	ctx := WithScanStatus(context.Background(), func(seconds int) { reports = append(reports, seconds) })

	e := Entry{Name: "Fake", Title: "Fake Docs", Versions: []string{"1.0"}}
	if err := c.Install(ctx, e, lib, nil); err != nil {
		t.Fatalf("Install: %v", err)
	}
	// One report per poll that found the file still being scanned, then a 0.
	if len(reports) != 3 || reports[0] < 1 || reports[len(reports)-1] != 0 {
		t.Fatalf("scan reports = %v, want two positive values then 0", reports)
	}
	if polls.Load() < 3 {
		t.Fatalf("polls = %d, want at least 3", polls.Load())
	}
	if _, err := os.Stat(filepath.Join(lib, "Fake.docset", "Contents", "Info.plist")); err != nil {
		t.Fatal(err)
	}
}

func TestGatewayGivesUpWaiting(t *testing.T) {
	fastGateway(t)
	gatewayMaxWait = 20 * time.Millisecond
	srv, _ := gatewayServer(t, goodArchive(t), 1<<30)
	c := newClient(t, srv)
	c.HTTP = srv.Client() // trusts the test certificate

	e := Entry{Name: "Fake", Title: "Fake Docs", Versions: []string{"1.0"}}
	err := c.Install(context.Background(), e, t.TempDir(), nil)
	if err == nil || !strings.Contains(err.Error(), "still scanning") {
		t.Fatalf("err = %v, want a gave-up-waiting error", err)
	}
}

func TestInstallExplainsAnHTMLResponse(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/d/Fake/latest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!DOCTYPE html>blocked"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := newClient(t, srv)

	e := Entry{Name: "Fake", Title: "Fake Docs", Versions: []string{"1.0"}}
	err := c.Install(context.Background(), e, t.TempDir(), nil)
	if err == nil || !strings.Contains(err.Error(), "web page") {
		t.Fatalf("err = %v, want a web-page error", err)
	}
}

func TestFetchWaitsForWebGatewayScan(t *testing.T) {
	fastGateway(t)
	srv, _ := gatewayServer(t, goodArchive(t), 2)
	c := newClient(t, srv)
	c.HTTP = srv.Client() // trusts the test certificate

	st, err := c.Fetch(context.Background(), srv.URL+"/d/Fake/latest", t.TempDir(), nil)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	st.Discard()
}
