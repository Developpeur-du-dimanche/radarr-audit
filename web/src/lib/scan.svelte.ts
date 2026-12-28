import { api, type ScanState } from './api'

class ScanStore {
  state = $state.raw<ScanState | null>(null)
  connected = $state(true)
  error = $state('')

  /** Changes when new results are available: pages reload when it does. */
  version = $derived(this.state?.lastSuccess?.id ?? 0)

  connect(): () => void {
    const source = new EventSource('/api/scan/events')
    source.onopen = () => (this.connected = true)
    source.onmessage = (event: MessageEvent<string>) => {
      this.connected = true
      this.state = JSON.parse(event.data) as ScanState
    }
    source.onerror = () => (this.connected = false) // the browser retries
    return () => source.close()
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
