import { Events } from '@wailsio/runtime'

// Subscribes to a backend event and passes its payload (event.data in Wails v3)
// to the handler. Returns the function that unsubscribes.
export function onEvent<T>(name: string, handler: (data: T) => void): () => void {
  return Events.On(name, (event) => handler(event.data as T))
}
