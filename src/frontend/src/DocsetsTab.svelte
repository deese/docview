<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { Catalog, CustomUpdates, RefreshCatalog, Uninstall } from '../bindings/docview/app'
  import type { CatalogItem, DocsetInfo } from '../bindings/docview/models'
  import { formatNumber, tr, trn } from './i18n.svelte'
  import { finished, percent, runInstall, runInstallURL, runUpdate, runUpdateSource, transferErrors, transfers } from './transfers.svelte'

  let { docsets, oninstalled, onupdated, onremoved }: {
    docsets: DocsetInfo[]
    oninstalled: () => void
    onupdated: (id: string) => void
    onremoved: (id: string) => void
  } = $props()

  let view = $state<'catalog' | 'installed' | 'url'>('catalog')
  // Docset whose uninstall button was clicked once and awaits confirmation.
  let confirming = $state<string | null>(null)
  let removing = $state<string | null>(null)

  const MAX_ROWS = 200

  let items = $state<CatalogItem[]>([])
  let filter = $state('')
  let loading = $state(true)
  let loadError = $state('')
  // Uninstall errors, keyed by docset id. Install and update progress and
  // errors live in transfers.svelte so they outlast this dialog.
  let errors = $state<Record<string, string>>({})
  let filterInput = $state<HTMLInputElement>()

  const needle = $derived(filter.trim().toLowerCase())
  const matches = $derived(
    items.filter((i) => !needle || `${i.title} ${i.name} ${(i.keywords ?? []).join(' ')}`.toLowerCase().includes(needle)),
  )
  const shown = $derived(matches.slice(0, MAX_ROWS))

  const formatSize = (bytes: number) =>
    bytes >= 1 << 20 ? `${formatNumber(bytes / (1 << 20), { maximumFractionDigits: 1 })} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB`

  async function load() {
    loading = true
    loadError = ''
    try {
      items = (await Catalog()) ?? []
    } catch (e) {
      loadError = String(e)
    } finally {
      loading = false
    }
    await tick()
    filterInput?.focus()
  }

  const install = (item: CatalogItem) => runInstall(item, oninstalled)

  let checking = $state(false)
  let checkMessage = $state('')
  // Newer versions announced by the feeds of docsets installed from a URL: id -> version.
  let customUpdates = $state<Record<string, string>>({})
  const updatesAvailable = $derived(items.filter((i) => i.updatable).length + Object.keys(customUpdates).length)

  // Forces a fresh catalog download; the cached one can be up to 24 h old.
  async function checkUpdates() {
    checking = true
    checkMessage = ''
    try {
      items = (await RefreshCatalog()) ?? []
      customUpdates = Object.fromEntries(((await CustomUpdates()) ?? []).map((u) => [u.id, u.version]))
      const n = items.filter((i) => i.updatable).length + Object.keys(customUpdates).length
      checkMessage = n ? trn('docsets.updatesAvailable', n) : tr('docsets.upToDate')
    } catch (e) {
      checkMessage = tr('docsets.checkFailed', { error: String(e) })
    } finally {
      checking = false
    }
  }

  const updateCustom = (d: DocsetInfo) =>
    runUpdateSource(d, async () => {
      delete customUpdates[d.id]
      onupdated(d.id)
    })

  // --- install from a URL ----------------------------------------------------

  let urlInput = $state('')
  let trusted = $state(false)
  const urlKey = $derived(urlInput.trim())
  const canInstallURL = $derived(!!urlKey && trusted && !transfers[urlKey])

  const hostOf = (url: string) => {
    try {
      return new URL(url).hostname
    } catch {
      return url
    }
  }

  function installURL() {
    runInstallURL(urlKey, async () => {
      oninstalled()
      urlInput = ''
      trusted = false
      view = 'installed'
    })
  }

  const update = (item: CatalogItem) => runUpdate(item, () => onupdated(item.id))

  // Two clicks: the first arms the button, the second deletes.
  async function uninstall(d: DocsetInfo) {
    if (confirming !== d.id) {
      confirming = d.id
      return
    }
    confirming = null
    removing = d.id
    delete errors[d.id]
    try {
      await Uninstall(d.id)
      for (const i of items) {
        if (i.id === d.id) Object.assign(i, { installed: false, updatable: false, installedVersion: '' })
      }
      onremoved(d.id)
    } catch (e) {
      errors[d.id] = String(e)
    } finally {
      removing = null
    }
  }

  // A download that ends while this dialog is open changes which rows are
  // installed or updatable, so reload them (without the loading spinner).
  let seenFinished = finished.count
  $effect(() => {
    if (finished.count === seenFinished) return
    seenFinished = finished.count
    Catalog().then((list) => (items = list ?? []), () => {})
  })

  onMount(() => {
    load()
  })
