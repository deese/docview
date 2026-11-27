# Docview

An offline documentation browser for Windows, compatible with [Dash](https://kapeli.com/dash) docsets. It aims to do what [Zeal](https://zealdocs.org) does, with a faster search and a modern interface.

Built with Go and [Wails v3](https://wails.io) (WebView2), with a Svelte frontend. Windows only.

## Status

Early and used by one person. It works for browsing and searching docsets, but there is no uninstall or update for docsets yet, and the executable is not code-signed.

## Features

- Fuzzy search over every installed docset, held in memory (about 15 ms per query over 150,000 symbols in a synthetic benchmark).
- Scope a search to one docset with a prefix, for example `py:split`, `tf:aws_s3_bucket` or `go:Println`.
- Browse a docset by type, like Zeal and Dash: click its icon in the left bar to list its types, then expand one.
- Tabs. Each tab remembers its query, scope, expanded types, selection and scroll position.
- Dark and light themes that follow the system. In dark mode the documentation is darkened by Chromium's own dark mode, which keeps ClearType text and a soft `#121212` background. A status bar button shows a docset in its original colors. Set `DOCVIEW_NATIVE_DARK=0` to fall back to a generic CSS inversion if a docset looks wrong.
- Reads both Dash index formats (`searchIndex` and Core Data) and tarix-packed docsets.
- Installs docsets from the official catalog, the same index and mirrors Zeal uses.

## Usage

| Key | Action |
| --- | --- |
| `Ctrl+K` | Focus the search box |
| `Up` / `Down`, `Enter` | Move through results, open the selected one |
| `Ctrl+Enter` | Open the selected result in a new tab |
| `Ctrl+T` / `Ctrl+W` | New tab / close tab |
| `Esc` | Clear the search |

Click `+` in the left bar to open the docset catalog, filter it and install what you need.

## Where docsets live

Docview uses a single library, `%APPDATA%\docview\docsets`, which it installs into and the only folder it reads or modifies. It does not look at Zeal's folder. To bring over docsets you already have, copy their `.docset` folders (for example from `%LOCALAPPDATA%\Zeal\Zeal\docsets`) into that library, or install them again from the catalog. You can copy any other `.docset` folder in by hand as well.

Tarix-packed docsets (most of the official ones) are converted once into a compressed SQLite file under `%LOCALAPPDATA%\docview`, in the background after launch. That can take from under a minute to a couple of minutes per docset the first time, and is instant afterwards. The cached catalog index lives in the same folder.

## Install

Download `docview-<version>-windows-amd64.exe` (or the `.zip`) from the [releases page](../../releases) and run it. It needs the [WebView2 runtime](https://developer.microsoft.com/microsoft-edge/webview2/), which ships with Windows 11. Check the download against `SHA256SUMS.txt`.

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

The executable is written to `src/build/bin/docview.exe`. After changing a bound Go method, run `make bindings` to regenerate `src/frontend/bindings`. There is no live-reload dev mode yet.

The frontend must be built before `go vet` or `go test` will compile, because `main.go` embeds `frontend/dist`.

### Tests

```
cd src
go test ./...
```

Some tests use a Terraform docset installed in Zeal and skip themselves when it is not there. One test hits the live catalog and only runs with `DOCVIEW_NET=1`.

## Releases

Pushing a tag such as `v0.1.0` runs `.github/workflows/release.yml`. It builds on `windows-latest` and publishes a GitHub release with the `.exe`, a `.zip` and `SHA256SUMS.txt` attached. Tags with a hyphen (`v0.1.0-rc1`) are marked as prereleases.

```
git tag v0.1.0
git push origin v0.1.0
```

## Layout

```
src/
  main.go, app.go, install.go, handler.go   Wails app, bound methods, docs HTTP handler
  internal/docset/                          docset loading, index formats, tarix packing
  internal/search/                          in-memory fuzzy index
  internal/catalog/                         catalog listing and docset installer
  reader/                                   CSS and JS injected into every docs page
  frontend/                                 Svelte UI
  build/                                    Wails icons and Windows manifest
.github/workflows/release.yml               tag-triggered release
```

## Security notes

- Documentation pages run their own JavaScript in the same origin as the interface. That is fine for the official docsets, but treat community docsets as untrusted until the pages are sandboxed.
- The catalog gives no checksums or signatures for docsets. Docview only checks that the archive downloads and unpacks completely.
- The release `.exe` is not signed, so SmartScreen will warn on first run.

## Docsets and licensing

Docview does not include any documentation. The official Dash docsets are the work of their authors and are distributed by Kapeli, and their `LICENSE` restricts use to Dash unless Kapeli gives permission. Zeal reads the same feeds. Check the terms before you redistribute anything from them.

No license has been chosen for Docview itself yet.
