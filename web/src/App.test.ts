import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import type { Movie, MovieDetail, ScanState, Summary } from './lib/api'
import { router } from './lib/router.svelte'
import { scan } from './lib/scan.svelte'

const lastScan = { id: 1, startedAt: '2025-06-01T10:00:00Z', finishedAt: '2025-06-01T10:01:00Z', movies: 1, movieFiles: 1, historyEvents: 0 }
const movie: Movie = {
  id: 2, title: 'Nuit Sans Lune', year: 2018, profile: 'HD FR', verdict: 'REDOWNLOAD', history: 'NEVER', redownloads: 0,
  lastRedownloadAt: null,
  findings: [{ rule: 'missing_french', label: 'Piste française absente', severity: 'critical', status: 'triggered', observed: 'pistes : eng', expected: 'au moins une piste française' }],
  file: { quality: 'WEBDL-1080p', codec: 'H.264', width: 1920, height: 1080, sizeBytes: 4.1e9, customFormatScore: null, addedAt: '2025-06-01T10:00:00Z' },
}
const detail: MovieDetail = {
  ...movie, originalTitle: '', originalLanguage: 'English', runtimeMinutes: 98, monitored: true, tags: ['vo'], genres: [], rootFolder: '/movies', radarrUrl: 'https://radarr.example/movie/1',
  allFindings: [...movie.findings, { rule: 'truncated', label: 'Fichier tronqué', severity: 'critical', status: 'not_evaluable', note: 'durée officielle inconnue' }],
  fileDetails: { relativePath: 'a.mkv', sceneName: '', releaseGroup: '', edition: '', languages: [], customFormats: [], mediaInfo: null },
  redownloadList: [], attempts: [], replacedUnknownFile: false, timeline: [],
}
const summary: Summary = {
  lastScan, movies: 1, sizeBytes: 4.1e9, verdicts: [{ value: 'REDOWNLOAD', count: 1 }], history: [{ value: 'NEVER', count: 1 }],
  rules: [{ rule: 'missing_french', label: 'Piste française absente', severity: 'critical', count: 1 }],
  facets: {
    profile: [{ value: 'HD FR', count: 1 }], audio: [{ value: 'fra', count: 1 }], tag: [{ value: '', count: 1 }],
    group: Array.from({ length: 20 }, (_, i) => ({ value: `GRP${i}`, count: 1 })),
  },
}

let responses: Record<string, unknown>
let calls: string[]
let source: { onmessage?: (e: { data: string }) => void; onerror?: () => void; close: () => void }

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status })
}

beforeEach(() => {
  calls = []
  responses = { '/api/summary': summary, '/api/movies': { total: 1, page: 1, pageSize: 50, items: [movie] }, '/api/movies/2': detail }
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    calls.push(`${init?.method ?? 'GET'} ${url}`)
    const body = responses[url.split('?')[0]!]
    return body ? json(body) : json({ error: 'panne simulée' }, 500)
  })
  vi.stubGlobal('EventSource', class { constructor() { source = this as never } close() {} })
  vi.stubGlobal('scrollTo', () => {})
  scan.state = null
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function open(url: string) {
  router.go(url)
  render(App)
}
const emit = (state: ScanState) => source.onmessage?.({ data: JSON.stringify(state) })

describe('dashboard', () => {
  it('links each figure to the filtered list', async () => {
    open('/')
    const tile = await screen.findByRole('link', { name: /À retélécharger/ })
    expect(tile.getAttribute('href')).toBe('/bibliotheque?verdict=REDOWNLOAD')
    await fireEvent.click(tile)
    expect(await screen.findByRole('link', { name: 'Nuit Sans Lune' })).toBeTruthy()
    expect(calls).toContain('GET /api/movies?verdict=REDOWNLOAD')
  })
  it('explains what to do before the first scan', async () => {
    responses['/api/summary'] = { ...summary, lastScan: null }
    open('/')
    expect(await screen.findByText('Aucun scan pour l’instant')).toBeTruthy()
  })
  it('shows an error and recovers', async () => {
    delete responses['/api/summary']
    open('/')
    expect(await screen.findByText('panne simulée')).toBeTruthy()
    responses['/api/summary'] = summary
    await fireEvent.click(screen.getByRole('button', { name: 'Réessayer' }))
    expect(await screen.findByRole('link', { name: /À retélécharger/ })).toBeTruthy()
    expect(screen.queryByText('panne simulée')).toBeNull()
  })
})

