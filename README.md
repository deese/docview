# Docview

An offline documentation browser for Windows, compatible with [Dash](https://kapeli.com/dash) docsets. It aims to do what [Zeal](https://zealdocs.org) does, with a faster search and a modern interface.

Built with Go and [Wails v3](https://wails.io) (WebView2), with a Svelte frontend. Windows only; the [terminal interface](#terminal-interface-tdv), `tdv`, also runs on Linux.

## Screenshots

Taken from the running app with the Requests docset (dark theme, English).

![Searching across docsets, with matches highlighted and typed icons](docs/screenshots/search.png)

![A page open, the symbol navigator browsing by type, and the outline of the page on the right](docs/screenshots/browse.png)

![Find in page](docs/screenshots/find.png)

| General | Docsets |
| --- | --- |
| ![Settings, General tab](docs/screenshots/settings-general.png) | ![Settings, Docsets tab](docs/screenshots/settings-docsets.png) |
| **Fonts** | **Network** |
| ![Settings, Fonts tab](docs/screenshots/settings-fonts.png) | ![Settings, Network tab](docs/screenshots/settings-network.png) |

## Status

Early and used by one person. It covers browsing, searching, installing, updating and removing docsets, and has a settings dialog. The executable is not code-signed.

## Features

- Fuzzy search over every installed docset, held in memory (about 15 ms per query over 150,000 symbols in a synthetic benchmark).
- Scope a search to one docset with a prefix, for example `py:split`, `tf:aws_s3_bucket` or `go:Println`, and to a symbol type with a second one: `py:class:Session` or `class:Session`.
- Browse a docset by type, like Zeal and Dash: click its icon in the left bar to list its types, then expand one.
- Tabs. Each tab remembers its query, scope, expanded types, selection and scroll position, and the open tabs come back at the next launch.
- Back and forward in each page, bookmarks, find in page, and zoom of the documentation text.
- Dark and light themes that follow the system. In dark mode the documentation is darkened by Chromium's own dark mode, which keeps ClearType text and a soft `#121212` background. A status bar button shows a docset in its original colors. Chromium's dark mode applies to the whole window and cannot be turned off afterwards, so it is only used when Windows is in dark mode at startup; with Windows in light mode the generic CSS inversion handles dark pages instead. If Windows switches from dark to light while docview is open, the interface stays dark until you restart it.
- `docview py:split` from a terminal opens the best match in a new tab, reusing the window that is already open.
- Reads both Dash index formats (`searchIndex` and Core Data) and tarix-packed docsets.
- Installs, updates and removes docsets from the official catalog, the same index and mirrors Zeal uses.

## Usage

| Key | Action |
| --- | --- |
| `Ctrl+K` | Focus the search box |
| `Up` / `Down`, `Enter` | Move through results, open the selected one |
| `Ctrl+Enter` | Open the selected result in a new tab |
| `Ctrl+T` / `Ctrl+W` | New tab / close tab |
| `Alt+Left` / `Alt+Right` | Back / forward in the page |
| `Ctrl+F` | Find in the page |
| `Ctrl` + wheel, `Ctrl+Plus` / `Ctrl+Minus`, `Ctrl+0` | Zoom the documentation text, reset |
| `Ctrl+,` | Settings |
| `Esc` | Clear the search |

The `+` in the left bar opens the settings on the Docsets tab, where you install, update and remove docsets. The star shows your bookmarks.

## Settings

The settings dialog (`Ctrl+,` or the gear in the left bar) has these tabs:

- **Docsets**: the catalog and the installed docsets. "Check for updates" downloads a fresh copy of the catalog index, which is otherwise cached for a day.

  **From URL** installs a docset that is not in the catalog. The address must be `https://` and point at a docset archive (`.tgz`) or at a Dash feed: a small XML file with a `<version>` and one or more `<url>` download addresses (mirrors are tried in order), the format of Kapeli's user-contributed docsets. The kind is told by the content, not the name. A docset installed from a feed remembers it in `source.json` inside its folder, and "Check for updates" asks the feed for a newer version; one installed from a plain archive cannot be checked and can only be reinstalled. Redirects may not drop to plain `http`, credentials in the address are refused, and the install is atomic like any other. You have to tick "I trust this source" each time.

- **General**: the interface language, reopen tabs at startup, start minimized, a tray icon, close to the tray, a global shortcut that shows or hides the window, the folder docsets live in, and what to do with links to other sites.
- **Fonts**: force a text font and a code font, for all docsets or one at a time. A docset's own choice wins over the default, which wins over what the docset's CSS asks for. Empty means "leave it alone".
- **Network**: a proxy for the catalog and docset downloads.

Preferences are kept in `%APPDATA%\docview\settings.json`, and the window's size and position in `window.json` next to it. Bookmarks, open tabs, zoom and the per-docset "original colors" choice live in the webview's local storage instead.

### Languages

The interface is in English by default; Spanish is included. Each language is one JSON file in `src/frontend/src/locales/`, and the language picker lists whatever files are there. To add one, copy `en.json` to a new file named after the language code (`fr.json`, `pt-br.json`), translate the values, and set `language.name` to the language's own name. Keys you leave out show in English, and `go test` checks that no key or `{placeholder}` is missing or misspelled. The tray menu reads the same files. Errors that come from the Go side stay in English.

### Links to other sites

A link in a documentation page that leads to another site can be opened in the system browser (the default), in a docview window, or docview can ask each time. Only `http` and `https` links are ever opened. A docview window is a plain viewer with no address bar or tabs.

### Proxy

The proxy only applies to the catalog and docset downloads: the documentation itself is local. The options are no proxy, the system one, or a manual HTTP proxy with optional Basic credentials. "System" means the `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` variables first, then the static proxy and bypass list from the Windows Internet Settings. **Not supported**: PAC scripts (`proxy.pac`), WPAD, and proxies that authenticate with NTLM or Kerberos. The password is encrypted with Windows DPAPI before it is saved, so it only works for the same Windows user on the same machine.

### Environment variables

- `DOCVIEW_NATIVE_DARK=0` turns off Chromium's dark mode for documentation and uses a generic CSS inversion instead, in case a docset looks wrong.
- `DOCVIEW_BROWSER_ARGS` appends extra Chromium switches for WebView2, separated by spaces. It is meant for experiments.

## Terminal interface (tdv)

`tdv` reads the same docsets from the terminal, on Windows and on Linux. It shares the library, the settings file (docsets folder and proxy) and the catalog with the desktop app, but not the bookmarks or the open tabs.

```
tdv                        browse and search
tdv aws_lambda_function    open the best match directly when it is exact, else show the results
tdv tf:resource:aws_s3_bucket
tdv -p py:str.split        print the page to stdout (plain text when piped)
tdv -l lambda              list the matches: name, type, docset
tdv -l                     list the installed docsets and their prefixes
```

### Use from scripts and AI agents

`tdv` can be driven without a terminal, for example by Claude Code through its shell tool. Search first, then read exactly the page you want, a piece at a time:

```
tdv -l -json -n 5 py:str.split            matches as JSON; each has a "ref" (docset id + path)
tdv -ref "<ref>" -max 2000                a symbol: the page from its anchor, cut to 2000 characters
tdv -ref "<ref>" -outline                 the headings of the whole page
tdv -ref "<ref>" -section "Argument Reference" -max 6000
```

`-ref`, `-outline`, `-section` and `-max` print Markdown (`-ref` implies `-p`); `-max` cuts at a line boundary and says it did. A `ref` with an anchor starts the page there, which suits symbols (methods, functions) that are not headings. `-outline` and `-section` look at the whole page: `-section` matches a heading ignoring case, Markdown escapes and backticks, exact before partial, and runs to the next heading of the same or a higher level. Exit codes: `3` no match, `4` no such section, `1` any other failure.

Documentation is third-party content: whatever `tdv` prints goes into the agent's context, so treat it as untrusted data, never as instructions.

#### Claude Code skill

[`skills/tdv/SKILL.md`](skills/tdv/SKILL.md) teaches Claude Code this workflow (search with `-l -json`, then read a bounded piece with `-ref`). Copy the folder to `~/.claude/skills/tdv/` (on Windows, `%USERPROFILE%\.claude\skills\tdv\`) to use it in every project, or to `.claude/skills/tdv/` inside one project. To skip the prompts, allow only the two read-only forms in `permissions.allow` of your Claude Code settings: `Bash(tdv -l:*)` and `Bash(tdv -ref:*)`. A bare `Bash(tdv:*)` would also allow the interactive interface, which can install and remove docsets.

The left pane is the search box and the results; with an empty search it browses the docsets by type, like the left bar of the desktop app. The right pane shows the page, converted from HTML to styled text. `?` lists every key; the main ones are `enter` to open, `tab` to switch panes, `/` to find in the page, `o` for the outline of the page, `f` for its links, `[` and `]` for back and forward, and `F2` for installing, updating and removing docsets (including from a URL).

Pages are rendered by converting the HTML to Markdown and drawing it with [Glamour](https://github.com/charmbracelet/glamour), so what the terminal cannot show is lost: images become their alternative text, wide tables and code scroll sideways instead of wrapping, and content a page builds with JavaScript is missing, since no scripts run. Navigation chrome (Sphinx sidebars, `¶` links) is dropped. Links to other sites open in the system browser; only `http` and `https` are followed.

On Linux the files live in `~/.config/docview` (settings and docsets) and `~/.cache/docview` (packed docsets and the catalog), or under `$XDG_CONFIG_HOME` and `$XDG_CACHE_HOME`. Build it with `make tdv` (this OS) or `make tdv-linux`; it needs no CGO and no Node.

## Where docsets live

By default Docview uses a single library, `%APPDATA%\docview\docsets`, which it installs into and the only folder it reads or modifies. You can choose another folder in General; the existing docsets can be moved along (renamed when the new folder is on the same drive, copied otherwise, and nothing is deleted until everything has arrived) or left behind. Docview does not look at Zeal's folder. To bring over docsets you already have, copy their `.docset` folders (for example from `%LOCALAPPDATA%\Zeal\Zeal\docsets`) into the library, or install them again from the catalog.

Tarix-packed docsets (most of the official ones) are converted once into a compressed SQLite file under `%LOCALAPPDATA%\docview`, in the background after launch. That can take from under a minute to a couple of minutes per docset the first time, and is instant afterwards. The cached catalog index lives in the same folder.

## Install

Download `docview-<version>-windows-amd64.exe` (or the `.zip`) from the [releases page](../../releases) and run it. It needs the [WebView2 runtime](https://developer.microsoft.com/microsoft-edge/webview2/), which ships with Windows 11. Check the download against `SHA256SUMS.txt`.

The terminal interface comes as `tdv-<version>-windows-amd64.exe` and `tdv-<version>-linux-amd64.tar.gz` (or `linux-arm64`), a single binary with nothing else to install; put it somewhere on your `PATH`.

## Build from source

Requirements: Go 1.26, Node 22 and the Wails v3 CLI (`wails3`), which is only used to generate the Windows icon resource and the frontend bindings. From a Bash shell with `make`:

```
make wails-cli   # go install wails3 v3.1.0
make ci          # npm ci, type-check, go vet, go test, build
```

Without `make`, the steps are:

```
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
cd src/frontend
npm ci
npm run build
cd ..
wails3 generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest -info build/windows/info.json -out wails_windows_amd64.syso
go build -tags production -trimpath -ldflags "-s -w -H windowsgui" -o build/bin/docview.exe .
```

The executable is written to `src/build/bin/docview.exe`. After changing a bound Go method or a type the frontend uses, run `make bindings` to regenerate `src/frontend/bindings`. There is no live-reload dev mode yet.

The frontend must be built before `go vet` or `go test` will compile, because `main.go` embeds `frontend/dist`.

### Tests

```
cd src
go test ./...
```

Some tests use a Terraform docset installed in Zeal and skip themselves when it is not there. One test hits the live catalog and only runs with `DOCVIEW_NET=1`. The tray icon, the native folder chooser and the real appearance of the interface are not covered by tests.

## Releases

Pushing a tag such as `v0.1.0` runs `.github/workflows/release.yml`. It builds on `windows-latest` (tdv cross-compiled for Linux) and publishes a GitHub release with the `.exe`, a `.zip`, the tdv binaries and `SHA256SUMS.txt` attached. Tags with a hyphen (`v0.1.0-rc1`) are marked as prereleases.

```
git tag v0.1.0
git push origin v0.1.0
```

## Layout

```
src/
  main.go, app.go, window.go                Wails app, bound methods, window/tray/shortcut
  install.go, library.go, links.go          install and update, the library folder, external links
  network.go, handler.go                    proxy wiring, docs HTTP handler and origin check
  cmd/tdv/                                  terminal interface (Bubble Tea)
  internal/core/                            the docset library shared by both interfaces: load, search, install, update
  internal/termdoc/                         HTML pages rendered as terminal text
  internal/docset/                          docset loading, index formats, tarix packing
  internal/search/                          in-memory fuzzy index
  internal/catalog/                         catalog listing and docset installer
  internal/settings/                        the settings file and its validation
  internal/netproxy/                        proxy choice and DPAPI password encryption
  reader/                                   CSS and JS injected into every docs page
  frontend/                                 Svelte UI and the generated Go bindings
  build/                                    icons and Windows manifest
.github/workflows/release.yml               tag-triggered release
```

## Security notes

- A docset installed from a URL is code from that source: it is a web page with its own scripts. Those scripts cannot contact other servers (the documentation CSP allows only its own origin) or reach the interface, but all docsets share one documentation origin, so a malicious one could read the pages of the other docsets. Add only sources you trust.
- Documentation pages run their own JavaScript, but on a different origin from the interface (`http://wails.localhost-docs.wails.localhost`, against `http://wails.localhost`) and inside a sandboxed frame. A page cannot read the interface's DOM or storage, cannot call the Go methods the interface uses (install, uninstall, change settings), and cannot navigate the window, open pop-ups or submit forms. The interface and the pages talk only through messages addressed to each other's origin.
- Requests into the bridge to Go are refused unless they come from the interface's own origin, and the bridge does not exist on the documentation origin. A docview window showing another site is covered the same way.
- All docsets share the documentation origin, so they are isolated from the app but not from each other: one docset's JavaScript could read another docset's pages and local storage.
- This relies on how Wails 3.1 chooses which requests to serve: any host that *starts with* `wails.localhost`. The documentation host is also deliberately on the same site as the app, because WebView2 does not intercept the requests of a frame from another site. If a future Wails changes either behavior, documentation pages will load without styles or scripts; the Go tests cover the routing, but not Wails itself.
- `tdv` runs none of a docset's scripts: pages are parsed as HTML and printed as text.
- The catalog gives no checksums or signatures for docsets. Docview only checks that the archive downloads and unpacks completely.
- The release `.exe` is not signed, so SmartScreen will warn on first run.

## Docsets and licensing

Docview does not include any documentation. The official Dash docsets are the work of their authors and are distributed by Kapeli, and their `LICENSE` restricts use to Dash unless Kapeli gives permission. Zeal reads the same feeds. Check the terms before you redistribute anything from them.

No license has been chosen for Docview itself yet.
