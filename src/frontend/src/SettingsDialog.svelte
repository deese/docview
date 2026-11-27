<script lang="ts">
  import type { DocsetInfo } from '../bindings/docview/models'
  import DocsetsTab from './DocsetsTab.svelte'
  import FontsTab from './FontsTab.svelte'
  import GeneralTab from './GeneralTab.svelte'
  import NetworkTab from './NetworkTab.svelte'
  import { tr, type Key } from './i18n.svelte'
  import type { SettingsTab } from './settings.svelte'

  let { docsets, initialTab, onclose, oninstalled, onupdated, onremoved, onlibrarychanged }: {
    docsets: DocsetInfo[]
    initialTab: SettingsTab
    onclose: () => void
    oninstalled: () => void
    onupdated: (id: string) => void
    onremoved: (id: string) => void
    onlibrarychanged: () => void
  } = $props()

  const TABS: { id: SettingsTab; label: Key }[] = [
    { id: 'docsets', label: 'settings.tab.docsets' },
    { id: 'general', label: 'settings.tab.general' },
    { id: 'fonts', label: 'settings.tab.fonts' },
    { id: 'network', label: 'settings.tab.network' },
  ]

  // The dialog opens on the tab that was asked for and the user can move freely afterwards.
  // svelte-ignore state_referenced_locally
  let tab = $state<SettingsTab>(initialTab)
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && onclose()} />

<div class="backdrop" role="presentation" onclick={onclose}>
  <div class="dialog" role="dialog" aria-modal="true" aria-label={tr('settings.title')} tabindex="-1"
       onclick={(e) => e.stopPropagation()} onkeydown={() => {}}>
    <header>
      <h2>{tr('settings.title')}</h2>
      <button class="close" aria-label={tr('common.close')} onclick={onclose}>&#10005;</button>
    </header>

    <div class="tabs" role="tablist">
      {#each TABS as t (t.id)}
        <button role="tab" aria-selected={tab === t.id} class:on={tab === t.id} onclick={() => (tab = t.id)}>{tr(t.label)}</button>
      {/each}
    </div>

    <div class="body">
      {#if tab === 'docsets'}
        <DocsetsTab {docsets} {oninstalled} {onupdated} {onremoved} />
      {:else if tab === 'general'}
        <GeneralTab {onlibrarychanged} />
      {:else if tab === 'fonts'}
        <FontsTab {docsets} />
      {:else if tab === 'network'}
        <NetworkTab />
      {/if}
    </div>
  </div>
</div>

<style>
  /* The single row is pinned to the window height. With an auto row it grew to
     the full list height and centered the dialog far below the viewport. */
  .backdrop { position: fixed; inset: 0; z-index: 10; display: grid; grid-template-rows: minmax(0, 1fr); place-items: center; padding: 24px; background: color-mix(in srgb, var(--bg) 70%, transparent); backdrop-filter: blur(3px); }
  .dialog { width: min(720px, 100%); height: min(640px, 100%); display: flex; flex-direction: column; gap: 10px; padding: 18px; background: var(--win); border: 1px solid var(--line); border-radius: 12px; box-shadow: 0 24px 60px -20px rgba(0, 0, 0, .5); }
  header { display: flex; align-items: center; justify-content: space-between; }
  h2 { margin: 0; font-size: 16px; font-weight: 600; }
  .close { background: none; border: 0; color: var(--muted); width: 28px; height: 28px; border-radius: 6px; }
  .close:hover { background: var(--line); color: var(--fg); }
  .tabs { display: flex; gap: 4px; border-bottom: 1px solid var(--line); }
  .tabs button { background: none; border: 0; border-bottom: 2px solid transparent; padding: 6px 14px; margin-bottom: -1px; color: var(--muted); font-weight: 500; }
  .tabs button:hover { color: var(--fg); }
  .tabs button.on { color: var(--accent); border-bottom-color: var(--accent); }
  .body { flex: 1; min-height: 0; display: flex; flex-direction: column; padding-top: 6px; }
</style>
