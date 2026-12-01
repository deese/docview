package catalog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Some corporate web gateways (McAfee Web Gateway, now Skyhigh) hold back an
// archive until they have scanned it, and answer in the meantime with an HTML
// "download in progress" page at <host>/mwg-internal/<token>/progress?id=<id>.
// A browser polls that address with "&a=1" and fetches the file with "&dl" once
// the poll says it is ready. resolveGateway does the same, so an install does
// not fail with "gzip: invalid header" while the gateway is still scanning.
var (
	gatewayPollEvery = 2 * time.Second
	gatewayMaxWait   = 20 * time.Minute
)

// maxGatewayPoll bounds a poll answer. It is a short "a;b;c;d;e" line.
const maxGatewayPoll = 512

type scanStatusKey struct{}

// WithScanStatus returns a context whose downloads call fn while a web gateway
// scans the file: with the seconds waited on every poll, and with 0 once the
// file is released. The wait can last minutes, so this is how a caller tells the
// user why nothing is moving.
func WithScanStatus(ctx context.Context, fn func(seconds int)) context.Context {
	return context.WithValue(ctx, scanStatusKey{}, fn)
}

func reportScan(ctx context.Context, seconds int) {
	if fn, ok := ctx.Value(scanStatusKey{}).(func(int)); ok {
		fn(seconds)
	}
}

// gatewayID returns the raw "id" of resp when it is a gateway progress page.
func gatewayID(resp *http.Response) (string, bool) {
	if resp.Request == nil || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		return "", false
	}
	u := resp.Request.URL
	if !strings.Contains(u.Path, "/mwg-internal/") || !strings.HasSuffix(u.Path, "/progress") {
		return "", false
	}
	for _, kv := range strings.Split(u.RawQuery, "&") {
		if id, ok := strings.CutPrefix(kv, "id="); ok && id != "" {
			return id, true
		}
	}
	return "", false
}

// resolveGateway returns resp unchanged unless it is a gateway progress page. In
// that case it waits for the scan to finish and returns the response carrying the
// real file. resp.Body is closed whenever a different response is returned.
func resolveGateway(ctx context.Context, client *http.Client, resp *http.Response) (*http.Response, error) {
	id, ok := gatewayID(resp)
	if !ok {
		return resp, nil
	}
	_ = resp.Body.Close()
	base := *resp.Request.URL
	started := time.Now()
	for {
		ready, err := gatewayReady(ctx, client, base, id)
		if err != nil {
			return nil, err
		}
		if ready {
			reportScan(ctx, 0)
			break
		}
		if time.Since(started) > gatewayMaxWait {
			return nil, errors.New("the web gateway is still scanning the download: gave up waiting")
		}
		reportScan(ctx, max(1, int(time.Since(started).Seconds())))
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(gatewayPollEvery):
		}
	}
	base.RawQuery = "id=" + id + "&dl"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return nil, err
	}
	final, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if final.StatusCode != http.StatusOK {
		_ = final.Body.Close()
		return nil, fmt.Errorf("%s answered %s", base.Host, final.Status)
	}
	return final, nil
}

// gatewayReady polls the progress address once. The answer is
// "<downloaded>;<total>;<percent>;<ready 0|1>;<scan seconds>".
func gatewayReady(ctx context.Context, client *http.Client, base url.URL, id string) (bool, error) {
	base.RawQuery = "id=" + id + "&a=1&" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("%s answered %s", base.Host, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxGatewayPoll+1))
	if err != nil {
		return false, err
	}
	fields := strings.Split(strings.TrimSpace(string(raw)), ";")
	if len(raw) > maxGatewayPoll || len(fields) < 4 {
		return false, errors.New("unexpected answer from the web gateway while waiting for the download")
	}
	return strings.TrimSpace(fields[3]) == "1", nil
}

// errWebPage is returned when a download is an HTML page and not an archive.
func errWebPage(name string) error {
	return fmt.Errorf("download %s: the server returned a web page instead of the docset (a proxy or web filter may be intercepting the download)", name)
}
