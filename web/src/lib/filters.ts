// The library filters live in the URL, with the same names as GET /api/movies.

export const mainKeys = ['verdict', 'history', 'rule', 'profile', 'quality', 'codec'] as const
export const extraKeys = [
  'resolution', 'hdr', 'audio', 'language', 'group', 'outcome', 'monitored', 'tag', 'genre', 'rootFolder',
] as const
export const filterKeys = [...mainKeys, ...extraKeys] as const
export type FilterKey = (typeof filterKeys)[number]

export const sortKeys = ['title', 'verdict', 'year', 'size', 'added', 'redownloaded'] as const
export type SortKey = (typeof sortKeys)[number]

export const rangeKeys = ['size', 'year', 'score'] as const
export type RangeKey = (typeof rangeKeys)[number]
/** null = no limit. Sizes are in gigabytes. */
export interface Range {
  min: number | null
  max: number | null
}

export interface Query {
  ranges: Record<RangeKey, Range>
  filters: Record<FilterKey, string[]>
  q: string
  sort: SortKey
  order: 'asc' | 'desc'
  page: number
}

export function parseQuery(search: string): Query {
  const params = new URLSearchParams(search)
  const sort = params.get('sort') as SortKey
  const page = Number(params.get('page'))
  const limit = (name: string) => {
    const raw = params.get(name)
    return raw && Number.isFinite(Number(raw)) ? Number(raw) : null
  }
  return {
    filters: Object.fromEntries(filterKeys.map((key) => [key, params.getAll(key)])) as Query['filters'],
    ranges: Object.fromEntries(
      rangeKeys.map((key) => [key, { min: limit(`${key}Min`), max: limit(`${key}Max`) }]),
    ) as Query['ranges'],
    q: params.get('q') ?? '',
    sort: sortKeys.includes(sort) ? sort : 'title',
    order: params.get('order') === 'desc' ? 'desc' : 'asc',
    page: Number.isInteger(page) && page > 0 ? page : 1,
  }
}

/** Defaults are left out, to keep the links short. */
export function toSearch(query: Query): string {
  const params = new URLSearchParams()
  if (query.q.trim()) params.set('q', query.q.trim())
  for (const key of filterKeys) for (const value of query.filters[key]) params.append(key, value)
  for (const key of rangeKeys) {
    const { min, max } = query.ranges[key]
    if (min !== null) params.set(`${key}Min`, String(min))
    if (max !== null) params.set(`${key}Max`, String(max))
  }
  if (query.sort !== 'title') params.set('sort', query.sort)
  if (query.order !== 'asc') params.set('order', query.order)
  if (query.page > 1) params.set('page', String(query.page))
  const text = params.toString()
  return text ? `?${text}` : ''
}

/** Any change but the page itself goes back to the first page. */
export function change(query: Query, patch: Partial<Query>): Query {
  return { ...query, page: 1, ...patch }
}

export function toggle(query: Query, key: FilterKey, value: string): Query {
  const current = query.filters[key]
  const next = current.includes(value) ? current.filter((v) => v !== value) : [...current, value]
  return change(query, { filters: { ...query.filters, [key]: next } })
}

export function setRange(query: Query, key: RangeKey, range: Range): Query {
  return change(query, { ranges: { ...query.ranges, [key]: range } })
}

export const libraryLink = (key: FilterKey, value: string) => `/bibliotheque?${new URLSearchParams({ [key]: value })}`
