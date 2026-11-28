package main

import (
	"errors"
	"net/url"
	"os/exec"
	"runtime"
)

// openBrowser opens an http(s) address in the system browser. Other schemes
// are refused, as in the desktop app.
// TODO: the scheme check duplicates externalURL in the desktop app (app.go).
func openBrowser(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("only http and https links can be opened")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u.String())
	case "darwin":
		cmd = exec.Command("open", u.String())
	default:
		cmd = exec.Command("xdg-open", u.String())
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // reap the helper
	return nil
}
