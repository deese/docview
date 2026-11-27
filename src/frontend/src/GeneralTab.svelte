<script lang="ts">
  import { onMount } from 'svelte'
  import { ChangeDocsetsDir, DefaultDocsetsDir, DocsetsDir, PickFolder } from '../bindings/docview/app'
  import { onEvent } from './events'
  import { loadSettings, prefs, updateSettings } from './settings.svelte'

  let { onlibrarychanged }: { onlibrarychanged: () => void } = $props()

  type Flag = 'restoreSession' | 'startMinimized' | 'tray' | 'closeToTray'

  const FLAGS: { id: Flag; title: string; hint: string }[] = [
    { id: 'restoreSession', title: 'Reabrir las pestañas al iniciar', hint: 'Vuelve a abrir las páginas que tenías abiertas la última vez.' },
    { id: 'startMinimized', title: 'Iniciar minimizada', hint: 'Arranca sin mostrar la ventana. Con el icono de la bandeja activado se queda oculta en él.' },
    { id: 'tray', title: 'Mostrar un icono en la bandeja del sistema', hint: 'Clic para mostrar u ocultar la ventana; clic derecho para el menú.' },
    { id: 'closeToTray', title: 'Cerrar a la bandeja', hint: 'El botón de cerrar oculta la ventana en lugar de salir. Necesita el icono de la bandeja.' },
  ]

  const LINK_MODES: { id: 'ask' | 'browser' | 'docview'; title: string }[] = [
    { id: 'ask', title: 'Preguntar cada vez' },
    { id: 'browser', title: 'Abrir en el navegador del sistema' },
    { id: 'docview', title: 'Abrir en una ventana de docview' },
  ]

  let error = $state('')

  async function setLinkMode(mode: 'ask' | 'browser' | 'docview') {
    error = ''
    try {
      await updateSettings((s) => (s.links.mode = mode))
    } catch (e) {
      error = String(e)
    }
  }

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

  // --- docsets folder --------------------------------------------------------

  let library = $state('')
  let defaultLibrary = $state('')
  // The folder the user picked and has not confirmed yet; '' stands for the default one.
  let picked = $state<string | null>(null)
  let working = $state(false)
  let progress = $state('')

  onMount(() => {
    DocsetsDir().then((dir) => (library = dir))
    DefaultDocsetsDir().then((dir) => (defaultLibrary = dir))
    return onEvent<{ done: number; total: number; name: string }>('library:move', (p) => {
      progress = p.name ? `Moviendo ${p.name} (${p.done + 1} de ${p.total})…` : ''
    })
  })

  async function chooseFolder() {
    error = ''
    try {
      const dir = await PickFolder('Elige la carpeta de docsets')
      if (dir) picked = dir
    } catch (e) {
      error = String(e)
    }
  }

  async function applyFolder(dir: string, move: boolean) {
    working = true
    error = ''
    progress = ''
    try {
      await ChangeDocsetsDir(dir, move)
      library = await DocsetsDir()
      picked = null
      await loadSettings() // Go saved the new folder itself
      onlibrarychanged()
    } catch (e) {
      error = String(e)
    } finally {
      working = false
      progress = ''
    }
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

  <div class="row shortcut">
    <span class="spacer"></span>
    <div>
      <label for="library"><strong>Carpeta de docsets</strong></label>
      <small>Donde se instalan y desde donde se leen los docsets.</small>
      <div class="field">
        <input id="library" class="path" readonly value={library} title={library} />
        <button onclick={chooseFolder} disabled={working}>Cambiar…</button>
        {#if defaultLibrary && library !== defaultLibrary}
          <button onclick={() => (picked = '')} disabled={working}>Predeterminada</button>
        {/if}
      </div>
      {#if picked !== null}
        <div class="confirm" role="group" aria-label="Confirmar cambio de carpeta">
          <p>{picked === '' ? `Volver a la carpeta predeterminada: ${defaultLibrary}` : `Nueva carpeta: ${picked}`}</p>
          <div class="buttons">
            <button class="primary" onclick={() => applyFolder(picked ?? '', true)} disabled={working}>Mover los docsets y usarla</button>
            <button onclick={() => applyFolder(picked ?? '', false)} disabled={working}>Usarla sin mover</button>
            <button onclick={() => (picked = null)} disabled={working}>Cancelar</button>
          </div>
          <small>«Sin mover» deja los docsets actuales donde están y docview dejará de verlos. Mover puede tardar si la carpeta nueva está en otro disco.</small>
          {#if progress}<p class="progress" role="status">{progress}</p>{/if}
        </div>
      {/if}
    </div>
  </div>

  <fieldset class="links">
    <legend><strong>Enlaces a otras webs</strong></legend>
    <small>Qué hacer al pulsar, en una página de documentación, un enlace que lleva fuera de ella.</small>
    {#each LINK_MODES as m (m.id)}
      <label class="choice">
        <input type="radio" name="link-mode" checked={prefs.current?.links.mode === m.id} onchange={() => setLinkMode(m.id)} />
        {m.title}
      </label>
    {/each}
  </fieldset>

  {#if error}<p class="err" role="alert">{error}</p>{/if}
</div>

<style>
  .general { display: flex; flex-direction: column; gap: 14px; overflow-y: auto; min-height: 0; }
  .row { display: flex; gap: 12px; align-items: flex-start; }
  .row.off { opacity: .55; }
  .row input[type='checkbox'] { margin-top: 3px; accent-color: var(--accent); }
  .row span { display: grid; gap: 2px; }
  .spacer { width: 13px; flex: none; }
  .shortcut > div { display: grid; gap: 4px; flex: 1; min-width: 0; }
  .field { display: flex; gap: 8px; margin-top: 4px; }
  .field input { flex: 1; min-width: 0; height: 32px; padding: 0 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--win); outline: 0; cursor: pointer; font-family: var(--font-code); }
  .field input.path { cursor: default; font-size: 12px; text-overflow: ellipsis; user-select: text; }
  .field input:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .field button, .buttons button { padding: 0 14px; height: 32px; border: 1px solid var(--line); border-radius: 7px; background: transparent; color: var(--muted); white-space: nowrap; }
  .field button:hover:not(:disabled), .buttons button:hover:not(:disabled) { color: var(--fg); background: var(--line); }
  .field button:disabled, .buttons button:disabled { opacity: .5; }
  .confirm { display: grid; gap: 8px; margin-top: 6px; padding: 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--panel); }
  .confirm p { margin: 0; overflow-wrap: anywhere; user-select: text; }
  .buttons { display: flex; gap: 8px; flex-wrap: wrap; }
  .buttons .primary { border-color: var(--accent); color: var(--accent); background: var(--accent-soft); }
  .progress { color: var(--accent); }
  .links { border: 0; margin: 0; padding: 0 0 0 25px; display: grid; gap: 6px; }
  .links legend { padding: 0; margin-bottom: 2px; }
  .choice { display: flex; gap: 8px; align-items: center; }
  .choice input { accent-color: var(--accent); }
  small { color: var(--muted); font-size: 12px; }
  .err { margin: 0; color: #d4493a; font-size: 12px; user-select: text; }
</style>
