package core

import (
	"fmt"

	"docview/internal/netproxy"
	"docview/internal/settings"
)

// ApplyProxy makes the catalog and the docset downloads use the proxy p
// describes. It fails, changing nothing, if the saved proxy password cannot be
// decrypted.
func (l *Library) ApplyProxy(p settings.Proxy) error {
	if l.catalog == nil {
		return nil
	}
	password, err := netproxy.Unprotect(p.PasswordEnc)
	if err != nil {
		return fmt.Errorf("the saved proxy password cannot be read (it was saved by another Windows user or is damaged); enter it again: %w", err)
	}
	l.catalog.SetTransport(netproxy.Transport(netproxy.Build(p, password)))
	return nil
}
