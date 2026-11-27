//go:build !windows

package netproxy

// readSystemProxy has nothing to read outside Windows: only the environment applies.
func readSystemProxy() (server, override string, enabled bool) { return "", "", false }
