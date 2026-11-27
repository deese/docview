package main

import (
	"fmt"
	"net/url"

	"github.com/wailsapp/wails/v3/pkg/application"

	"docview/internal/settings"
)

func openInDesktopBrowser(target string) error {
	return application.Get().Browser.OpenURL(target)
}

// openInDocviewWindow shows a page in a window of its own, with no address bar
// or tabs: a quick look at a link without leaving docview.
func openInDocviewWindow(target string) error {
	title := "Docview"
	if u, err := url.Parse(target); err == nil && u.Host != "" {
		title = u.Host
	}
	application.Get().Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            title,
		URL:              target,
		Width:            1100,
		Height:           800,
		MinWidth:         480,
		MinHeight:        320,
		BackgroundColour: application.NewRGB(20, 23, 27),
	})
	return nil
}

// OpenExternal opens a link to another site the way the user chose in the
// settings. Documentation pages can call this binding directly, so it only
// accepts http(s) URLs: Wails itself refuses just a few schemes, and anything
// else would reach the Windows shell. When the choice is to ask, it tells the
// interface to show the question instead of opening anything.
func (a *App) OpenExternal(rawURL string) error {
	target, err := externalURL(rawURL)
	if err != nil {
		return err
	}
	mode := a.Settings().Links.Mode
	if mode == settings.LinkAsk {
		a.emit("external:ask", target)
		return nil
	}
	return a.openExternalWith(target, mode)
}

// OpenExternalAs opens a link with the handler the user picked in the question
// ("browser" or "docview"). With remember set, that choice becomes the setting.
func (a *App) OpenExternalAs(rawURL, handler string, remember bool) error {
	target, err := externalURL(rawURL)
	if err != nil {
		return err
	}
	if handler != settings.LinkBrowser && handler != settings.LinkDocview {
		return fmt.Errorf("unknown way to open a link: %q", handler)
	}
	if err := a.openExternalWith(target, handler); err != nil {
		return err
	}
	if remember {
		next := a.Settings()
		next.Links.Mode = handler
		return a.SaveSettings(next)
	}
	return nil
}

func (a *App) openExternalWith(target, handler string) error {
	if handler == settings.LinkDocview {
		return a.openInWindow(target)
	}
	return a.openInBrowser(target)
}
