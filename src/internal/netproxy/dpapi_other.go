//go:build !windows

package netproxy

import "errors"

var errUnsupported = errors.New("encrypting the proxy password needs Windows")

// Protect cannot encrypt outside Windows, and refuses rather than storing it in clear.
func Protect(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	return "", errUnsupported
}

// Unprotect cannot decrypt outside Windows.
func Unprotect(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	return "", errUnsupported
}
