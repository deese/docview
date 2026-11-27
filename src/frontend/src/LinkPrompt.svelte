<script lang="ts">
  import { OpenExternalAs } from '../bindings/docview/app'
  import { tr } from './i18n.svelte'
  import { loadSettings } from './settings.svelte'

  let { url, onclose }: { url: string; onclose: () => void } = $props()

  let remember = $state(false)
  let error = $state('')
  let busy = $state(false)

  async function open(handler: 'browser' | 'docview') {
    busy = true
    error = ''
    try {
      await OpenExternalAs(url, handler, remember)
      if (remember) await loadSettings() // Go saved the choice itself
      onclose()
    } catch (e) {
      error = String(e)
    } finally {
      busy = false
    }
  }
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && onclose()} />

<div class="backdrop" role="presentation" onclick={onclose}>
  <div class="dialog" role="alertdialog" aria-modal="true" aria-label={tr('link.title')} tabindex="-1"
       onclick={(e) => e.stopPropagation()} onkeydown={() => {}}>
    <h2>{tr('link.title')}</h2>
    <p class="url" title={url}>{url}</p>
    <label class="remember">
      <input type="checkbox" bind:checked={remember} />
      {tr('link.remember')}
    </label>
    {#if error}<p class="err" role="alert">{error}</p>{/if}
    <div class="buttons">
      <button class="primary" onclick={() => open('browser')} disabled={busy}>{tr('link.browser')}</button>
      <button onclick={() => open('docview')} disabled={busy}>{tr('link.docview')}</button>
      <button onclick={onclose} disabled={busy}>{tr('common.cancel')}</button>
    </div>
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; z-index: 20; display: grid; place-items: center; padding: 24px; background: color-mix(in srgb, var(--bg) 70%, transparent); backdrop-filter: blur(3px); }
  .dialog { width: min(520px, 100%); display: flex; flex-direction: column; gap: 12px; padding: 18px; background: var(--win); border: 1px solid var(--line); border-radius: 12px; box-shadow: 0 24px 60px -20px rgba(0, 0, 0, .5); }
  h2 { margin: 0; font-size: 16px; font-weight: 600; }
  .url { margin: 0; padding: 8px 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--panel); font: 12.5px var(--font-code); overflow-wrap: anywhere; user-select: text; max-height: 6.5em; overflow-y: auto; }
  .remember { display: flex; gap: 8px; align-items: center; color: var(--muted); }
  .remember input { accent-color: var(--accent); }
  .buttons { display: flex; gap: 8px; flex-wrap: wrap; }
  .buttons button { padding: 0 14px; height: 32px; border: 1px solid var(--line); border-radius: 7px; background: transparent; color: var(--muted); }
  .buttons button:hover:not(:disabled) { color: var(--fg); background: var(--line); }
  .buttons button:disabled { opacity: .5; }
  .buttons .primary { border-color: var(--accent); color: var(--accent); background: var(--accent-soft); }
  .err { margin: 0; color: #d4493a; font-size: 12px; user-select: text; }
</style>
