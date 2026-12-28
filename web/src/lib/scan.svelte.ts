import { api, type ScanState } from './api'

class ScanStore {
  state = $state.raw<ScanState | null>(null)
  connected = $state(true)
  error = $state('')

  /** Changes when a scan or a download ends: pages reload when it does. */
  version = $derived(`${this.state?.lastSuccess?.id ?? 0}/${Object.keys(this.state?.activity.movies ?? {}).join()}`)

  /** Changes with each step of a download. */
  revision = $derived(this.state?.activity.revision ?? 0)
  /** Running downloads, by movie id. */
  downloads = $derived(this.state?.activity.movies ?? {})

  /**
   * Browsers allow 6 connections per server, shared by every tab, and a page
   * that was left may keep its own. So the stream only lives while visible:
   * otherwise a few tabs are enough to block every request.
   */
  connect(): () => void {
    let source: EventSource | null = null
    const close = () => {
      source?.close()
      source = null
    }
    const update = () => {
      if (document.visibilityState === 'hidden') return close()
      if (source) return
      source = new EventSource('/api/scan/events')
      source.onopen = () => (this.connected = true)
      source.onmessage = (event: MessageEvent<string>) => {
        this.connected = true
        this.state = JSON.parse(event.data) as ScanState
      }
      source.onerror = () => (this.connected = false) // the browser retries
    }
    update()
    document.addEventListener('visibilitychange', update)
    addEventListener('pagehide', close)
    addEventListener('pageshow', update)
    return () => {
      close()
      document.removeEventListener('visibilitychange', update)
      removeEventListener('pagehide', close)
      removeEventListener('pageshow', update)
    }
  }

  async start() {
    this.error = ''
    try {
      const current = await api.startScan()
      if (this.state) this.state = { ...this.state, current }
    } catch (error) {
      this.error = (error as Error).message
    }
  }
}

export const scan = new ScanStore()
