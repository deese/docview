<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { Catalog, Install, RefreshCatalog, Uninstall, Update } from '../wailsjs/go/main/App.js'
  import { EventsOn } from '../wailsjs/runtime/runtime.js'
  import type { main } from '../wailsjs/go/models'

  let { docsets, onclose, oninstalled, onupdated, onremoved }: {
    docsets: main.DocsetInfo[]
    onclose: () => void
    oninstalled: () => void
    onupdated: (id: string) => void
    onremoved: (id: string) => void
  } = $props()

  let view = $state<'catalog' | 'installed'>('catalog')
  // Docset whose uninstall button was clicked once and awaits confirmation.
  let confirming = $state<string | null>(null)
  let removing = $state<string | null>(null)

  const MAX_ROWS = 200

  let items = $state<main.CatalogItem[]>([])
  let filter = $state('')
  let loading = $state(true)
  let loadError = $state('')
  // Per-docset install state, keyed by catalog name.
  let progress = $state<Record<string, { done: number; total: number }>>({})
  let errors = $state<Record<string, string>>({})
  let filterInput = $state<HTMLInputElement>()

  const needle = $derived(filter.trim().toLowerCase())
  const matches = $derived(
    items.filter((i) => !needle || `${i.title} ${i.name} ${(i.keywords ?? []).join(' ')}`.toLowerCase().includes(needle)),
  )
  const shown = $derived(matches.slice(0, MAX_ROWS))

  const formatSize = (bytes: number) =>
    bytes >= 1 << 20 ? `${(bytes / (1 << 20)).toLocaleString('es-ES', { maximumFractionDigits: 1 })} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB`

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

  async function install(item: main.CatalogItem) {
    delete errors[item.name]
    progress[item.name] = { done: 0, total: item.size }
    try {
      await Install(item.name)
      item.installed = true
      oninstalled()
    } catch (e) {
      errors[item.name] = String(e)
    } finally {
      delete progress[item.name]
    }
  }

  let checking = $state(false)
  let checkMessage = $state('')
  const updatesAvailable = $derived(items.filter((i) => i.updatable).length)

  // Forces a fresh catalog download; the cached one can be up to 24 h old.
  async function checkUpdates() {
    checking = true
    checkMessage = ''
    try {
      items = (await RefreshCatalog()) ?? []
      const n = items.filter((i) => i.updatable).length
      checkMessage = n ? `${n} actualización(es) disponible(s)` : 'Todo está al día'
    } catch (e) {
      checkMessage = `No se pudo comprobar: ${e}`
    } finally {
      checking = false
    }
  }

  async function update(item: main.CatalogItem) {
    delete errors[item.name]
    progress[item.name] = { done: 0, total: item.size }
    try {
      await Update(item.name)
      item.installedVersion = item.version
      item.updatable = false
      onupdated(item.id)
    } catch (e) {
      errors[item.name] = String(e)
    } finally {
      delete progress[item.name]
    }
  }

  // Two clicks: the first arms the button, the second deletes.
  async function uninstall(d: main.DocsetInfo) {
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

  const percent = (name: string) => {
    const p = progress[name]
    return p && p.total > 0 ? Math.min(100, Math.round((p.done / p.total) * 100)) : null
  }

  onMount(() => {
    const stop = EventsOn('install:progress', (p: { name: string; done: number; total: number }) => {
      if (progress[p.name]) progress[p.name] = { done: p.done, total: p.total > 0 ? p.total : progress[p.name].total }
    })
    load()
    return stop
  })
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && onclose()} />

