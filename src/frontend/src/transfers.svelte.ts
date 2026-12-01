// Downloads in flight (installs and updates). This state lives outside the
// catalog dialog on purpose: the backend keeps downloading when the dialog is
// closed, so the progress must survive it and stay visible elsewhere.
import { Install, InstallFromURL, Update, UpdateFromSource } from '../bindings/docview/app'
import { onEvent } from './events'
import type { CatalogItem, DocsetInfo } from '../bindings/docview/models'

// scan is the seconds a web gateway has been scanning the download, 0 when it is not.
export type Transfer = { title: string; kind: 'install' | 'update'; done: number; total: number; scan: number }

// Keyed by catalog name, or by URL for docsets that come from one. Mutate these objects, never reassign them.
export const transfers = $state<Record<string, Transfer>>({})
export const transferErrors = $state<Record<string, string>>({})
// Incremented whenever a transfer ends, so open views know to reload.
export const finished = $state({ count: 0 })

// Subscribes to the backend progress events; returns the unsubscribe function.
export function listenTransfers(): () => void {
  return onEvent('install:progress', (p: { name: string; done: number; total: number; scan?: number }) => {
    const t = transfers[p.name]
    if (!t) return
    t.scan = p.scan ?? 0
    if (t.scan > 0) return // a scan report carries no byte counts
    t.done = p.done
    if (p.total > 0) t.total = p.total
  })
}

async function run(
  kind: Transfer['kind'],
  key: string,
  title: string,
  size: number,
  call: () => Promise<unknown>,
  onDone: () => void | Promise<void>,
) {
  if (transfers[key]) return
  delete transferErrors[key]
  transfers[key] = { title, kind, done: 0, total: size, scan: 0 }
  try {
    await call()
    try {
      await onDone() // refresh the rest of the app while the entry is still shown
    } catch {
      // The download itself succeeded; a failed refresh must not read as an install error.
    }
  } catch (e) {
    transferErrors[key] = String(e)
  } finally {
    delete transfers[key]
    finished.count++
  }
}

export const runInstall = (item: CatalogItem, onDone: () => void | Promise<void>) =>
  run('install', item.name, item.title, item.size, () => Install(item.name), onDone)

export const runUpdate = (item: CatalogItem, onDone: () => void | Promise<void>) =>
  run('update', item.name, item.title, item.size, () => Update(item.name), onDone)

// The size is unknown until the download starts; the backend reports it then.
export const runInstallURL = (url: string, onDone: () => void | Promise<void>) =>
  run('install', url, nameInURL(url), 0, () => InstallFromURL(url), onDone)

export const runUpdateSource = (d: DocsetInfo, onDone: () => void | Promise<void>) =>
  run('update', d.source, d.title, 0, () => UpdateFromSource(d.id), onDone)

// What to call a download in the status bar before the docset's own name is known.
export function nameInURL(url: string): string {
  try {
    const u = new URL(url)
    return decodeURIComponent(u.pathname.split('/').filter(Boolean).pop() ?? '') || u.hostname
  } catch {
    return url
  }
}

// Percentage of one transfer, or null while the total size is unknown.
export function percent(name: string): number | null {
  const t = transfers[name]
  return t && t.total > 0 ? Math.min(100, Math.round((t.done / t.total) * 100)) : null
}
