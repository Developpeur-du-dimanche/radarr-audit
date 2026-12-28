// The library filters live in the URL, with the same names as GET /api/movies.

export const filterKeys = ['verdict', 'history', 'rule', 'profile', 'quality', 'codec'] as const
export type FilterKey = (typeof filterKeys)[number]

export const sortKeys = ['title', 'verdict', 'year', 'size', 'added', 'redownloaded'] as const
export type SortKey = (typeof sortKeys)[number]

export interface Query {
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
  return {
    filters: Object.fromEntries(filterKeys.map((key) => [key, params.getAll(key)])) as Query['filters'],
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

export const libraryLink = (key: FilterKey, value: string) => `/bibliotheque?${new URLSearchParams({ [key]: value })}`
