// Interface translations. One JSON file per language in ./locales; adding a language is
// adding a file (see locales/README.md). English is the reference: it defines which keys
// exist and it fills in anything another language has not translated yet.
import en from './locales/en.json'
import { loadJSON, saveJSON } from './storage'

export type Key = keyof typeof en
// The base of every "<base>.other" key; those come in plural forms (see trn).
type PluralBase<K> = K extends `${infer Base}.other` ? Base : never
export type PluralKey = PluralBase<Key>
type Params = Record<string, string | number>
type Messages = Record<string, string>

export const FALLBACK = 'en'
const LANGUAGE_KEY = 'docview.language'

const files = import.meta.glob<Messages>('./locales/*.json', { eager: true, import: 'default' })
const catalogs: Record<string, Messages> = {}
for (const [path, messages] of Object.entries(files)) {
  catalogs[path.replace(/^.*\/(.+)\.json$/, '$1')] = messages
}

/** The languages the interface can be shown in, English first and the rest by code. */
export const languages: { code: string; name: string }[] = Object.entries(catalogs)
  .map(([code, messages]) => ({ code, name: messages['language.name'] || code }))
  .sort((a, b) => (a.code === FALLBACK ? -1 : b.code === FALLBACK ? 1 : a.code.localeCompare(b.code)))

const known = (code: string) => code in catalogs

// The saved language is read synchronously so the first paint is already in it; the
// settings file (Go's) is the source of truth and replaces this once it has loaded.
const saved = loadJSON<string>(LANGUAGE_KEY, FALLBACK)
const current = $state({ code: known(saved) ? saved : FALLBACK })

export function setLanguage(code: string): void {
  current.code = known(code) ? code : FALLBACK
  saveJSON(LANGUAGE_KEY, current.code)
  document.documentElement.lang = current.code
}

export const language = () => current.code

const lookup = (key: string): string => catalogs[current.code]?.[key] ?? (catalogs[FALLBACK] as Messages)[key] ?? key

const fill = (text: string, params?: Params): string =>
  params ? text.replace(/\{(\w+)\}/g, (whole, name: string) => (name in params ? String(params[name]) : whole)) : text

/** Translates a key. Reads the current language, so use it in markup or in a $derived. */
export function tr(key: Key, params?: Params): string {
  return fill(lookup(key), params)
}

/** Translates a key that has plural forms (`<key>.one`, `<key>.other`, ...) for `count`. */
export function trn(key: PluralKey, count: number, params?: Params): string {
  const rule = new Intl.PluralRules(current.code).select(count)
  const text = lookup(`${key}.${rule}`)
  return fill(text === `${key}.${rule}` ? lookup(`${key}.other`) : text, { count: formatNumber(count), ...params })
}

export const formatNumber = (n: number, options?: Intl.NumberFormatOptions): string =>
  n.toLocaleString(current.code, options)
