<script lang="ts">
  import { onMount } from 'svelte'
  import type { DocsetInfo } from '../bindings/docview/models'
  import { installedFonts } from './fonts'
  import { tr } from './i18n.svelte'
  import { prefs, updateSettings } from './settings.svelte'

  let { docsets }: { docsets: DocsetInfo[] } = $props()

  type Slot = 'body' | 'code'

  const SAMPLE_CODE = 'def get_status(id: str) -> dict:  # 0O 1lI {}[]()'

  let families = $state<string[]>([])
  let error = $state('')

  onMount(async () => {
    families = await installedFonts()
  })

  const globalFont = (slot: Slot) => prefs.current?.fonts.default[slot] ?? ''
  const docsetFont = (id: string, slot: Slot) => prefs.current?.fonts.perDocset?.[id]?.[slot] ?? ''
  const preview = (name: string, generic: string) => (name ? `"${name}", ${generic}` : generic)

  // Saves one field when the user leaves it. An empty value removes the override.
  // On error the input goes back to what is actually saved.
  async function commit(input: HTMLInputElement, docsetId: string | null, slot: Slot) {
    const value = input.value
    error = ''
    try {
      await updateSettings((s) => {
        if (docsetId === null) {
          s.fonts.default[slot] = value
        } else {
          const current = s.fonts.perDocset[docsetId] ?? { body: '', code: '' }
          s.fonts.perDocset[docsetId] = { ...current, [slot]: value }
        }
      })
    } catch (e) {
      error = String(e)
      input.value = docsetId === null ? globalFont(slot) : docsetFont(docsetId, slot)
    }
  }
</script>

<div class="fonts">
  <p class="hint">
    {tr('fonts.hint')}
    {#if !families.length}{tr('fonts.noList')}{/if}
  </p>

  <h3>{tr('fonts.all')}</h3>
  <div class="row">
    <label for="font-body">{tr('fonts.text')}</label>
    <input id="font-body" list="installed-fonts" placeholder={tr('fonts.placeholder')} autocomplete="off" spellcheck="false"
           value={globalFont('body')} onchange={(e) => commit(e.currentTarget, null, 'body')} />
  </div>
  <p class="sample" style:font-family={preview(globalFont('body'), 'sans-serif')}>{tr('fonts.sample')}</p>
  <div class="row">
    <label for="font-code">{tr('fonts.code')}</label>
    <input id="font-code" list="installed-fonts" placeholder={tr('fonts.placeholder')} autocomplete="off" spellcheck="false"
           value={globalFont('code')} onchange={(e) => commit(e.currentTarget, null, 'code')} />
  </div>
  <p class="sample code" style:font-family={preview(globalFont('code'), 'monospace')}>{SAMPLE_CODE}</p>

  <h3>{tr('fonts.perDocset')}</h3>
  <div class="table" role="table" aria-label={tr('fonts.tableLabel')}>
    <div class="head" role="row"><span>{tr('fonts.docset')}</span><span>{tr('fonts.text')}</span><span>{tr('fonts.code')}</span></div>
    {#each docsets as d (d.id)}
      <div class="line" role="row">
        <span class="title" title={d.title}>{d.title}</span>
        <input aria-label={tr('fonts.textOf', { title: d.title })} list="installed-fonts" placeholder={globalFont('body') || tr('fonts.placeholder')}
               autocomplete="off" spellcheck="false" value={docsetFont(d.id, 'body')}
               onchange={(e) => commit(e.currentTarget, d.id, 'body')} />
        <input aria-label={tr('fonts.codeOf', { title: d.title })} list="installed-fonts" placeholder={globalFont('code') || tr('fonts.placeholder')}
               autocomplete="off" spellcheck="false" value={docsetFont(d.id, 'code')}
               onchange={(e) => commit(e.currentTarget, d.id, 'code')} />
      </div>
    {:else}
      <p class="hint">{tr('fonts.noDocsets')}</p>
    {/each}
  </div>

  {#if error}<p class="err" role="alert">{error}</p>{/if}

  <datalist id="installed-fonts">
    {#each families as family (family)}<option value={family}></option>{/each}
  </datalist>
</div>

<style>
  .fonts { display: flex; flex-direction: column; gap: 8px; overflow-y: auto; min-height: 0; padding-right: 4px; }
  h3 { margin: 10px 0 0; font-size: 12px; letter-spacing: .06em; text-transform: uppercase; color: var(--muted); font-weight: 600; }
  .hint { margin: 0; color: var(--muted); font-size: 12px; }
  .row { display: grid; grid-template-columns: 70px 1fr; align-items: center; gap: 10px; }
  .row label { color: var(--muted); }
  input { height: 32px; padding: 0 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--win); outline: 0; user-select: text; min-width: 0; }
  input:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .sample { margin: 0 0 6px 80px; padding: 8px 10px; border: 1px solid var(--line); border-radius: 7px; background: var(--panel); font-size: 14px; overflow-wrap: anywhere; }
  .sample.code { font-size: 13px; }
  .table { display: grid; gap: 6px; }
  .head, .line { display: grid; grid-template-columns: minmax(120px, 1.2fr) 1fr 1fr; gap: 10px; align-items: center; }
  .head { color: var(--muted); font-size: 11.5px; padding: 0 2px; }
  .title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .err { margin: 0; color: #d4493a; font-size: 12px; user-select: text; }
</style>
