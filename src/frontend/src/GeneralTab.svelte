<script lang="ts">
  import { prefs, updateSettings } from './settings.svelte'

  let error = $state('')

  async function setRestoreSession(input: HTMLInputElement) {
    const on = input.checked
    error = ''
    try {
      await updateSettings((s) => (s.general.restoreSession = on))
    } catch (e) {
      input.checked = !on // keep the checkbox showing what is actually saved
      error = String(e)
    }
  }
</script>

<div class="general">
  <label class="row">
    <input type="checkbox" checked={prefs.current?.general.restoreSession ?? true}
           onchange={(e) => setRestoreSession(e.currentTarget)} />
    <span>
      <strong>Reabrir las pestañas al iniciar</strong>
      <small>Vuelve a abrir las páginas que tenías abiertas la última vez.</small>
    </span>
  </label>
  {#if error}<p class="err" role="alert">{error}</p>{/if}
</div>

<style>
  .general { display: flex; flex-direction: column; gap: 14px; overflow-y: auto; min-height: 0; }
  .row { display: flex; gap: 12px; align-items: flex-start; }
  .row input { margin-top: 3px; accent-color: var(--accent); }
  .row span { display: grid; gap: 2px; }
  small { color: var(--muted); font-size: 12px; }
  .err { margin: 0; color: #d4493a; font-size: 12px; user-select: text; }
</style>
