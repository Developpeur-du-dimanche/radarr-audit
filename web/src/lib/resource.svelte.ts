/** Loads data and exposes its state. Call load() from an $effect. */
export class Resource<T> {
  data = $state.raw<T | null>(null)
  error = $state<Error | null>(null)
  loading = $state(true)
  #controller: AbortController | null = null

  /** Returns a cleanup function. Previous data stays visible meanwhile. */
  load(fetcher: (signal: AbortSignal) => Promise<T>): () => void {
    this.#controller?.abort() // a late answer must not replace a newer one
    const controller = new AbortController()
    this.#controller = controller
    this.loading = true
    fetcher(controller.signal).then(
      (data) => {
        if (controller.signal.aborted) return
        this.data = data
        this.error = null
        this.loading = false
      },
      (error: Error) => {
        if (controller.signal.aborted) return
        this.error = error
        this.loading = false
      },
    )
    return () => controller.abort()
  }
}
