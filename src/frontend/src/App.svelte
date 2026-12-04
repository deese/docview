<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { CloseWindow, Docsets, Entries, NativeDark, Open, OpenExternal, Search, StartupQuery, Types } from '../bindings/docview/app'
  import { Clipboard, Window } from '@wailsio/runtime'
  import type { DocsetInfo, TypeInfo } from '../bindings/docview/models'
  import type { Result } from '../bindings/docview/internal/search/models'
  import { onEvent } from './events'
  import { typeColors } from './typeColors'
  import LinkPrompt from './LinkPrompt.svelte'
  import SettingsDialog from './SettingsDialog.svelte'
  import { loadJSON, saveJSON } from './storage'
  import { listenTransfers, percent, transfers } from './transfers.svelte'
  import { loadSettings, prefs, type SettingsTab } from './settings.svelte'
  import { resolveFonts } from './fonts'
  import { PanelSize } from './panelSize.svelte'
  import { formatNumber, setLanguage, tr, trn } from './i18n.svelte'

  type Bookmark = { docset: string; path: string; title: string }
  type SavedSession = { tabs: Bookmark[]; active: number }
  type Nav ={ query: string; scope: string | null; selected: number; scroll: number; open: Record<string, boolean> }
  type Tab = { id: number; title: string; docset: string; url: string; path: string; nav?: Nav }
  type Heading = { text: string; level: number; index: number }

  let docsets = $state<DocsetInfo[]>([])
  let query = $state('')
  let scope = $state<string | null>(null)
  let results = $state<Result[]>([])
  let selected = $state(0)
  let searchMs = $state(0)
  let tabs = $state<Tab[]>([])
  let activeId = $state(0)
  // The headings of each tab's page, reported by the page itself (it cannot be read from here).
  let outlines = $state.raw<Record<number, Heading[]>>({})
  // Docsets being packed in the background: id -> files processed so far.
  let progress = $state<Record<string, number>>({})
  // Docset the user is waiting on (clicked before it was ready), if any.
  let waitingFor = $state<string | null>(null)
  let error = $state('')
  // A link to another site waiting for the user to say how to open it (the "ask every time" setting).
  let pendingLink = $state<string | null>(null)
  let settingsTab = $state<SettingsTab | null>(null) // which tab of the settings dialog is open, if any
  let bookmarks = $state<Bookmark[]>(loadJSON('docview.bookmarks', []))
  // The context menu of a symbol (navigator or search), with the window position it was asked at.
  let menu = $state<{ x: number; y: number; result: Result } | null>(null)
  // Docsets whose pages are shown with their own colors even in dark mode.
  let originalColors = $state<Record<string, boolean>>(loadJSON('docview.original-colors', {}))
  let darkMode = $state(false)
  let nativeDark = $state(false)
  let sessionReady = $state(false)
  let findOpen = $state(false)
  let findText = $state('')
  let findCount = $state(0)
  let findInput = $state<HTMLInputElement>()

  let nextTabId = 1
  let searchSeq = 0
  let searchInput: HTMLInputElement
  const frames = new Map<number, HTMLIFrameElement>()

  const activeTab = $derived(tabs.find((t) => t.id === activeId))
  const outline = $derived(outlines[activeId] ?? [])

  // --- widths of the two side panels, adjustable by dragging their edges ------------

  const RAIL_WIDTH = 56
  const MIN_PAGE_WIDTH = 240
  // Each panel is also capped to a share of the window, so a small window cannot be
  // taken over by the panels. The grid columns below use the same shares.
  const NAV_SHARE = 0.35
  const OUTLINE_SHARE = 0.3
  let appEl = $state<HTMLElement>()

  const navPanel: PanelSize = new PanelSize({
    key: 'docview.navigator-width', min: 220, max: 560, fallback: 320, step: 16, growKey: 'ArrowRight',
    container: () => appEl,
    widthAt: (x, bounds) => x - bounds.left - RAIL_WIDTH,
    room: (el): number => Math.min(el.clientWidth * NAV_SHARE, el.clientWidth - RAIL_WIDTH - outlinePanel.width - MIN_PAGE_WIDTH),
  })
  const outlinePanel: PanelSize = new PanelSize({
    key: 'docview.outline-width', min: 140, max: 520, fallback: 200, step: 16, growKey: 'ArrowLeft',
    container: () => appEl,
    widthAt: (x, bounds) => bounds.right - x,
    room: (el): number => Math.min(el.clientWidth * OUTLINE_SHARE, el.clientWidth - RAIL_WIDTH - navPanel.width - MIN_PAGE_WIDTH),
  })
  const totalSymbols = $derived(docsets.reduce((n, d) => n + d.entries, 0))
  const scopeKeyword = $derived(scope ? docsets.find((d) => d.id === scope)?.keywords[0] : undefined)

  // --- browsing a docset by type (like Zeal and Dash) --------------------

  // Caches are keyed by docset (and type), so switching scope or tab never
  // discards what was already loaded.
  let typesCache = $state.raw<Record<string, TypeInfo[]>>({})
  let entriesCache = $state.raw<Record<string, Result[]>>({})
  let openTypes = $state<Record<string, boolean>>({})
  const types = $derived(scope ? (typesCache[scope] ?? []) : [])
  // The bookmark list shows when asked for (star in the rail) and, as a default
  // landing view, when no docset is selected; typing a query always wins.
  let showBookmarks = $state(false)
  const showingBookmarks = $derived(!query.trim() && (showBookmarks || !scope))
  const browsing = $derived(!!scope && !query.trim() && !showBookmarks)

  const entryKey = (docsetId: string, type: string) => `${docsetId}\u0000${type}`

  async function loadTypes(id: string) {
    if (typesCache[id]) return
    const list = (await Types(id)) ?? []
    typesCache = { ...typesCache, [id]: list }
  }

  async function loadEntries(id: string, type: string) {
    const key = entryKey(id, type)
    if (entriesCache[key]) return
    const list = (await Entries(id, type)) ?? []
    entriesCache = { ...entriesCache, [key]: list }
  }

  async function toggleType(type: string) {
    openTypes[type] = !openTypes[type]
    if (openTypes[type] && scope) await loadEntries(scope, type)
  }

  function selectDocset(id: string) {
    scope = scope === id ? null : id
    showBookmarks = false
    query = ''
    openTypes = {}
    if (scope) loadTypes(scope)
    focusSearch()
  }

  // The entry shown in the active tab is highlighted in the navigator.
  const isCurrent = (r: Result) => !!activeTab && r.docsetId === activeTab.docset && r.path === activeTab.path

  // --- per-tab navigator state --------------------------------------------
  // Each tab remembers its query, scope, expanded types, selection and scroll,
  // so coming back to a tab puts the navigator exactly where it was.

  const resultsList = () => document.querySelector<HTMLElement>('.search .results')

  function snapshotNav(): Nav {
    return { query, scope, selected, scroll: resultsList()?.scrollTop ?? 0, open: { ...openTypes } }
  }

  // Selection and scroll to apply once the list they refer to has rendered.
  let pendingSelected: number | null = null
  let pendingScroll: number | null = null

  function applyScroll() {
    if (pendingScroll === null) return
    const list = resultsList()
    if (list) list.scrollTop = pendingScroll
    pendingScroll = null
  }

  async function restoreNav(nav: Nav) {
    const sameSearch = query === nav.query && scope === nav.scope
    query = nav.query
    scope = nav.scope
    openTypes = { ...nav.open }
    pendingSelected = nav.selected
    pendingScroll = nav.scroll

    if (scope) {
      const id = scope
      await loadTypes(id)
      await Promise.all(Object.keys(nav.open).filter((t) => nav.open[t]).map((t) => loadEntries(id, t)))
    }
    await tick()
    if (!query.trim()) {
      applyScroll() // browsing: everything is rendered by now
    } else if (sameSearch) {
      // No new search will run, so the results on screen are already the right ones.
      selected = pendingSelected ?? 0
      pendingSelected = null
      applyScroll()
    } // otherwise the search effect applies both when its results arrive
  }

  // --- docset lifecycle (update, uninstall) ---------------------------------

  async function refreshDocsets() {
    docsets = (await Docsets()) ?? []
  }

  // Symbols and types may differ after an update, and are gone after a removal.
  function forgetDocsetCaches(id: string) {
    const nextTypes = { ...typesCache }
    delete nextTypes[id]
    typesCache = nextTypes
    entriesCache = Object.fromEntries(Object.entries(entriesCache).filter(([key]) => !key.startsWith(`${id}\u0000`)))
  }

  async function handleDocsetUpdated(id: string) {
    forgetDocsetCaches(id)
    if (scope === id) {
      openTypes = {}
      await loadTypes(id)
    }
    await refreshDocsets()
  }

  // The library moved to another folder: what was cached about the old one is
  // stale, and tabs of docsets that are no longer there have nothing to show.
  async function handleLibraryChanged() {
    typesCache = {}
    entriesCache = {}
    openTypes = {}
    await refreshDocsets()
    const present = new Set(docsets.map((d) => d.id))
    for (const t of tabs.filter((t) => !present.has(t.docset))) closeTab(t.id)
    await tick()
    if (scope && !present.has(scope)) scope = null
  }

  async function handleDocsetRemoved(id: string) {
    for (const t of tabs.filter((t) => t.docset === id)) closeTab(t.id)
    forgetDocsetCaches(id)
    bookmarks = bookmarks.filter((b) => b.docset !== id)
    await tick() // closeTab may restore a navigator that still points at this docset
    if (scope === id) {
      scope = null
      openTypes = {}
    }
    await refreshDocsets()
  }

  // --- theme -------------------------------------------------------------

  function applyTheme(dark: boolean) {
    darkMode = dark
    document.documentElement.dataset.theme = dark ? 'dark' : 'light'
  }

  // 'dark' inverts the page with a CSS filter, 'native' lets Chromium darken it
  // (the default, see NativeDark in Go), 'light' shows it as authored.
  const effectiveTheme = (docsetId: string | undefined) =>
    darkMode && !(docsetId && originalColors[docsetId]) ? (nativeDark ? 'native' : 'dark') : 'light'

  // --- talking to the documentation pages ------------------------------------

  // The pages come from another origin than this app, so they cannot be reached
  // into: no contentDocument, no shared storage, no calling into Go. Everything
  // crosses as a message, addressed to the page's own origin.

  const originOf = (el: HTMLIFrameElement): string | null => {
    try {
      return new URL(el.src).origin
    } catch {
      return null
    }
  }

  function post(tabId: number, message: Record<string, unknown>) {
    const el = frames.get(tabId)
    const origin = el ? originOf(el) : null
    if (el?.contentWindow && origin) el.contentWindow.postMessage(message, origin)
  }

  // Everything one page needs to render the way the user wants. A page asks for
  // it when it starts ('hello') and gets it again whenever any of it changes.
  function pushConfig(tabId: number) {
    const docset = tabs.find((t) => t.id === tabId)?.docset
    const { body, code } = resolveFonts(prefs.current, docset)
    post(tabId, { type: 'config', theme: effectiveTheme(docset), zoom, fontBody: body, fontCode: code })
  }

  $effect(() => {
    void darkMode
    void nativeDark
    void originalColors
    void zoom
    void prefs.current
    for (const t of tabs) pushConfig(t.id)
  })

  $effect(() => saveJSON('docview.original-colors', $state.snapshot(originalColors)))

  // The saved setting decides the language; until it loads, the one remembered from last time shows.
  $effect(() => {
    if (prefs.current) setLanguage(prefs.current.general.language)
  })

  function toggleOriginalColors() {
    if (!activeTab) return
    originalColors = { ...originalColors, [activeTab.docset]: !originalColors[activeTab.docset] }
  }

  // --- text zoom of the documentation ----------------------------------------

  const ZOOM_STEPS = [50, 67, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300]
  const ZOOM_KEYS: Record<string, string> = {
    '+': 'zoomin', '=': 'zoomin', Add: 'zoomin',
    '-': 'zoomout', _: 'zoomout', Subtract: 'zoomout',
    '0': 'zoomreset',
  }
  const savedZoom = loadJSON<number>('docview.zoom', 100)
  let zoom = $state(ZOOM_STEPS.includes(savedZoom) ? savedZoom : 100)
  let wheelAccum = 0

  function stepZoom(direction: -1 | 1) {
    const next = ZOOM_STEPS.indexOf(zoom) + direction
    zoom = ZOOM_STEPS[Math.min(ZOOM_STEPS.length - 1, Math.max(0, next))]
  }

  // A wheel notch is about 100 units; touchpads send many small ones, so
  // movement is accumulated and each ~60 units is one zoom step.
  function handleZoomWheel(deltaY: number) {
    wheelAccum += deltaY
    if (Math.abs(wheelAccum) < 60) return
    stepZoom(wheelAccum < 0 ? 1 : -1)
    wheelAccum = 0
  }

  $effect(() => saveJSON('docview.zoom', zoom))

  // --- history, bookmarks, find in page ------------------------------------

  const goHistory = (delta: -1 | 1) => post(activeId, { type: 'history', delta })

  const visibleBookmarks = $derived(bookmarks.filter((b) => docsets.some((d) => d.id === b.docset)))
  const bookmarked = $derived(!!activeTab && bookmarks.some((b) => b.docset === activeTab.docset && b.path === activeTab.path))

  const isBookmarked = (docset: string, path: string) => bookmarks.some((b) => b.docset === docset && b.path === path)

  function toggleBookmarkOf(docset: string, path: string, title: string) {
    bookmarks = isBookmarked(docset, path)
      ? bookmarks.filter((b) => !(b.docset === docset && b.path === path))
      : [...bookmarks, { docset, path, title }]
  }

  function toggleBookmark() {
    const t = activeTab
    if (t) toggleBookmarkOf(t.docset, t.path, tabLabel(t))
  }

  $effect(() => saveJSON('docview.bookmarks', $state.snapshot(bookmarks)))

  async function openFind() {
    if (!activeTab) return
    findOpen = true
    await tick()
    findInput?.focus()
    findInput?.select()
    updateFind(false)
  }

  function closeFind() {
    findOpen = false
    post(activeId, { type: 'find-clear' })
  }

  // Asks the page to select the next (or previous) match; it answers with the
  // number of matches ('find-result').
  function updateFind(step: boolean, backwards = false) {
    post(activeId, { type: 'find', text: findText, step, backwards })
  }

  function handleFindKey(ev: KeyboardEvent) {
    if (ev.key === 'Enter') {
      ev.preventDefault()
      updateFind(true, ev.shiftKey)
    } else if (ev.key === 'Escape') {
      ev.preventDefault()
      closeFind()
    }
  }

  // The find bar belongs to one page: switching tabs closes it.
  $effect(() => {
    void activeId
    findOpen = false
  })

  // --- opening a search from the command line --------------------------------

  // `docview py:split` opens the best match in a new tab; with no match the
  // query is left in the search box so the empty result is visible.
  async function openQuery(q: string) {
    const text = q.trim()
    if (!text) return
    scope = null
    openTypes = {}
    query = text
    const [top] = (await Search(text, 1)) ?? []
    if (top) await openResult(top, true)
  }

  // --- restoring the last session ------------------------------------------

  $effect(() => {
    if (!sessionReady) return
    const session: SavedSession = {
      tabs: tabs.map((t) => ({ docset: t.docset, path: t.path, title: t.title })),
      active: tabs.findIndex((t) => t.id === activeId),
    }
    saveJSON('docview.session', session)
  })

  // Reopens the tabs of the previous run. Docsets that are not ready are
  // skipped: opening them would block on packing before anything is shown.
  async function restoreSession() {
    const saved = loadJSON<SavedSession>('docview.session', { tabs: [], active: -1 })
    const restored: Tab[] = []
    let activeIndex = -1
    for (const [i, s] of (Array.isArray(saved.tabs) ? saved.tabs : []).entries()) {
      if (typeof s?.docset !== 'string' || typeof s.path !== 'string') continue
      if (!docsets.find((d) => d.id === s.docset)?.ready) continue
      try {
        const url = await Open(s.docset, s.path)
        restored.push({ id: nextTabId++, title: String(s.title ?? ''), docset: s.docset, path: s.path, url })
        if (i === saved.active) activeIndex = restored.length - 1
      } catch {
        // The docset or page is gone; drop that tab.
      }
    }
    tabs.push(...restored)
    if (restored.length) activeId = restored[activeIndex >= 0 ? activeIndex : restored.length - 1].id
    sessionReady = true
  }

  // --- search ------------------------------------------------------------

  $effect(() => {
    const q = query.trim()
    const prefix = scopeKeyword
    if (!q) {
      results = []
      return
    }
    const seq = ++searchSeq
    const started = performance.now()
    Search(prefix ? `${prefix}:${q}` : q, 60).then((r) => {
      if (seq !== searchSeq) return // a newer query already answered
      results = r ?? []
      selected = pendingSelected ?? 0
      pendingSelected = null
      searchMs = Math.round(performance.now() - started)
      tick().then(applyScroll)
    })
  })

  function highlight(name: string, q: string): { text: string; hit: boolean }[] {
    // Drop up to two leading "docset:" / "type:" qualifiers, they are not part of the name.
    const needle = q.toLowerCase().replace(/\s+/g, '').replace(/^([^:\s.]+:){1,2}/, '')
    const parts: { text: string; hit: boolean }[] = []
    let ni = 0
    for (const ch of name) {
      const hit = ni < needle.length && ch.toLowerCase() === needle[ni]
      if (hit) ni++
      const last = parts[parts.length - 1]
      if (last && last.hit === hit) last.text += ch
      else parts.push({ text: ch, hit })
    }
    return parts
  }

  // Dash type identifiers that differ from the icon names.
  const typeAlias = new Map([['struct', 'structure'], ['enum', 'enumeration']])

  function badgeStyle(type: string): string {
    const key = type.toLowerCase()
    const [fill, edge] = typeColors.get(typeAlias.get(key) ?? key) ?? typeColors.get('unknown')!
    return `--fill:${fill};--edge:${edge}`
  }
  const badgeLetter = (type: string) => (type ? type[0].toUpperCase() : '·')

  // --- tabs and navigation -----------------------------------------------

  async function openResult(r: Result, inNewTab: boolean) {
    await openPath(r.docsetId, r.path, r.name, inNewTab)
  }

  // Ctrl (Cmd on macOS) opens in a new tab, and so does the "always open in a new tab" setting.
  const wantsNewTab = (ev: MouseEvent | KeyboardEvent) =>
    ev.ctrlKey || ev.metaKey || !!prefs.current?.general.alwaysNewTab

  // --- context menu of a symbol ---------------------------------------------

  async function openMenu(ev: MouseEvent, result: Result) {
    ev.preventDefault()
    menu = { x: ev.clientX, y: ev.clientY, result }
    await tick()
    document.querySelector<HTMLElement>('.ctxmenu button')?.focus()
  }

  const closeMenu = () => (menu = null)

  // A pointer press anywhere outside the menu dismisses it; the contextmenu event
  // that follows a right press then reopens it at the new spot, if there is one.
  function handlePointerDown(ev: PointerEvent) {
    if (menu && !(ev.target as Element).closest('.ctxmenu')) closeMenu()
  }

  async function copyText(text: string) {
    try {
      await Clipboard.SetText(text)
    } catch {
      await navigator.clipboard?.writeText(text).catch(() => {}) // best effort; nothing to report to the user
    }
  }

  function handleMenuAction(action: 'copy' | 'tab' | 'bookmark') {
    const r = menu?.result
    closeMenu()
    if (!r) return
    if (action === 'copy') copyText(r.name)
    else if (action === 'tab') openResult(r, true)
    else toggleBookmarkOf(r.docsetId, r.path, r.name)
  }

  async function openPath(docsetId: string, path: string, title: string, inNewTab: boolean) {
    error = ''
    // Background packing normally finishes before the first click; if it has
    // not, block with an overlay instead of showing nothing.
    if (docsets.find((d) => d.id === docsetId)?.ready === false) waitingFor = docsetId
    try {
      const url = await Open(docsetId, path)
      const reuse = !inNewTab && activeTab
      if (reuse) {
        Object.assign(activeTab, { url, path, title, docset: docsetId })
      } else {
        // The tab being left keeps its state; the new one starts from the same navigator.
        const nav = snapshotNav()
        if (activeTab) activeTab.nav = nav
        const tab: Tab = { id: nextTabId++, title, docset: docsetId, url, path, nav: { ...nav, open: { ...nav.open } } }
        tabs.push(tab)
        activeId = tab.id
      }
      docsets = await Docsets() // refreshes the "ready" state after packing
    } catch (e) {
      error = String(e)
    } finally {
      waitingFor = null
    }
  }

  function selectTab(id: number) {
    if (id === activeId) return
    if (activeTab) activeTab.nav = snapshotNav()
    activeId = id
    const next = tabs.find((t) => t.id === id)
    if (next?.nav) restoreNav(next.nav)
  }

  function closeTab(id: number) {
    const i = tabs.findIndex((t) => t.id === id)
    if (i < 0) return
    const wasActive = activeId === id
    tabs.splice(i, 1)
    frames.delete(id)
    const { [id]: _gone, ...rest } = outlines
    outlines = rest
    if (wasActive) {
      const next = tabs[Math.min(i, tabs.length - 1)]
      activeId = next?.id ?? 0
      if (next?.nav) restoreNav(next.nav)
    }
  }

  function newTab() {
    if (activeTab) activeTab.nav = snapshotNav()
    activeId = 0
    focusSearch()
  }

  function frame(node: HTMLIFrameElement, id: number) {
    frames.set(id, node)
    node.addEventListener('load', () => pushConfig(id)) // the page also asks for it by itself ('hello')
    return { destroy: () => frames.delete(id) }
  }

  // Docset-relative path (with anchor) of a reader URL like /d/<id>/a%20b.html#x.
  function docPath(readerPath: string): string | null {
    const m = /^\/d\/[^/]+\/(.*)$/.exec(readerPath)
    if (!m) return null
    try {
      return decodeURIComponent(m[1])
    } catch {
      return m[1]
    }
  }

  function onFrameMessage(ev: MessageEvent) {
    const data = ev.data
    if (!data || typeof data.type !== 'string') return
    const entry = [...frames.entries()].find(([, f]) => f.contentWindow === ev.source)
    if (!entry) return
    const [id, el] = entry
    if (ev.origin !== originOf(el)) return // only the page's own origin may speak for it
    switch (data.type) {
      case 'hello':
        pushConfig(id)
        break
      case 'outline':
        outlines = { ...outlines, [id]: sanitizeOutline(data.items) }
        break
      case 'find-result':
        if (id === activeId && typeof data.count === 'number') findCount = data.count
        break
      case 'nav': {
        const tab = tabs.find((t) => t.id === id)
        if (tab && data.title) tab.title = data.title
        // Following a link inside the page moves the tab (and its highlight in the navigator).
        const path = typeof data.path === 'string' ? docPath(data.path) : null
        if (tab && path) tab.path = path
        break
      }
      case 'external':
        OpenExternal(String(data.href)).catch(() => {}) // refused links are simply ignored
        break
      case 'key':
        handleShortcut(data.key)
        break
      case 'zoomwheel':
        if (typeof data.deltaY === 'number') handleZoomWheel(data.deltaY)
        break
    }
  }

  // What a page reports is data from outside: keep only well-formed headings.
  function sanitizeOutline(items: unknown): Heading[] {
    if (!Array.isArray(items)) return []
    return items
      .slice(0, 80)
      .map((item, index) => ({ text: String(item?.text ?? ''), level: Math.min(3, Math.max(1, Number(item?.level) || 1)), index }))
      .filter((h) => h.text)
  }

  const tabLabel = (t: Tab) => t.title.replace(/\s+—.*$/, '')

  // With more tabs than fit, keep the active one in view.
  $effect(() => {
    void activeId
    void tabs.length
    tick().then(() => document.querySelector('.tab.on')?.scrollIntoView({ inline: 'nearest', block: 'nearest' }))
  })

  // --- keyboard ----------------------------------------------------------

  async function focusSearch() {
    await tick()
    searchInput?.focus()
    searchInput?.select()
  }

  function handleShortcut(key: string) {
    if (key === 'k') focusSearch()
    else if (key === 'w' && activeId) closeTab(activeId)
    else if (key === 't') newTab()
    else if (key === 'zoomin') stepZoom(1)
    else if (key === 'zoomout') stepZoom(-1)
    else if (key === 'zoomreset') zoom = 100
    else if (key === 'f') openFind()
    else if (key === ',') settingsTab = 'general'
    else if (key === 'back') goHistory(-1)
    else if (key === 'forward') goHistory(1)
    else if (key === 'escape' && findOpen) closeFind()
  }

  function handleKeydown(ev: KeyboardEvent) {
    if (ev.key === 'Escape' && menu) {
      ev.preventDefault()
      closeMenu()
    } else if ((ev.ctrlKey || ev.metaKey) && ['k', 'w', 't', 'f', ','].includes(ev.key.toLowerCase())) {
      ev.preventDefault()
      handleShortcut(ev.key.toLowerCase())
    } else if ((ev.ctrlKey || ev.metaKey) && ZOOM_KEYS[ev.key]) {
      ev.preventDefault()
      handleShortcut(ZOOM_KEYS[ev.key])
    } else if (ev.altKey && (ev.key === 'ArrowLeft' || ev.key === 'ArrowRight')) {
      ev.preventDefault()
      handleShortcut(ev.key === 'ArrowLeft' ? 'back' : 'forward')
    }
  }

  function handleSearchKey(ev: KeyboardEvent) {
    if (ev.key === 'ArrowDown' || ev.key === 'ArrowUp') {
      ev.preventDefault()
      if (!results.length) return
      selected = (selected + (ev.key === 'ArrowDown' ? 1 : results.length - 1)) % results.length
      document.querySelector('.res.sel')?.scrollIntoView({ block: 'nearest' })
    } else if (ev.key === 'Enter' && results[selected]) {
      ev.preventDefault()
      openResult(results[selected], wantsNewTab(ev))
    } else if (ev.key === 'Escape') {
      query = ''
    }
  }

  // --- lifecycle ---------------------------------------------------------

  onMount(() => {
    const media = window.matchMedia('(prefers-color-scheme: dark)')
    // With Chromium's dark mode on for this run (Windows was dark at startup) the whole window is
    // darkened and cannot be switched back, so the interface stays dark if Windows turns light.
    const onTheme = () => applyTheme(media.matches || nativeDark)
    applyTheme(media.matches)
    media.addEventListener('change', onTheme)
    window.addEventListener('message', onFrameMessage)
    // Ctrl + wheel outside the page (panels, empty state) zooms the documentation too.
    const onWheel = (ev: WheelEvent) => {
      if (!ev.ctrlKey && !ev.metaKey) return
      ev.preventDefault()
      handleZoomWheel(ev.deltaY)
    }
    window.addEventListener('wheel', onWheel, { passive: false })
    const stopProgress = onEvent('pack:progress', (p: { id: string; files: number }) => (progress[p.id] = p.files))
    const stopDone = onEvent('pack:done', async (p: { id: string }) => {
      delete progress[p.id]
      docsets = (await Docsets()) ?? [] // refresh the "ready" flags
    })
    Docsets().then(async (d) => {
      docsets = d ?? []
      nativeDark = await NativeDark() // known before any page opens, so none flashes the wrong theme
      await loadSettings()
      if (prefs.current?.general.restoreSession ?? true) await restoreSession()
      else sessionReady = true
      await openQuery(await StartupQuery())
    })
    const stopAsk = onEvent<string>('external:ask', (url) => (pendingLink = url))
    const stopQuery = onEvent('open:query', (q: string) => openQuery(q))
    const stopTransfers = listenTransfers() // install/update progress, shown even with the dialog closed
    focusSearch()
    return () => {
      media.removeEventListener('change', onTheme)
      window.removeEventListener('message', onFrameMessage)
      window.removeEventListener('wheel', onWheel)
      stopProgress()
      stopDone()
      stopQuery()
      stopAsk()
      stopTransfers()
    }
  })

  const titleOf = (id: string) => docsets.find((d) => d.id === id)?.title ?? id
  const activeTransfers = $derived(Object.entries(transfers))
  const transferLabel = $derived(
    activeTransfers
      .map(([name, t]) => {
        const pct = percent(name)
        const key = t.kind === 'update'
          ? (pct === null ? 'transfer.updating' : 'transfer.updatingPct')
          : (pct === null ? 'transfer.installing' : 'transfer.installingPct')
        return tr(key, { title: t.title, pct: pct ?? 0 })
      })
      .join(' · '),
  )
  const preparing = $derived(Object.entries(progress))
  const preparingLabel = $derived(
    preparing.map(([id, files]) => tr('status.preparingItem', { title: titleOf(id), files: trn('files.count', files) })).join(' · '),
  )
