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
  activity: { revision: number; movies: Record<string, ActionState> }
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
  /** The user accepts this defect: no effect on the verdict. */
  accepted?: boolean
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
  /** The user accepts the whole file as it is. */
  accepted: boolean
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

export type ActionState =
  | 'SENDING' | 'SEARCHING' | 'WAITING' | 'DOWNLOADING' | 'IMPORTING' | 'IMPORT_BLOCKED' | 'FAILED_PENDING'
  | 'IMPORTED' | 'FAILED' | 'IGNORED' | 'NOTHING' | 'LOST'

export interface FileSummary {
  quality: string
  codec: string
  width: number
  height: number
  sizeBytes: number
  score: number | null
  verdict: Verdict
  problems: string[]
}

/** A download requested from this application. */
export interface Action {
  id: number
  movieId: number
  movieTitle: string
  kind: 'grab' | 'auto_search'
  state: ActionState
  active: boolean
  message?: string
  createdAt: string
  updatedAt: string
  release?: string
  quality?: string
  sizeBytes?: number
  indexer?: string
  progress: number
  before: FileSummary | null
  after: FileSummary | null
}

export interface Release {
  /** Opaque: the server keeps the real identifier. */
  id: string
  title: string
  quality: string
  sizeBytes: number
  sizeChange: number | null
  score: number
  customFormats: string[]
  languages: string[]
  indexer: string
  protocol: string
  seeders: number | null
  leechers: number | null
  ageHours: number
  rejections: string[]
  rejected: boolean
  selectable: boolean
  recommended: boolean
  fixes: Finding[]
  introduces: Finding[]
  unsure: Finding[]
  notes: string[]
}

export interface MovieDownload {
  search: { running: boolean; error?: string; startedAt: string; expiresAt: string; releases: Release[] } | null
  action: Action | null
  inQueue: boolean | null
}

export const codecs = ['h264', 'hevc', 'av1', 'legacy'] as const
export const resolutions = ['SD', '720p', '1080p', '2160p'] as const

export interface SettingsValues {
  audit: {
    severities: Record<string, Severity>
    minDurationRatio: number
    originalVersionTags: number[]
    preferHevc: boolean
    maxHevcSizeRatio: number
    /** kb/s */
    bitrates: Record<(typeof codecs)[number], Record<(typeof resolutions)[number], { min: number; max: number }>>
  }
  bulkDelaySeconds: number
}

export interface SettingsPage {
  current: SettingsValues
  defaults: SettingsValues
  rules: { id: string; label: string; severity: Severity; defaultSeverity: Severity }[]
  tags: { id: number; label: string }[]
}

export interface SettingsPreview {
  before: Count[]
  after: Count[]
  changed: number
  examples: { id: number; title: string; from: Verdict; to: Verdict }[]
}

export interface Batch {
  maxMovies: number
  delaySeconds: number
  running: boolean
  startedAt: string | null
  items: { movieId: number; movieTitle: string; status: 'PENDING' | 'RUNNING' | 'DONE' | 'REFUSED' | 'CANCELLED'; message?: string }[]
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

const withBody = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})
const exceptions = (id: number, rule: string) => `/api/movies/${id}/exceptions${rule ? `?rule=${encodeURIComponent(rule)}` : ''}`

export const api = {
  settings: (signal: AbortSignal) => send<SettingsPage>('/api/settings', { signal }),
  saveSettings: (values: SettingsValues) => send<SettingsValues>('/api/settings', withBody('PUT', values)),
  previewSettings: (values: SettingsValues, signal: AbortSignal) =>
    send<SettingsPreview>('/api/settings/preview', { ...withBody('POST', values), signal }),
  /** An empty rule means the whole movie. */
  accept: (id: number, rule: string) => send<unknown>(exceptions(id, rule), { method: 'POST' }),
  unaccept: (id: number, rule: string) => send<unknown>(exceptions(id, rule), { method: 'DELETE' }),
  batch: (signal: AbortSignal) => send<Batch>('/api/batch', { signal }),
  startBatch: (movieIds: number[]) => send<unknown>('/api/batch', withBody('POST', { movieIds })),
  cancelBatch: () => send<unknown>('/api/batch', { method: 'DELETE' }),
  summary: (signal: AbortSignal) => send<Summary>('/api/summary', { signal }),
  movies: (search: string, signal: AbortSignal) => send<MovieList>(`/api/movies${search}`, { signal }),
  movie: (id: string, signal: AbortSignal) => send<MovieDetail>(`/api/movies/${encodeURIComponent(id)}`, { signal }),
  download: (id: number, signal: AbortSignal) => send<MovieDownload>(`/api/movies/${id}/download`, { signal }),
  search: (id: number) => send<unknown>(`/api/movies/${id}/search`, { method: 'POST' }),
  grab: (id: number, releaseId: string, acceptRejected: boolean) =>
    send<Action>(`/api/movies/${id}/grab`, withBody('POST', { releaseId, acceptRejected })),
  autoSearch: (id: number) => send<Action>(`/api/movies/${id}/auto-search`, { method: 'POST' }),
  actions: (signal: AbortSignal) => send<Action[]>('/api/actions', { signal }),
  startScan: () => send<ScanProgress>('/api/scan', { method: 'POST' }),
}
