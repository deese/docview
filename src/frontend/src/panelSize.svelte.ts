import { loadJSON, saveJSON } from './storage'

type Options = {
  /** localStorage key the width is remembered under. */
  key: string
  min: number
  max: number
  fallback: number
  /** Pixels moved by one arrow key press. */
  step: number
  /** The arrow key that makes the panel wider. */
  growKey: 'ArrowLeft' | 'ArrowRight'
  /** The element the panel lives in; its bounds define where a drag is measured from. */
  container: () => HTMLElement | undefined
  /** How wide the panel is when its handle is at clientX. */
  widthAt: (clientX: number, bounds: DOMRect) => number
  /** The most the panel may take right now, so the rest of the layout keeps its room. */
  room: (container: HTMLElement) => number
}

// The width of a side panel that the user can drag, with the handle's behavior:
// pointer capture (so a drag keeps working over the documentation frame, which
// would otherwise swallow the mouse events), arrow keys, reset, and a width that
// is remembered between sessions.
export class PanelSize {
  width = $state(0)
  resizing = $state(false)
  readonly #o: Options

  constructor(options: Options) {
    this.#o = options
    const saved = Number(loadJSON<number>(options.key, options.fallback))
    this.width = this.#clamp(Number.isFinite(saved) ? saved : options.fallback, options.max)
  }

  get min(): number {
    return this.#o.min
  }

  get max(): number {
    return this.#o.max
  }

  #clamp(width: number, max: number): number {
    return Math.round(Math.min(max, Math.max(this.#o.min, width)))
  }

  #limit(): number {
    const el = this.#o.container()
    return el ? Math.min(this.#o.max, Math.max(this.#o.min, this.#o.room(el))) : this.#o.max
  }

  #set(width: number) {
    this.width = this.#clamp(width, this.#limit())
    saveJSON(this.#o.key, this.width)
  }

  start = (ev: PointerEvent) => {
    ;(ev.currentTarget as HTMLElement).setPointerCapture(ev.pointerId)
    this.resizing = true
    ev.preventDefault()
  }

  move = (ev: PointerEvent) => {
    const el = this.#o.container()
    if (!this.resizing || !el) return
    this.#set(this.#o.widthAt(ev.clientX, el.getBoundingClientRect()))
  }

  end = () => {
    this.resizing = false
  }

  key = (ev: KeyboardEvent) => {
    if (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight') return
    ev.preventDefault()
    this.#set(this.width + (ev.key === this.#o.growKey ? this.#o.step : -this.#o.step))
  }

  reset = () => this.#set(this.#o.fallback)
}