</script>

<svelte:window onkeydown={handleKeydown} onpointerdown={handlePointerDown} onblur={closeMenu} onresize={closeMenu} />

{#if pendingLink}
  <LinkPrompt url={pendingLink} onclose={() => (pendingLink = null)} />
{/if}

{#if menu}
  <div class="ctxmenu" role="menu" style:left="min({menu.x}px, calc(100vw - 236px))" style:top="min({menu.y}px, calc(100vh - 120px))">
    <button role="menuitem" onclick={() => handleMenuAction('copy')}>{tr('menu.copyName')}</button>
    <button role="menuitem" onclick={() => handleMenuAction('tab')}>{tr('menu.openInNewTab')}</button>
    <button role="menuitem" onclick={() => handleMenuAction('bookmark')}>
      {tr(isBookmarked(menu.result.docsetId, menu.result.path) ? 'bookmark.remove' : 'bookmark.add')}
    </button>
  </div>
{/if}

{#if settingsTab}
  <SettingsDialog {docsets} initialTab={settingsTab} onclose={() => (settingsTab = null)} oninstalled={refreshDocsets}
                  onupdated={handleDocsetUpdated} onremoved={handleDocsetRemoved} onlibrarychanged={handleLibraryChanged} />
{/if}

<div class="window">
  <header class="titlebar" style="--wails-draggable: drag" ondblclick={() => Window.ToggleMaximise()} role="presentation">
    <div class="histctl" style="--wails-draggable: no-drag" ondblclick={(e) => e.stopPropagation()} role="presentation">
      <button aria-label={tr('nav.back')} title={tr('nav.backTitle')} disabled={!activeTab} onclick={() => goHistory(-1)}>&#8592;</button>
      <button aria-label={tr('nav.forward')} title={tr('nav.forwardTitle')} disabled={!activeTab} onclick={() => goHistory(1)}>&#8594;</button>
      <button class="star" class:on={bookmarked} aria-label={tr(bookmarked ? 'bookmark.remove' : 'bookmark.add')} aria-pressed={bookmarked}
              title={tr(bookmarked ? 'bookmark.remove' : 'bookmark.add')} disabled={!activeTab} onclick={toggleBookmark}>{bookmarked ? '★' : '☆'}</button>
    </div>
    <div class="tabs" role="tablist" onwheel={(e) => (e.currentTarget.scrollLeft += e.deltaY)}>
      {#each tabs as t (t.id)}
        <div class="tab" class:on={t.id === activeId} role="tab" aria-selected={t.id === activeId} tabindex="0"
             onclick={() => selectTab(t.id)} ondblclick={(e) => e.stopPropagation()}
             onkeydown={(e) => e.key === 'Enter' && selectTab(t.id)}>
          <span class="dot"></span>
          <span class="label">{tabLabel(t)}</span>
          <button class="x" aria-label={tr('tab.close')} onclick={(e) => { e.stopPropagation(); closeTab(t.id) }}>×</button>
        </div>
      {/each}
      <button class="plus" aria-label={tr('tab.new')} title={tr('tab.newTitle')} onclick={newTab} ondblclick={(e) => e.stopPropagation()}>+</button>
    </div>
    <div class="drag-gap"></div>
    <div class="winctl" style="--wails-draggable: no-drag" ondblclick={(e) => e.stopPropagation()} role="presentation">
      <button aria-label={tr('window.minimize')} onclick={() => Window.Minimise()}>&#8212;</button>
      <button aria-label={tr('window.maximize')} onclick={() => Window.ToggleMaximise()}>&#9633;</button>
      <button class="close" aria-label={tr('common.close')} onclick={() => CloseWindow()}>&#10005;</button>
    </div>
  </header>

  <div class="app" class:resizing={navPanel.resizing || outlinePanel.resizing} bind:this={appEl}
       style:--nav-w="{navPanel.width}px" style:--outline-w="{outlinePanel.width}px">
    <nav class="rail" aria-label={tr('rail.label')}>
      <div class="rail-list">
        {#each docsets as d (d.id)}
          <button class="ds" class:on={scope === d.id} class:busy={d.id in progress}
                  title={d.id in progress ? tr('rail.preparing', { title: d.title }) : d.title}
                  onclick={() => selectDocset(d.id)}>
            {#if d.hasIcon}
              <img src={`/_icon/${d.id}`} alt="" draggable="false" />
            {:else}
              {d.title.slice(0, 2)}
            {/if}
          </button>
        {/each}
      </div>
      <!-- Pinned outside the scrolling list so they are always reachable. -->
      <div class="rail-tools">
        <button class="ds tool" class:on={showBookmarks} aria-pressed={showBookmarks} aria-label={tr('rail.bookmarks')}
                title={tr('rail.bookmarks')} onclick={() => (showBookmarks = !showBookmarks)}>★</button>
        <button class="ds tool manage" aria-label={tr('rail.manage')}
                title={tr('rail.manageTitle')} onclick={() => (settingsTab = 'docsets')}>+</button>
        <button class="ds tool" aria-label={tr('rail.settings')} title={tr('rail.settingsTitle')} onclick={() => (settingsTab = 'general')}>&#9881;&#xFE0E;</button>
      </div>
    </nav>

    <section class="search">
      <div class="field">
        <span class="glass" aria-hidden="true">&#9906;</span>
        <input id="q" bind:this={searchInput} bind:value={query} onkeydown={handleSearchKey}
               placeholder={scope ? tr('search.inScope', { docset: docsets.find((d) => d.id === scope)?.title ?? '' }) : tr('search.inAll')}
               aria-label={tr('search.label')} autocomplete="off" spellcheck="false" />
        <kbd>Ctrl</kbd><kbd>K</kbd>
      </div>
      <div class="count">
        {#if query.trim()}
          <span>{trn('search.results', results.length)}</span><span>{searchMs} ms</span>
        {:else}
          <span>{trn('docsets.count', docsets.length)} · {trn('symbols.count', totalSymbols)}</span>
        {/if}
      </div>
      {#if showingBookmarks}
        <ul class="results">
          <li class="head">{tr('bookmarks.title')}</li>
          {#each visibleBookmarks as b (b.docset + '\u0000' + b.path)}
            <li class="res bm" role="option" aria-selected={false} onclick={(ev) => openPath(b.docset, b.path, b.title, wantsNewTab(ev))} onkeydown={() => {}}>
              <span class="star on">★</span>
              <span class="name">{b.title}</span>
              <span class="src">{titleOf(b.docset).replace(/\s*\(.*\)$/, '')}</span>
            </li>
          {:else}
            <li class="empty">{tr('bookmarks.empty')}</li>
          {/each}
        </ul>
      {:else if browsing}
        <div class="results browse">
          {#each types as t (t.type)}
            <button class="type" aria-expanded={!!openTypes[t.type]} onclick={() => toggleType(t.type)}>
              <span class="chev" class:open={openTypes[t.type]}>&#9656;</span>
              <span class="badge" style={badgeStyle(t.type)}>{badgeLetter(t.type)}</span>
              <span class="tname">{t.type}</span>
              <span class="n">{formatNumber(t.count)}</span>
            </button>
            {#if openTypes[t.type]}
              {#each entriesCache[entryKey(scope ?? '', t.type)] ?? [] as r (r.path + r.name)}
                <div class="res entry" class:cur={isCurrent(r)} role="option" aria-selected={isCurrent(r)} tabindex="-1"
                     onclick={(ev) => openResult(r, wantsNewTab(ev))} oncontextmenu={(ev) => openMenu(ev, r)} onkeydown={() => {}}>
                  <span></span>
                  <span class="name">{r.name}</span>
                </div>
              {:else}
                <div class="loading">{tr('browse.loading')}</div>
              {/each}
            {/if}
          {:else}
            <div class="loading">{tr('browse.loadingTypes')}</div>
          {/each}
        </div>
      {:else}
      <ul class="results">
        {#each results as r, i (r.docsetId + r.path + r.name)}
          <li class="res" class:sel={i === selected} class:cur={isCurrent(r)} role="option" aria-selected={i === selected}
              onclick={(ev) => openResult(r, wantsNewTab(ev))} oncontextmenu={(ev) => openMenu(ev, r)} onkeydown={() => {}} onmouseenter={() => (selected = i)}>
            <span class="badge" style={badgeStyle(r.type)}>{badgeLetter(r.type)}</span>
            <span class="name">{#each highlight(r.name, query) as p}{#if p.hit}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}</span>
            <span class="src">{r.docset.replace(/\s*\(.*\)$/, '')}</span>
          </li>
        {/each}
        {#if query.trim() && !results.length}
          <li class="empty">{tr('search.none', { query: query.trim() })}</li>
        {/if}
      </ul>
      {/if}
    </section>

    <main class="doc">
      {#each tabs as t (t.id)}
        <!-- Scripts and same-origin (the page's own origin, not ours) are what a docset needs.
             Left out on purpose: top navigation, pop-ups, forms, modals and downloads. -->
        <iframe use:frame={t.id} class:hidden={t.id !== activeId} src={t.url} title={t.title}
                sandbox="allow-scripts allow-same-origin"></iframe>
      {/each}
      {#if findOpen && activeTab}
        <div class="findbar" role="search">
          <input bind:this={findInput} bind:value={findText} oninput={() => updateFind(true)} onkeydown={handleFindKey}
                 placeholder={tr('find.placeholder')} aria-label={tr('find.placeholder')} autocomplete="off" spellcheck="false" />
          <span class="n">{findText ? trn('find.matches', findCount) : ''}</span>
          <button aria-label={tr('find.previous')} title={tr('find.previousTitle')} onclick={() => updateFind(true, true)}>&#8593;</button>
          <button aria-label={tr('find.next')} title={tr('find.nextTitle')} onclick={() => updateFind(true)}>&#8595;</button>
          <button aria-label={tr('find.close')} title={tr('find.closeTitle')} onclick={closeFind}>&#10005;</button>
        </div>
      {/if}
      {#if !activeTab}
        <div class="welcome">
          <h1>Docview</h1>
          <p>{tr('welcome.type')} <kbd>↑</kbd> <kbd>↓</kbd> {tr('welcome.navigate')}, <kbd>Enter</kbd> {tr('welcome.open')}, <kbd>Ctrl</kbd> + <kbd>Enter</kbd> {tr('welcome.openInNewTab')}.</p>
          {#if !docsets.length}
            <p class="hint">{tr('welcome.noDocsets')} <code>.docset</code> {tr('welcome.noDocsetsFolders')} <code>%APPDATA%\docview\docsets</code>.</p>
          {/if}
        </div>
      {/if}
      {#if waitingFor}
        <div class="overlay" role="status">
          <div class="card">
            <strong>{tr('overlay.preparing', { title: titleOf(waitingFor) })}</strong>
            <span>{tr('overlay.preparingDetail', { files: trn('files.processed', progress[waitingFor] ?? 0) })}</span>
          </div>
        </div>
      {/if}
      {#if error}
        <div class="overlay"><div class="card err"><strong>{tr('overlay.openFailed')}</strong><span>{error}</span>
          <button onclick={() => (error = '')}>{tr('common.close')}</button></div></div>
      {/if}
    </main>

    <aside class="outline" aria-label={tr('outline.title')}>
      <h3>{tr('outline.title')}</h3>
      {#each outline as h (h.index)}
        <button class="item l{h.level}" onclick={() => post(activeId, { type: 'outline-scroll', index: h.index })}>{h.text}</button>
      {:else}
        <p class="none">{tr('outline.empty')}</p>
      {/each}
    </aside>

    <!-- The handles are not inside the panels: those scroll and clip, and a handle must overlap
         the panel's edge. A focusable separator with a value is the WAI-ARIA "window splitter"
         pattern, which Svelte's accessibility check does not know, hence the two ignores. -->
    {#snippet grip(panel: PanelSize, label: string, side: 'left' | 'right', position: string)}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
      <div class="grip" class:left={side === 'left'} class:active={panel.resizing} role="separator" aria-orientation="vertical"
           tabindex="0" aria-label={label} aria-valuenow={panel.width} aria-valuemin={panel.min} aria-valuemax={panel.max}
           style="{side}: {position}" title={tr('panel.gripTitle')}
           onpointerdown={panel.start} onpointermove={panel.move} onpointerup={panel.end} onpointercancel={panel.end}
           ondblclick={panel.reset} onkeydown={panel.key}></div>
    {/snippet}
    {@render grip(navPanel, tr('panel.navigatorWidth'), 'left', `calc(${RAIL_WIDTH}px + min(${navPanel.width}px, ${NAV_SHARE * 100}%))`)}
    {@render grip(outlinePanel, tr('panel.outlineWidth'), 'right', `min(${outlinePanel.width}px, ${OUTLINE_SHARE * 100}%)`)}
  </div>

  <footer class="status">
    <span>{activeTab ? docsets.find((d) => d.id === activeTab.docset)?.title : tr('status.noDocument')}</span>
    {#if activeTransfers.length}
      <span class="preparing" role="status">
        <button class="link" onclick={() => (settingsTab = 'docsets')} title={tr('status.manageTitle')}>{transferLabel}</button>
      </span>
    {:else if preparing.length}
      <span class="preparing" role="status">{tr('status.preparing', { list: preparingLabel })}</span>
    {:else}
      <span>{trn('docsets.active', docsets.length)} · {trn('symbols.count', totalSymbols)} ·
        <button class="link" onclick={() => (settingsTab = 'docsets')}>{tr('status.manage')}</button></span>
    {/if}
    <span>
      {#if activeTab}
        <button class="link" onclick={() => (zoom = 100)} title={tr('status.zoomTitle')}>{zoom} %</button> ·
      {/if}
      {#if activeTab && darkMode}
        <button class="link" onclick={toggleOriginalColors}
                title={tr('status.colorsTitle')}>
          {originalColors[activeTab.docset] ? tr('status.originalColors') : nativeDark ? tr('status.darkMode') : tr('status.invertedColors')}
        </button> ·
      {/if}
      {tr('status.offline')}
    </span>
  </footer>
</div>

<style>
  .window { display: flex; flex-direction: column; height: 100%; background: var(--win); }

  /* Title bar */
  .titlebar { display: flex; align-items: flex-end; gap: 12px; background: var(--panel); border-bottom: 1px solid var(--line); padding: 10px 0 0 10px; min-height: 42px; }
  /* The bar itself is a window drag region (set on .titlebar); only the
     controls inside it opt out. The tabs shrink and scroll before they can
     take the width reserved by .drag-gap, so there is always room to grab. */
  .tabs { display: flex; gap: 2px; flex: 0 1 auto; min-width: 0; overflow-x: auto; overflow-y: hidden; align-items: flex-end; }
  .drag-gap { flex: 1 0 96px; align-self: stretch; }
  .tabs::-webkit-scrollbar { height: 4px; }
  .tabs::-webkit-scrollbar-thumb { background: var(--muted); border: 0; border-radius: 2px; }
  .tab, .plus { --wails-draggable: no-drag; }
  .tab { display: flex; align-items: center; gap: 8px; padding: 6px 8px 6px 12px; font-size: 12.5px; color: var(--muted); border-radius: 7px 7px 0 0; white-space: nowrap; flex: 0 1 200px; min-width: 120px; max-width: 240px; cursor: default; }
  .tab .label { overflow: hidden; text-overflow: ellipsis; }
  .tab .dot { width: 7px; height: 7px; border-radius: 50%; background: var(--muted); opacity: .6; flex: none; }
  .tab.on { background: var(--win); color: var(--fg); border: 1px solid var(--line); border-bottom: 0; margin-bottom: -1px; padding-bottom: 7px; }
  .tab.on .dot { background: var(--accent); opacity: 1; }
  .x, .plus { background: none; border: 0; color: var(--muted); border-radius: 4px; width: 20px; height: 20px; line-height: 1; padding: 0; }
  .x:hover, .plus:hover { background: var(--line); color: var(--fg); }
  .plus { margin: 0 4px 6px; font-size: 16px; flex: none; position: sticky; right: 0; background: var(--panel); }
  .histctl { display: flex; gap: 2px; align-self: center; margin-bottom: 4px; }
  .histctl button { background: none; border: 0; color: var(--muted); width: 28px; height: 28px; border-radius: 6px; font-size: 15px; line-height: 1; }
  .histctl button:hover:not(:disabled) { background: var(--line); color: var(--fg); }
  .histctl button:disabled { opacity: .35; }
  .star.on, .histctl .star.on { color: #e0a82e; }
  .ctxmenu { position: fixed; z-index: 20; width: 224px; padding: 4px; display: flex; flex-direction: column; background: var(--panel); border: 1px solid var(--line); border-radius: 8px; box-shadow: 0 8px 24px -10px rgba(0, 0, 0, .5); }
  .ctxmenu button { text-align: left; background: none; border: 0; color: var(--fg); padding: 6px 10px; border-radius: 5px; font-size: 12.5px; }
  .ctxmenu button:hover, .ctxmenu button:focus-visible { background: var(--accent-soft); outline: 0; }
  .findbar { position: absolute; top: 10px; right: 18px; z-index: 5; display: flex; align-items: center; gap: 4px; padding: 5px 6px 5px 10px; background: var(--panel); border: 1px solid var(--line); border-radius: 8px; box-shadow: 0 8px 24px -10px rgba(0, 0, 0, .5); }
  .findbar input { width: 190px; height: 28px; border: 0; outline: 0; background: transparent; user-select: text; }
  .findbar .n { font-size: 11.5px; color: var(--muted); min-width: 5.5em; text-align: right; }
  .findbar button { background: none; border: 0; color: var(--muted); width: 26px; height: 26px; border-radius: 5px; }
  .findbar button:hover { background: var(--line); color: var(--fg); }
  .head { padding: 10px 10px 4px; font-size: 11px; letter-spacing: .06em; text-transform: uppercase; color: var(--muted); }
  .res.bm .star { text-align: center; }
  .link { background: none; border: 0; padding: 0; color: var(--accent); font: inherit; }
  .link:hover { text-decoration: underline; }
  .winctl { display: flex; align-self: stretch; }
  .winctl button { background: none; border: 0; width: 46px; color: var(--muted); font-size: 12px; }
  .winctl button:hover { background: var(--line); color: var(--fg); }
  .winctl .close:hover { background: #c42b1c; color: #fff; }

  .app { position: relative; display: grid; grid-template-columns: 56px min(var(--nav-w, 320px), 35%) minmax(0, 1fr) min(var(--outline-w, 200px), 30%); flex: 1; min-height: 0; }
  .app.resizing { user-select: none; cursor: col-resize; }
  /* A wide strip to grab, with a thin line that shows on hover, centered on the panel's border. */
  .grip { position: absolute; top: 0; bottom: 0; width: 9px; transform: translateX(4px); cursor: col-resize; z-index: 3; touch-action: none; outline: 0; }
  .grip::after { content: ''; position: absolute; top: 0; bottom: 0; left: 50%; width: 2px; transform: translateX(-50%); background: transparent; transition: background .12s; }
  .grip.left { transform: translateX(-4px); }
  .grip:hover::after, .grip.active::after, .grip:focus-visible::after { background: var(--accent); }

  /* Docset rail */
  .rail { background: var(--panel); border-right: 1px solid var(--line); display: flex; flex-direction: column; min-height: 0; }
  .rail-list { flex: 1; min-height: 0; overflow-y: auto; display: flex; flex-direction: column; align-items: center; gap: 10px; padding: 14px 0 8px; }
  .rail-tools { display: flex; flex-direction: column; align-items: center; gap: 8px; padding: 10px 0 14px; border-top: 1px solid var(--line); }
  .ds { width: 34px; height: 34px; border-radius: 8px; display: grid; place-items: center; font: 500 11px var(--font-code); color: var(--muted); border: 1px solid var(--line); background: var(--win); }
  .ds img { width: 22px; height: 22px; object-fit: contain; }
  .ds:hover { color: var(--fg); }
  .ds.on { color: var(--accent); border-color: var(--accent); background: var(--accent-soft); }
  .ds.busy { border-style: dashed; }
  .ds.tool { font-size: 16px; }
  .ds.tool.manage { color: var(--accent); border-color: var(--accent); background: var(--accent-soft); }
  .ds.tool.manage:hover { background: var(--accent); color: var(--win); }
  .res.cur { box-shadow: inset 2px 0 0 var(--accent); }
  .res.cur .name { font-weight: 600; }
  .preparing { color: var(--accent); }
  @media (prefers-reduced-motion: no-preference) {
    .ds.busy { animation: pulse 1.4s ease-in-out infinite; }
  }
  @keyframes pulse { 50% { opacity: .45; } }

  /* Search */
  .search { border-right: 1px solid var(--line); display: flex; flex-direction: column; min-width: 0; min-height: 0; }
  .field { display: flex; align-items: center; gap: 8px; margin: 14px 14px 10px; padding: 0 12px; height: 40px; border: 1px solid var(--line); border-radius: 8px; background: var(--win); }
  .field:focus-within { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .field input { flex: 1; min-width: 0; border: 0; outline: 0; background: transparent; font-size: 15px; user-select: text; }
  .glass { color: var(--muted); }
  kbd { font: 500 11px var(--font-code); color: var(--muted); border: 1px solid var(--line); border-bottom-width: 2px; border-radius: 5px; padding: 1px 6px; background: var(--panel); }
  .count { padding: 0 18px 6px; font-size: 11.5px; color: var(--muted); display: flex; justify-content: space-between; }
  .results { list-style: none; margin: 0; padding: 0 8px 12px; overflow-y: auto; flex: 1; }
  .res { display: grid; grid-template-columns: 22px 1fr auto; align-items: center; gap: 10px; padding: 7px 10px; border-radius: 7px; cursor: default; }
  .res.sel { background: var(--accent-soft); }
  /* Tile colors per symbol type come from the Dash/Zeal type icons (see typeColors.ts). */
  .badge { width: 22px; height: 22px; border-radius: 5px; display: grid; place-items: center; font: 600 12px var(--font-code); line-height: 1; color: #fff; text-shadow: 0 1px 1px rgba(0, 0, 0, .35); background: var(--fill, #414141); border: 1px solid var(--edge, #0d0d0d); }
  .name { font: 13px var(--font-code); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .name mark { background: none; color: var(--accent); font-weight: 600; }
  .src { font-size: 11.5px; color: var(--muted); white-space: nowrap; }
  .empty { padding: 18px; color: var(--muted); text-align: center; }

  /* Browse by type */
  .browse { display: flex; flex-direction: column; }
  .type { display: grid; grid-template-columns: 14px 22px 1fr auto; align-items: center; gap: 8px; text-align: left; background: none; border: 0; padding: 7px 10px; border-radius: 7px; }
  .type:hover { background: var(--panel); }
  .type .tname { font-weight: 500; }
  .type .n { font-size: 11.5px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .chev { color: var(--muted); font-size: 11px; transition: transform .12s; }
  .chev.open { transform: rotate(90deg); }
  .entry { grid-template-columns: 22px 1fr; padding-left: 26px; content-visibility: auto; contain-intrinsic-size: auto 32px; }
  .entry:hover { background: var(--accent-soft); }
  .loading { padding: 8px 18px; color: var(--muted); font-size: 12.5px; }

  /* Reader */
  .doc { position: relative; min-width: 0; min-height: 0; background: var(--win); }
  iframe { position: absolute; inset: 0; width: 100%; height: 100%; border: 0; background: transparent; }
  iframe.hidden { display: none; }
  .welcome { position: absolute; inset: 0; display: grid; align-content: center; justify-items: center; gap: 4px; padding: 24px; text-align: center; color: var(--muted); }
  .welcome h1 { font: 600 28px var(--font-code); color: var(--fg); margin: 0 0 6px; }
  .welcome p { margin: 4px 0; max-width: 52ch; }
  .hint code { font-family: var(--font-code); }
  .overlay { position: absolute; inset: 0; display: grid; place-items: center; background: color-mix(in srgb, var(--win) 70%, transparent); backdrop-filter: blur(2px); }
  .card { display: grid; gap: 6px; padding: 18px 24px; background: var(--panel); border: 1px solid var(--line); border-radius: 10px; max-width: 460px; user-select: text; }
  .card span { color: var(--muted); font-size: 13px; overflow-wrap: anywhere; }
  .card.err { border-color: #c42b1c; }
  .card button { justify-self: start; margin-top: 4px; padding: 4px 12px; border: 1px solid var(--line); border-radius: 6px; background: var(--win); }

  /* Outline */
  .outline { border-left: 1px solid var(--line); padding: 20px 14px; overflow-y: auto; font-size: 12.5px; display: flex; flex-direction: column; }
  .outline h3 { margin: 0 0 10px 10px; font: 500 11px var(--font-ui); letter-spacing: .08em; text-transform: uppercase; color: var(--muted); }
  .outline .item { text-align: left; background: none; border: 0; border-left: 2px solid transparent; color: var(--muted); padding: 3px 8px 3px 10px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .outline .item:hover { color: var(--accent); border-left-color: var(--accent); }
  .outline .l2 { padding-left: 20px; }
  .outline .l3 { padding-left: 30px; }
  .outline .none { margin: 0 0 0 10px; color: var(--muted); }

  .status { display: flex; justify-content: space-between; gap: 12px; padding: 5px 14px; border-top: 1px solid var(--line); background: var(--panel); font-size: 11.5px; color: var(--muted); }

  @media (max-width: 1000px) {
    .app { grid-template-columns: 56px 280px minmax(0, 1fr); }
    .outline, .grip { display: none; }
  }
</style>
