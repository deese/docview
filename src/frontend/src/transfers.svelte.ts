// Downloads in flight (installs and updates). This state lives outside the
// catalog dialog on purpose: the backend keeps downloading when the dialog is
// closed, so the progress must survive it and stay visible elsewhere.
import { Install, Update } from '../wailsjs/go/main/App.js'
import { EventsOn } from '../wailsjs/runtime/runtime.js'
import type { main } from '../wailsjs/go/models'

export type Transfer = { title: string; kind: 'install' | 'update'; done: number; total: number }

// Keyed by catalog name. Mutate these objects, never reassign them.
export const transfers = $state<Record<string, Transfer>>({})
export const transferErrors = $state<Record<string, string>>({})
// Incremented whenever a transfer ends, so open views know to reload.
export const finished = $state({ count: 0 })

// Subscribes to the backend progress events; returns the unsubscribe function.
export function listenTransfers(): () => void {
  return EventsOn('install:progress', (p: { name: string; done: number; total: number }) => {
    const t = transfers[p.name]
    if (!t) return
    t.done = p.done
    if (p.total > 0) t.total = p.total
  })
}

async function run(
  kind: Transfer['kind'],
  item: main.CatalogItem,
  call: () => Promise<void>,
  onDone: () => void | Promise<void>,
) {
  if (transfers[item.name]) return
  delete transferErrors[item.name]
  transfers[item.name] = { title: item.title, kind, done: 0, total: item.size }
  try {
    await call()
    try {
      await onDone() // refresh the rest of the app while the entry is still shown
    } catch {
      // The download itself succeeded; a failed refresh must not read as an install error.
    }
  } catch (e) {
    transferErrors[item.name] = String(e)
  } finally {
    delete transfers[item.name]
    finished.count++
  }
}

export const runInstall = (item: main.CatalogItem, onDone: () => void | Promise<void>) =>
  run('install', item, () => Install(item.name), onDone)

export const runUpdate = (item: main.CatalogItem, onDone: () => void | Promise<void>) =>
  run('update', item, () => Update(item.name), onDone)

// Percentage of one transfer, or null while the total size is unknown.
export function percent(name: string): number | null {
  const t = transfers[name]
  return t && t.total > 0 ? Math.min(100, Math.round((t.done / t.total) * 100)) : null
}