</script>

<!-- Says why a download is not moving while a network gateway scans the file. -->
{#snippet scanNote(key: string)}
  {#if transfers[key]?.scan}
    <span class="meta" role="status">{tr('docsets.scanning', { seconds: transfers[key].scan })}</span>
  {/if}
{/snippet}

<div class="docsets-tab">
    <div class="views" role="tablist">
      <button role="tab" aria-selected={view === 'catalog'} class:on={view === 'catalog'} onclick={() => (view = 'catalog')}>{tr('docsets.catalog')}</button>
      <button role="tab" aria-selected={view === 'installed'} class:on={view === 'installed'} onclick={() => (view = 'installed')}>{tr('docsets.installed', { count: docsets.length })}</button>
      <button role="tab" aria-selected={view === 'url'} class:on={view === 'url'} onclick={() => (view = 'url')}>{tr('docsets.fromUrl')}</button>
    </div>

    {#if view === 'installed'}
      <div class="toolbar">
        <button class="install" disabled={checking} onclick={checkUpdates}>{checking ? tr('docsets.checking') : tr('docsets.checkUpdates')}</button>
        <span class="count">{checkMessage || (updatesAvailable ? trn('docsets.updatesAvailable', updatesAvailable) : tr('docsets.cachedHint'))}</span>
      </div>
      <ul>
        {#each docsets as d (d.id)}
          {@const entry = items.find((i) => i.id === d.id)}
          {@const upd = entry?.updatable ? entry : undefined}
          {@const newerElsewhere = !d.removable && entry && d.version && entry.version && entry.version !== d.version}
          <li>
            <div class="info">
              <span class="title">{d.title}</span>
              <span class="meta">{d.version || tr('docsets.unknownVersion')} · {trn('symbols.count', d.entries)}{d.removable ? '' : ` · ${tr('docsets.managedByZeal')}`}{d.source ? ` · ${hostOf(d.source)}` : ''}</span>
              {#if newerElsewhere}<span class="meta">{tr('docsets.newerElsewhere', { version: entry?.version ?? '' })}</span>{/if}
              {#if errors[d.id]}<span class="rowerr">{errors[d.id]}</span>{/if}
              {#if upd}{@render scanNote(upd.name)}{/if}
              {#if d.source}{@render scanNote(d.source)}{/if}
              {#if upd && transferErrors[upd.name]}<span class="rowerr">{transferErrors[upd.name]}</span>{/if}
              {#if d.source && transferErrors[d.source]}<span class="rowerr">{transferErrors[d.source]}</span>{/if}
            </div>
            {#if upd}
              {@const pct = percent(upd.name)}
              <button class="install" disabled={!!transfers[upd.name]} onclick={() => update(upd)}>
                {transfers[upd.name] ? (pct === null ? tr('docsets.updating') : `${pct} %`) : tr('docsets.updateTo', { version: upd.version })}
              </button>
            {/if}
            {#if d.source && customUpdates[d.id]}
              {@const pct = percent(d.source)}
              <button class="install" disabled={!!transfers[d.source]} onclick={() => updateCustom(d)}>
                {transfers[d.source] ? (pct === null ? tr('docsets.updating') : `${pct} %`) : tr('docsets.updateTo', { version: customUpdates[d.id] })}
              </button>
            {/if}
            {#if d.removable}
              <button class="install danger" class:armed={confirming === d.id} disabled={removing === d.id || (!!upd && !!transfers[upd.name]) || (!!d.source && !!transfers[d.source])}
                      onclick={() => uninstall(d)} onblur={() => confirming === d.id && (confirming = null)}>
                {removing === d.id ? tr('docsets.removing') : confirming === d.id ? tr('docsets.sure') : tr('docsets.uninstall')}
              </button>
            {/if}
          </li>
        {:else}
          <li class="none">{tr('docsets.noneInstalled')}</li>
        {/each}
      </ul>
    {:else if view === 'url'}
      <div class="url-form">
        <p class="count">{tr('docsets.url.hint')}</p>
        <label for="docset-url"><strong>{tr('docsets.url.label')}</strong></label>
        <input id="docset-url" bind:value={urlInput} placeholder={tr('docsets.url.placeholder')} autocomplete="off" spellcheck="false" />
        <label class="trust">
          <input type="checkbox" bind:checked={trusted} />
          <span>{tr('docsets.url.trust')}<small>{tr('docsets.url.warning')}</small></span>
        </label>
        <div class="actions">
          <button class="install" disabled={!canInstallURL} onclick={installURL}>
            {transfers[urlKey] ? (percent(urlKey) === null ? tr('docsets.installing') : `${percent(urlKey)} %`) : tr('docsets.install')}
          </button>
        </div>
        {#if transfers[urlKey]}
          {@const pct = percent(urlKey)}
          <div class="bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow={pct ?? undefined}>
            <div class="fill" class:indeterminate={pct === null} style={pct === null ? '' : `width:${pct}%`}></div>
          </div>
        {/if}
        {@render scanNote(urlKey)}
        {#if transferErrors[urlKey]}<p class="rowerr" role="alert">{transferErrors[urlKey]}</p>{/if}
      </div>
    {:else}
    <input id="catalog-filter" bind:this={filterInput} bind:value={filter} placeholder={tr('docsets.filterPlaceholder')}
           aria-label={tr('docsets.filterLabel')} autocomplete="off" spellcheck="false" />

    {#if loading}
      <p class="note">{tr('docsets.loadingCatalog')}</p>
    {:else if loadError}
      <div class="note err">
        <strong>{tr('docsets.loadFailed')}</strong>
        <span>{loadError}</span>
        <button onclick={load}>{tr('docsets.retry')}</button>
      </div>
    {:else}
      <p class="count">
        {matches.length > MAX_ROWS
          ? tr('docsets.matchCountTruncated', { matches: matches.length, total: items.length, max: MAX_ROWS })
          : tr('docsets.matchCount', { matches: matches.length, total: items.length })}
      </p>
      <ul>
        {#each shown as item (item.name)}
          {@const pct = percent(item.name)}
          <li>
            <div class="info">
              <span class="title">{item.title}</span>
              <span class="meta">{item.name}{item.version ? ` · ${item.version}` : ''} · {formatSize(item.size)}</span>
              {#if transfers[item.name]}
                <div class="bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow={pct ?? undefined}>
                  <div class="fill" class:indeterminate={pct === null} style={pct === null ? '' : `width:${pct}%`}></div>
                </div>
              {/if}
              {@render scanNote(item.name)}
              {#if transferErrors[item.name]}<span class="rowerr">{transferErrors[item.name]}</span>{/if}
            </div>
            {#if item.updatable}
              <button class="install" disabled={!!transfers[item.name]} onclick={() => update(item)}
                      title={tr('docsets.installedVersion', { version: item.installedVersion })}>
                {transfers[item.name] ? (pct === null ? tr('docsets.updating') : `${pct} %`) : tr('docsets.update')}
              </button>
            {:else if item.installed}
              <span class="state">{tr('docsets.installedState')}</span>
            {:else}
              <button class="install" disabled={!!transfers[item.name]} onclick={() => install(item)}>
                {transfers[item.name] ? (pct === null ? tr('docsets.installing') : `${pct} %`) : tr('docsets.install')}
              </button>
            {/if}
          </li>
        {:else}
          <li class="none">{tr('docsets.noMatch', { filter: filter.trim() })}</li>
        {/each}
      </ul>
    {/if}
    {/if}
</div>

<style>
  .docsets-tab { display: flex; flex-direction: column; gap: 10px; min-height: 0; flex: 1; }
  input { height: 38px; padding: 0 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--win); outline: 0; user-select: text; }
  input:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .count, .note { margin: 0; font-size: 12px; color: var(--muted); }
  .note { padding: 24px 0; text-align: center; display: grid; gap: 6px; justify-items: center; }
  .note.err { color: var(--fg); user-select: text; }
  ul { list-style: none; margin: 0; padding: 0; overflow-y: auto; min-height: 0; border-top: 1px solid var(--line); }
  li { display: flex; align-items: center; gap: 12px; padding: 10px 4px; border-bottom: 1px solid var(--line); }
  li.none { justify-content: center; color: var(--muted); }
  .info { flex: 1; min-width: 0; display: grid; gap: 2px; }
  .title { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .meta { font: 11.5px var(--font-code); color: var(--muted); }
  .rowerr { font-size: 12px; color: #d4493a; overflow-wrap: anywhere; user-select: text; }
  .state { font-size: 12px; color: var(--muted); padding: 0 10px; }
  button.install, .note button { padding: 5px 14px; border: 1px solid var(--accent); border-radius: 6px; background: var(--accent-soft); color: var(--accent); font-weight: 500; min-width: 84px; }
  button.install:hover:not(:disabled), .note button:hover { background: var(--accent); color: var(--win); }
  button.install:disabled { opacity: .7; cursor: progress; }
  button.install.danger { border-color: var(--line); background: transparent; color: var(--muted); }
  button.install.danger:hover:not(:disabled), button.install.danger.armed { border-color: #d4493a; background: #d4493a; color: #fff; }
  .url-form { display: grid; gap: 10px; align-content: start; overflow-y: auto; min-height: 0; }
  .url-form > .count { line-height: 1.5; }
  .trust { display: flex; gap: 10px; align-items: flex-start; }
  .trust input { height: auto; margin-top: 3px; accent-color: var(--accent); }
  .trust span { display: grid; gap: 3px; }
  .trust small { color: var(--muted); font-size: 12px; line-height: 1.45; }
  .actions { display: flex; gap: 10px; }
  .toolbar { display: flex; align-items: center; gap: 12px; }
  .toolbar .count { flex: 1; min-width: 0; }
  .views { display: flex; gap: 4px; border-bottom: 1px solid var(--line); }
  .views button { background: none; border: 0; border-bottom: 2px solid transparent; padding: 6px 12px; margin-bottom: -1px; color: var(--muted); font-weight: 500; }
  .views button:hover { color: var(--fg); }
  .views button.on { color: var(--accent); border-bottom-color: var(--accent); }
  .bar { height: 4px; border-radius: 2px; background: var(--line); overflow: hidden; margin-top: 4px; }
  .fill { height: 100%; background: var(--accent); transition: width .15s linear; }
  .fill.indeterminate { width: 35%; animation: slide 1.1s ease-in-out infinite; }
  @keyframes slide { from { margin-left: -35%; } to { margin-left: 100%; } }
  @media (prefers-reduced-motion: reduce) { .fill.indeterminate { animation: none; width: 100%; opacity: .5; } }
</style>
