//go:build windows

package netproxy

import "golang.org/x/sys/windows/registry"

// readSystemProxy reads the proxy of the current user from Internet Settings,
// the same place Edge and Windows itself use. enabled is false when no static
// proxy is turned on; a PAC script (AutoConfigURL) is not supported.
func readSystemProxy() (server, override string, enabled bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return "", "", false
	}
	defer key.Close()
	if on, _, err := key.GetIntegerValue("ProxyEnable"); err != nil || on == 0 {
		return "", "", false
	}
	server, _, _ = key.GetStringValue("ProxyServer")
	override, _, _ = key.GetStringValue("ProxyOverride")
	return server, override, server != ""
}