describe('library', () => {
  it('writes filters to the URL and reads them back', async () => {
    open('/bibliotheque')
    await fireEvent.click(await screen.findByRole('checkbox', { name: /HD FR/ }))
    expect(location.search).toBe('?profile=HD+FR')
    await waitFor(() => expect(calls).toContain('GET /api/movies?profile=HD+FR'))
    await fireEvent.click(screen.getByRole('button', { name: /Profil : HD FR/ }))
    expect(location.search).toBe('')
  })
  it('closes a filter menu on an outside click or Escape', async () => {
    open('/bibliotheque')
    const box = await screen.findByRole('checkbox', { name: /HD FR/ })
    const menu = box.closest('details')!
    menu.open = true
    await fireEvent.click(box)
    expect(menu.open).toBe(true)
    await fireEvent.click(document.body)
    expect(menu.open).toBe(false)
    menu.open = true
    await fireEvent.keyDown(document.body, { key: 'Escape' })
    expect(menu.open).toBe(false)
  })
  it('hides the extra filters until asked', async () => {
    open('/bibliotheque')
    const more = await screen.findByRole('button', { name: 'Plus de filtres' })
    expect(document.getElementById('plus-de-filtres')!.hidden).toBe(true)
    await fireEvent.click(more)
    await fireEvent.click(screen.getByRole('checkbox', { name: /^français/ }))
    expect(location.search).toBe('?audio=fra')
    await fireEvent.click(screen.getByRole('checkbox', { name: /Sans tag/ }))
    expect(location.search).toBe('?audio=fra&tag=')
  })
  it('filters by range and shows the filters of a shared link', async () => {
    open('/bibliotheque?sizeMin=2.5')
    await screen.findByRole('button', { name: /Taille : à partir de 2,5 Go/ })
    const max = await screen.findByLabelText<HTMLInputElement>(/Maximum \(Go\)/)
    expect(document.getElementById('plus-de-filtres')!.hidden).toBe(false)
    await fireEvent.change(max, { target: { value: '10' } })
    expect(location.search).toBe('?sizeMin=2.5&sizeMax=10')
    await fireEvent.click(screen.getByRole('button', { name: /Taille : de 2,5 Go à 10 Go/ }))
    expect(location.search).toBe('')
  })
  it('excludes a value', async () => {
    open('/bibliotheque')
    const button = await screen.findByRole('button', { name: 'Exclure HD FR' })
    await fireEvent.click(button)
    expect(location.search).toBe('?not.profile=HD+FR')
    expect(button.getAttribute('aria-pressed')).toBe('true')
    await waitFor(() => expect(calls).toContain('GET /api/movies?not.profile=HD+FR'))
    await fireEvent.click(screen.getByRole('button', { name: /Profil : sauf HD FR/ }))
    expect(location.search).toBe('')
  })
  it('searches inside a long list', async () => {
    open('/bibliotheque?group=GRP3')
    await fireEvent.input(await screen.findByLabelText('Chercher dans Groupe'), { target: { value: 'grp1' } })
    expect(screen.queryByRole('checkbox', { name: /GRP2/ })).toBeNull()
    expect(screen.getAllByRole('checkbox', { name: /GRP1/ })).toHaveLength(11)
  })
  it('searches after a pause', async () => {
    open('/bibliotheque')
    await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'nuit' } })
    await waitFor(() => expect(location.search).toBe('?q=nuit'))
  })
  it('clears the field when navigation removes the search', async () => {
    open('/bibliotheque?q=nuit')
    const field = screen.getByRole<HTMLInputElement>('searchbox')
    expect(field.value).toBe('nuit')
    router.go('/bibliotheque')
    await waitFor(() => expect(field.value).toBe(''))
  })
  it('offers to clear filters that match nothing', async () => {
    responses['/api/movies'] = { total: 0, page: 1, pageSize: 50, items: [] }
    open('/bibliotheque?codec=AV1')
    await fireEvent.click(await screen.findByRole('button', { name: 'Effacer les filtres' }))
    expect(location.search).toBe('')
  })
})

describe('movie', () => {
  it('explains the verdict', async () => {
    open('/films/2')
    expect(await screen.findByText('pistes : eng')).toBeTruthy()
    expect(screen.getByText('au moins une piste française')).toBeTruthy()
    expect(screen.getByText(/durée officielle inconnue/)).toBeTruthy()
    expect(screen.getByRole('link', { name: /Ouvrir dans Radarr/ }).getAttribute('href')).toBe('https://radarr.example/movie/1')
  })
})

describe('scan', () => {
  it('shows progress, then reloads the page data', async () => {
    open('/')
    await screen.findByRole('link', { name: /À retélécharger/ })
    emit({ current: { id: 2, startedAt: lastScan.startedAt, phase: 'files', done: 100, total: 250 }, lastSuccess: lastScan, lastFailure: null })
    expect(await screen.findByText(/Lecture des fichiers : 100 sur 250/)).toBeTruthy()
    expect(screen.getByRole<HTMLButtonElement>('button', { name: /Scan en cours/ }).disabled).toBe(true)
    const before = calls.filter((c) => c === 'GET /api/summary').length
    emit({ current: null, lastSuccess: { ...lastScan, id: 2 }, lastFailure: null })
    await waitFor(() => expect(calls.filter((c) => c === 'GET /api/summary').length).toBe(before + 1))
  })
  it('reports a failed scan', async () => {
    open('/')
    emit({ current: null, lastSuccess: lastScan, lastFailure: { ...lastScan, id: 3, error: 'clé API refusée' } })
    expect(await screen.findByText(/clé API refusée/)).toBeTruthy()
  })
  it('only sends a request on click', async () => {
    responses['/api/scan'] = { id: 9, startedAt: lastScan.startedAt, phase: 'connecting', done: 0, total: 0 }
    open('/')
    expect(calls.some((c) => c.startsWith('POST'))).toBe(false)
    await fireEvent.click(screen.getByRole('button', { name: 'Lancer un scan' }))
    expect(calls).toContain('POST /api/scan')
  })
})
