// Types mirror the DTOs of internal/api.

export type Verdict = 'REDOWNLOAD' | 'CANDIDATE' | 'UNKNOWN' | 'OK' | 'MISSING'
export type HistoryStatus = 'REDOWNLOADED' | 'NEVER' | 'UNKNOWN'
export type Severity = 'critical' | 'warning' | 'info' | 'off'
export type Outcome = 'IMPROVED' | 'EQUIVALENT' | 'DEGRADED' | 'UNKNOWN'

export interface Count {
  value: string
  count: number
}

export interface Scan {
  id: number
  startedAt: string
  finishedAt: string | null
  error?: string
  radarrVersion?: string
  movies: number
  movieFiles: number
  historyEvents: number
}

export interface ScanProgress {
  id: number
  startedAt: string
  phase: 'connecting' | 'history' | 'movies' | 'files' | 'saving'
  done: number
  total: number
}

export interface ScanState {
  current: ScanProgress | null
  lastSuccess: Scan | null
  lastFailure: Scan | null
}

export interface RuleCount {
  rule: string
  label: string
  severity: Severity
  count: number
}

export interface Summary {
  lastScan: Scan | null
  movies: number
  sizeBytes: number
  verdicts: Count[]
  history: Count[]
  rules: RuleCount[]
  /** Values of each other filter, by query parameter. */
  facets: Record<string, Count[]>
}

export interface Finding {
  rule: string
  label: string
  severity: Severity
  status: 'triggered' | 'passed' | 'not_evaluable'
  observed?: string
  expected?: string
  note?: string
}

export interface MovieFile {
  quality: string
  codec: string
  width: number
  height: number
  sizeBytes: number
  customFormatScore: number | null
  addedAt: string
}

export interface Movie {
  id: number
  title: string
  year: number
  profile: string
  verdict: Verdict
  findings: Finding[]
  history: HistoryStatus
  redownloads: number
  lastRedownloadAt: string | null
  file: MovieFile | null
}

export interface MovieList {
  total: number
  page: number
  pageSize: number
  items: Movie[]
}

export interface MediaInfo {
  videoCodec: string
  videoBitrate: number
  videoBitDepth: number
  dynamicRange: string
  dynamicRangeType: string
  width: number
  height: number
  durationSeconds: number
  audio: { language: string; codec: string; bitrate: number; channels: number; title: string }[]
  subtitles: { language: string; title: string; forced: boolean }[]
}

export interface ImportInfo {
  date: string
  release: string
  quality: string
  sizeBytes: number | null
  scoreAtImport: number | null
}

export interface Redownload {
  old: ImportInfo
  new: ImportInfo
  outcome: Outcome
  basis: '' | 'quality' | 'revision' | 'custom_format_score'
  deletionReason: string
  upgrade: boolean
}

export interface Attempt {
  date: string
  release: string
  quality: string
  sizeBytes: number | null
  indexer: string
  status: 'FAILED' | 'IGNORED' | 'NO_IMPORT'
  message?: string
}

export interface TimelineRow {
  id: number
  date: string
  type: string
  sourceTitle: string
  quality: string
  reason?: string
  message?: string
}

export interface MovieDetail extends Movie {
  originalTitle: string
  originalLanguage: string
  runtimeMinutes: number
  monitored: boolean
  tags: string[]
  genres: string[]
  rootFolder: string
  radarrUrl: string
  allFindings: Finding[]
  fileDetails: {
    relativePath: string
    sceneName: string
    releaseGroup: string
    edition: string
    languages: string[]
    customFormats: string[]
    mediaInfo: MediaInfo | null
  } | null
  redownloadList: Redownload[]
  attempts: Attempt[]
  replacedUnknownFile: boolean
  timeline: TimelineRow[]
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message)
  }
}

async function send<T>(path: string, init?: RequestInit): Promise<T> {
  let response: Response
  try {
    response = await fetch(path, init)
  } catch (error) {
    if (init?.signal?.aborted) throw error
    throw new ApiError('Le serveur radarr-audit est injoignable.', 0)
  }
  const body: unknown = await response.json().catch(() => null)
  if (!response.ok) {
    const message = (body as { error?: string } | null)?.error
    throw new ApiError(message ?? `Erreur HTTP ${response.status}`, response.status)
  }
  return body as T
}

export const api = {
  summary: (signal: AbortSignal) => send<Summary>('/api/summary', { signal }),
  movies: (search: string, signal: AbortSignal) => send<MovieList>(`/api/movies${search}`, { signal }),
  movie: (id: string, signal: AbortSignal) => send<MovieDetail>(`/api/movies/${encodeURIComponent(id)}`, { signal }),
  startScan: () => send<ScanProgress>('/api/scan', { method: 'POST' }),
}