<div class="backdrop" role="presentation" onclick={onclose}>
  <div class="dialog" role="dialog" aria-modal="true" aria-label="Docsets" tabindex="-1"
       onclick={(e) => e.stopPropagation()} onkeydown={() => {}}>
    <header>
      <h2>Docsets</h2>
      <button class="close" aria-label="Cerrar" onclick={onclose}>&#10005;</button>
    </header>

    <div class="views" role="tablist">
      <button role="tab" aria-selected={view === 'catalog'} class:on={view === 'catalog'} onclick={() => (view = 'catalog')}>Catálogo</button>
      <button role="tab" aria-selected={view === 'installed'} class:on={view === 'installed'} onclick={() => (view = 'installed')}>Instalados ({docsets.length})</button>
    </div>

    {#if view === 'installed'}
      <div class="toolbar">
        <button class="install" disabled={checking} onclick={checkUpdates}>{checking ? 'Comprobando…' : 'Comprobar actualizaciones'}</button>
        <span class="count">{checkMessage || (updatesAvailable ? `${updatesAvailable} actualización(es) disponible(s)` : 'Datos del catálogo en caché; comprueba para refrescar')}</span>
      </div>
      <ul>
        {#each docsets as d (d.id)}
          {@const entry = items.find((i) => i.id === d.id)}
          {@const upd = entry?.updatable ? entry : undefined}
          {@const newerElsewhere = !d.removable && entry && d.version && entry.version && entry.version !== d.version}
          <li>
            <div class="info">
              <span class="title">{d.title}</span>
              <span class="meta">{d.version || 'versión desconocida'} · {d.entries.toLocaleString('es-ES')} símbolos{d.removable ? '' : ' · gestionado por Zeal'}</span>
              {#if newerElsewhere}<span class="meta">Hay una versión más reciente ({entry?.version}); actualízala desde Zeal.</span>{/if}
              {#if errors[d.id]}<span class="rowerr">{errors[d.id]}</span>{/if}
              {#if upd && errors[upd.name]}<span class="rowerr">{errors[upd.name]}</span>{/if}
            </div>
            {#if upd}
              {@const pct = percent(upd.name)}
              <button class="install" disabled={!!progress[upd.name]} onclick={() => update(upd)}>
                {progress[upd.name] ? (pct === null ? 'Actualizando…' : `${pct} %`) : `Actualizar a ${upd.version}`}
              </button>
            {/if}
            {#if d.removable}
              <button class="install danger" class:armed={confirming === d.id} disabled={removing === d.id || (!!upd && !!progress[upd.name])}
                      onclick={() => uninstall(d)} onblur={() => confirming === d.id && (confirming = null)}>
                {removing === d.id ? 'Borrando…' : confirming === d.id ? '¿Seguro?' : 'Desinstalar'}
              </button>
            {/if}
          </li>
        {:else}
          <li class="none">No hay docsets instalados</li>
        {/each}
      </ul>
    {:else}
    <input id="catalog-filter" bind:this={filterInput} bind:value={filter} placeholder="Filtrar por nombre, p. ej. go, terraform, python"
           aria-label="Filtrar docsets" autocomplete="off" spellcheck="false" />

    {#if loading}
      <p class="note">Cargando catálogo…</p>
    {:else if loadError}
      <div class="note err">
        <strong>No se pudo cargar el catálogo</strong>
        <span>{loadError}</span>
        <button onclick={load}>Reintentar</button>
      </div>
    {:else}
      <p class="count">
        {matches.length} de {items.length} docsets{matches.length > MAX_ROWS ? ` · se muestran los primeros ${MAX_ROWS}, afina el filtro` : ''}
      </p>
      <ul>
        {#each shown as item (item.name)}
          {@const pct = percent(item.name)}
          <li>
            <div class="info">
              <span class="title">{item.title}</span>
              <span class="meta">{item.name}{item.version ? ` · ${item.version}` : ''} · {formatSize(item.size)}</span>
              {#if progress[item.name]}
                <div class="bar" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow={pct ?? undefined}>
                  <div class="fill" class:indeterminate={pct === null} style={pct === null ? '' : `width:${pct}%`}></div>
                </div>
              {/if}
              {#if errors[item.name]}<span class="rowerr">{errors[item.name]}</span>{/if}
            </div>
            {#if item.updatable}
              <button class="install" disabled={!!progress[item.name]} onclick={() => update(item)}
                      title={`Instalado: ${item.installedVersion}`}>
                {progress[item.name] ? (pct === null ? 'Actualizando…' : `${pct} %`) : 'Actualizar'}
              </button>
            {:else if item.installed}
              <span class="state">Instalado</span>
            {:else}
              <button class="install" disabled={!!progress[item.name]} onclick={() => install(item)}>
                {progress[item.name] ? (pct === null ? 'Instalando…' : `${pct} %`) : 'Instalar'}
              </button>
            {/if}
          </li>
        {:else}
          <li class="none">Ningún docset coincide con «{filter.trim()}»</li>
        {/each}
      </ul>
    {/if}
    {/if}
  </div>
</div>

<style>
  /* The single row is pinned to the window height. With an auto row it grew to
     the full list height and centered the dialog far below the viewport. */
  .backdrop { position: fixed; inset: 0; z-index: 10; display: grid; grid-template-rows: minmax(0, 1fr); place-items: center; padding: 24px; background: color-mix(in srgb, var(--bg) 70%, transparent); backdrop-filter: blur(3px); }
  .dialog { width: min(640px, 100%); max-height: min(720px, 100%); display: flex; flex-direction: column; gap: 10px; padding: 18px; background: var(--win); border: 1px solid var(--line); border-radius: 12px; box-shadow: 0 24px 60px -20px rgba(0, 0, 0, .5); }
  header { display: flex; align-items: center; justify-content: space-between; }
  h2 { margin: 0; font-size: 16px; font-weight: 600; }
  .close { background: none; border: 0; color: var(--muted); width: 28px; height: 28px; border-radius: 6px; }
  .close:hover { background: var(--line); color: var(--fg); }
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
