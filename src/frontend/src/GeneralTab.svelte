<script lang="ts">
  import { prefs, updateSettings } from './settings.svelte'

  type Flag = 'restoreSession' | 'startMinimized' | 'tray' | 'closeToTray'

  const FLAGS: { id: Flag; title: string; hint: string }[] = [
    { id: 'restoreSession', title: 'Reabrir las pestañas al iniciar', hint: 'Vuelve a abrir las páginas que tenías abiertas la última vez.' },
    { id: 'startMinimized', title: 'Iniciar minimizada', hint: 'Arranca sin mostrar la ventana. Con el icono de la bandeja activado se queda oculta en él.' },
    { id: 'tray', title: 'Mostrar un icono en la bandeja del sistema', hint: 'Clic para mostrar u ocultar la ventana; clic derecho para el menú.' },
    { id: 'closeToTray', title: 'Cerrar a la bandeja', hint: 'El botón de cerrar oculta la ventana en lugar de salir. Necesita el icono de la bandeja.' },
  ]

  let error = $state('')

  const flag = (id: Flag) => prefs.current?.general[id] ?? false

  async function setFlag(input: HTMLInputElement, id: Flag) {
    const on = input.checked
    error = ''
    try {
      await updateSettings((s) => (s.general[id] = on))
    } catch (e) {
      input.checked = !on // keep the checkbox showing what is actually saved
      error = String(e)
    }
  }

  // --- global shortcut -------------------------------------------------------

  // The name of the key part of an accelerator, or null for keys we do not accept.
  function keyName(code: string): string | null {
    if (/^Key[A-Z]$/.test(code)) return code.slice(3)
    if (/^Digit\d$/.test(code)) return code.slice(5)
    if (/^F([1-9]|1\d|2[0-4])$/.test(code)) return code
    if (code === 'Space') return 'Space'
    return null
  }

  const MODIFIER_CODES = /^(Control|Alt|Shift|Meta|OS)(Left|Right)$/

  async function saveShortcut(accelerator: string) {
    error = ''
    try {
      await updateSettings((s) => (s.general.globalShortcut = accelerator))
    } catch (e) {
      error = String(e)
    }
  }

  function captureShortcut(ev: KeyboardEvent) {
    if (ev.key === 'Tab' || MODIFIER_CODES.test(ev.code)) return // let focus move; wait for the real key
    ev.preventDefault()
    if ((ev.key === 'Backspace' || ev.key === 'Delete') && !ev.ctrlKey && !ev.altKey && !ev.shiftKey && !ev.metaKey) {
      saveShortcut('')
      return
    }
    const key = keyName(ev.code)
    const modifiers = [ev.ctrlKey && 'Ctrl', ev.altKey && 'Alt', ev.shiftKey && 'Shift', ev.metaKey && 'Super'].filter(Boolean)
    if (!key || !modifiers.length) {
      // A bare key would take over typing in every program.
      error = 'Usa al menos un modificador (Ctrl, Alt, Mayús) con una letra, un número, Espacio o una tecla F.'
      return
    }
    saveShortcut([...modifiers, key].join('+'))
  }
</script>

<div class="general">
  {#each FLAGS as f (f.id)}
    <label class="row" class:off={f.id === 'closeToTray' && !flag('tray')}>
      <input type="checkbox" checked={flag(f.id)} disabled={f.id === 'closeToTray' && !flag('tray')}
             onchange={(e) => setFlag(e.currentTarget, f.id)} />
      <span>
        <strong>{f.title}</strong>
        <small>{f.hint}</small>
      </span>
    </label>
  {/each}

  <div class="row shortcut">
    <span class="spacer"></span>
    <div>
      <label for="shortcut"><strong>Atajo global para mostrar u ocultar la ventana</strong></label>
      <small>Funciona desde cualquier programa. Haz clic en el campo y pulsa la combinación; Retroceso la quita.</small>
      <div class="field">
        <input id="shortcut" readonly placeholder="Sin atajo" value={prefs.current?.general.globalShortcut ?? ''}
               onkeydown={captureShortcut} />
        <button onclick={() => saveShortcut('')} disabled={!prefs.current?.general.globalShortcut}>Quitar</button>
      </div>
    </div>
  </div>

  {#if error}<p class="err" role="alert">{error}</p>{/if}
</div>

<style>
  .general { display: flex; flex-direction: column; gap: 14px; overflow-y: auto; min-height: 0; }
  .row { display: flex; gap: 12px; align-items: flex-start; }
  .row.off { opacity: .55; }
  .row input[type='checkbox'] { margin-top: 3px; accent-color: var(--accent); }
  .row span { display: grid; gap: 2px; }
  .spacer { width: 13px; flex: none; }
  .shortcut > div { display: grid; gap: 4px; flex: 1; }
  .field { display: flex; gap: 8px; margin-top: 4px; }
  .field input { flex: 1; height: 32px; padding: 0 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--win); outline: 0; cursor: pointer; font-family: var(--font-code); }
  .field input:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .field button { padding: 0 14px; border: 1px solid var(--line); border-radius: 7px; background: transparent; color: var(--muted); }
  .field button:hover:not(:disabled) { color: var(--fg); background: var(--line); }
  .field button:disabled { opacity: .5; }
  small { color: var(--muted); font-size: 12px; }
  .err { margin: 0; color: #d4493a; font-size: 12px; user-select: text; }
</style>
