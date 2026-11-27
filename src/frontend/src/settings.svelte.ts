// The user's preferences, kept in sync with the settings file that Go owns.
import { Settings as FetchSettings, SaveSettings } from '../bindings/docview/app'
import type { Settings } from '../bindings/docview/internal/settings/models'

export type SettingsTab = 'docsets' | 'general' | 'fonts' | 'network'

// null until the first load. Mutate through updateSettings, never directly.
export const prefs = $state<{ current: Settings | null }>({ current: null })

export async function loadSettings(): Promise<void> {
  prefs.current = await FetchSettings()
}

// Applies a change to a copy and saves it. The live value only changes once Go
// has written the file, so a failed save leaves the interface showing the real
// state; the error is thrown for the caller to display.
export async function updateSettings(change: (draft: Settings) => void): Promise<void> {
  if (!prefs.current) return
  const draft = $state.snapshot(prefs.current) as Settings
  change(draft)
  await SaveSettings(draft)
  prefs.current = draft
}
