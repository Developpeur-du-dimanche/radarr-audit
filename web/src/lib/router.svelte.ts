class Router {
  path = $state(location.pathname)
  search = $state(location.search)

  constructor() {
    addEventListener('popstate', () => this.#sync())
  }

  go(url: string, replace = false) {
    history[replace ? 'replaceState' : 'pushState'](null, '', url)
    const samePage = location.pathname === this.path
    this.#sync()
    if (!samePage) scrollTo(0, 0)
  }

  #sync() {
    this.path = location.pathname
    this.search = location.search
  }
}

export const router = new Router()

/** Turns clicks on internal links into navigation without a page load. */
export function interceptLinks(event: MouseEvent) {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
  const link = (event.target as Element).closest('a')
  if (!link || link.target || link.origin !== location.origin || link.pathname.startsWith('/api/')) return
  if (link.hash) return
  event.preventDefault()
  router.go(link.pathname + link.search)
}
