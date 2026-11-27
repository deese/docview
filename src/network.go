package main

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"docview/internal/netproxy"
	"docview/internal/settings"
)

// applyNetwork makes the catalog and the docset downloads use the proxy the
// settings describe. It fails, changing nothing, if the saved proxy password
// cannot be decrypted.
func (a *App) applyNetwork(p settings.Proxy) error {
	if a.catalog == nil {
		return nil
	}
	password, err := netproxy.Unprotect(p.PasswordEnc)
	if err != nil {
		return fmt.Errorf("the saved proxy password cannot be read (it was saved by another Windows user or is damaged); enter it again: %w", err)
	}
	a.catalog.SetTransport(netproxy.Transport(netproxy.Build(p, password)))
	return nil
}

// SetProxyPassword stores the proxy password, encrypted with Windows DPAPI so
// that the settings file never holds it in clear. The password is never
// returned to the interface.
func (a *App) SetProxyPassword(password string) error {
	enc, err := netproxy.Protect(password)
	if err != nil {
		return fmt.Errorf("encrypt the proxy password: %w", err)
	}
	next := a.Settings()
	next.Network.Proxy.PasswordEnc = enc
	return a.SaveSettings(next)
}

// ClearProxyPassword forgets the stored proxy password.
func (a *App) ClearProxyPassword() error { return a.SetProxyPassword("") }

// ConnectionTest is the outcome of a successful TestConnection.
type ConnectionTest struct {
	Host   string `json:"host"`
	Millis int    `json:"millis"`
}

// TestConnection checks that the catalog can be reached with the current
// network settings, so a wrong proxy shows up here instead of in the middle of
// a download.
func (a *App) TestConnection() (ConnectionTest, error) {
	ctx, cancel := context.WithTimeout(a.context(), 15*time.Second)
	defer cancel()
	took, err := a.catalog.Probe(ctx)
	if err != nil {
		return ConnectionTest{}, err
	}
	host := ""
	if u, parseErr := url.Parse(a.catalog.IndexURL); parseErr == nil {
		host = u.Host
	}
	return ConnectionTest{Host: host, Millis: int(took.Milliseconds())}, nil
}
