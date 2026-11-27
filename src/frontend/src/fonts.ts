import type { Settings } from '../bindings/docview/internal/settings/models'

export type FontNames = { body: string; code: string }

// The fonts to force on one docset's pages. A docset's own choice wins over the
// default; an empty name means "leave the font the docset asks for".
export function resolveFonts(settings: Settings | null, docsetId: string | undefined): FontNames {
  const fallback = settings?.fonts.default
  const own = docsetId ? settings?.fonts.perDocset?.[docsetId] : undefined
  return { body: own?.body || fallback?.body || '', code: own?.code || fallback?.code || '' }
}

type LocalFontData = { family: string }

// Font families installed on this machine, from the Local Font Access API.
// Returns [] when it is unavailable or denied: a name can still be typed.
export async function installedFonts(): Promise<string[]> {
  const query = (window as unknown as { queryLocalFonts?: () => Promise<LocalFontData[]> }).queryLocalFonts
  if (!query) return []
  try {
    const faces = await query.call(window)
    return [...new Set(faces.map((face) => face.family))].sort((a, b) => a.localeCompare(b))
  } catch {
    return []
  }
}
