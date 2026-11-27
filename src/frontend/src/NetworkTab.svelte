<script lang="ts">
  import { onMount } from 'svelte'
  import { ClearProxyPassword, SetProxyPassword, TestConnection } from '../bindings/docview/app'
  import { loadSettings, prefs, updateSettings } from './settings.svelte'

  type Mode = 'none' | 'system' | 'manual'

  const MODES: { id: Mode; title: string; hint: string }[] = [
    { id: 'none', title: 'Sin proxy', hint: 'Conecta directamente.' },
    {
      id: 'system',
      title: 'Proxy del sistema',
      hint: 'Usa HTTP_PROXY, HTTPS_PROXY y NO_PROXY y el proxy fijo de Windows. No admite scripts PAC (proxy.pac) ni WPAD.',
    },
    { id: 'manual', title: 'Proxy manual', hint: 'Un proxy HTTP con la dirección que indiques; la autenticación es Basic.' },
  ]

  // The form is edited freely and only saved with the button: the host, port
  // and user belong together, and a half-typed proxy must not be applied.
  let mode = $state<Mode>('system')
  let host = $state('')
  let port = $state('')
  let user = $state('')
  let password = $state('')

  let busy = $state(false)
  let error = $state('')
  let note = $state('')

  const hasPassword = $derived(!!prefs.current?.network.proxy.passwordEnc)

  onMount(() => {
    const p = prefs.current?.network.proxy
    if (!p) return
    mode = p.mode as Mode
    host = p.host
    port = p.port ? String(p.port) : ''
    user = p.user
  })

  async function run(work: () => Promise<void>) {
    busy = true
    error = ''
    note = ''
    try {
      await work()
    } catch (e) {
      error = String(e)
    } finally {
      busy = false
    }
  }

  const apply = () =>
    run(async () => {
      const portNumber = port.trim() === '' ? 0 : Number(port)
      if (!Number.isInteger(portNumber)) throw new Error('El puerto debe ser un número entero.')
      await updateSettings((s) => {
        s.network.proxy.mode = mode
        s.network.proxy.host = host.trim()
        s.network.proxy.port = portNumber
        s.network.proxy.user = user.trim()
      })
      if (password) {
        await SetProxyPassword(password)
        password = ''
        await loadSettings() // Go stored the encrypted password; do not keep a stale copy
      }
      note = 'Guardado.'
    })

  const forgetPassword = () =>
    run(async () => {
      await ClearProxyPassword()
      await loadSettings()
      note = 'Contraseña olvidada.'
    })

  const test = () =>
    run(async () => {
      const r = await TestConnection()
      note = `Conexión correcta con ${r.host} (${r.millis} ms).`
    })
</script>

<div class="network">
  <p class="hint">
    Solo afecta al catálogo y a la descarga de docsets: la documentación es local y no usa la red.
  </p>

  <fieldset class="modes" disabled={busy}>
    <legend><strong>Proxy</strong></legend>
    {#each MODES as m (m.id)}
      <label class="choice">
        <input type="radio" name="proxy-mode" checked={mode === m.id} onchange={() => (mode = m.id)} />
        <span>
          {m.title}
          <small>{m.hint}</small>
        </span>
      </label>
    {/each}
  </fieldset>

  <fieldset class="manual" disabled={busy || mode !== 'manual'}>
    <div class="grid">
      <label for="proxy-host">Servidor</label>
      <input id="proxy-host" bind:value={host} placeholder="proxy.empresa.com" autocomplete="off" spellcheck="false" />
      <label for="proxy-port">Puerto</label>
      <input id="proxy-port" class="short" bind:value={port} inputmode="numeric" placeholder="8080" autocomplete="off" />
      <label for="proxy-user">Usuario</label>
      <input id="proxy-user" bind:value={user} placeholder="(sin autenticación)" autocomplete="off" spellcheck="false" />
      <label for="proxy-password">Contraseña</label>
      <input id="proxy-password" type="password" bind:value={password} autocomplete="new-password"
             placeholder={hasPassword ? '(guardada; escribe para cambiarla)' : ''} />
    </div>
    <small>La contraseña se guarda cifrada con Windows y nunca vuelve a mostrarse.</small>
  </fieldset>

  <div class="actions">
    <button class="primary" onclick={apply} disabled={busy}>Guardar</button>
    <button onclick={test} disabled={busy}>Probar conexión</button>
    <!-- Outside the manual block on purpose: a stored secret must be deletable whatever the mode. -->
    {#if hasPassword}<button onclick={forgetPassword} disabled={busy}>Olvidar la contraseña guardada</button>{/if}
    <small>«Probar» usa lo último que guardaste.</small>
  </div>

  {#if note}<p class="note" role="status">{note}</p>{/if}
  {#if error}<p class="err" role="alert">{error}</p>{/if}
</div>

<style>
  .network { display: flex; flex-direction: column; gap: 14px; overflow-y: auto; min-height: 0; padding-right: 4px; }
  .hint, small { color: var(--muted); font-size: 12px; margin: 0; }
  fieldset { border: 0; margin: 0; padding: 0; min-width: 0; }
  fieldset:disabled { opacity: .55; }
  .modes { display: grid; gap: 8px; }
  .modes legend { padding: 0; margin-bottom: 4px; }
  .choice { display: flex; gap: 10px; align-items: flex-start; }
  .choice input { margin-top: 3px; accent-color: var(--accent); }
  .choice span { display: grid; gap: 2px; }
  .manual { display: grid; gap: 8px; padding-left: 24px; }
  .grid { display: grid; grid-template-columns: 90px 1fr; gap: 8px 10px; align-items: center; }
  .grid label { color: var(--muted); }
  input:not([type='radio']) { height: 32px; padding: 0 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--win); outline: 0; user-select: text; min-width: 0; }
  input.short { max-width: 110px; }
  input:not([type='radio']):focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  button { padding: 0 14px; height: 32px; border: 1px solid var(--line); border-radius: 7px; background: transparent; color: var(--muted); white-space: nowrap; }
  button:hover:not(:disabled) { color: var(--fg); background: var(--line); }
  button:disabled { opacity: .5; }
  .actions { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
  .primary { border-color: var(--accent); color: var(--accent); background: var(--accent-soft); }
  .note { margin: 0; color: var(--accent); font-size: 12.5px; }
  .err { margin: 0; color: #d4493a; font-size: 12px; user-select: text; overflow-wrap: anywhere; }
</style>
