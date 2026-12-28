import { describe, expect, it } from 'vitest'
import { change, libraryLink, parseQuery, toggle, toSearch } from './filters'
import { dynamicRangeLabel, languageLabel } from './labels'
import { formatBitrate, formatChange, formatDuration, formatSize, plural } from './format'

// Intl uses narrow no-break spaces in French.
const plain = (s: string | null) => s?.replace(/\s/g, ' ')

describe('filters', () => {
  it('survives a round trip through the URL', () => {
    const search = '?q=la+route&verdict=OK&verdict=CANDIDATE&profile=HD+FR&codec=H.264&sort=size&order=desc&page=3'
    expect(toSearch(parseQuery(search))).toBe(search)
  })
  it('replaces invalid values with the defaults', () => {
    expect(toSearch(parseQuery('?sort=x&order=x&page=-2'))).toBe('')
    expect(parseQuery('?page=1.5').page).toBe(1)
  })
  it('keeps an empty value, used for an unknown profile', () => {
    expect(toSearch(parseQuery('?profile='))).toBe('?profile=')
  })
  it('goes back to the first page when a filter changes', () => {
    const query = parseQuery('?verdict=OK&page=4')
    expect(toSearch(toggle(query, 'verdict', 'OK'))).toBe('')
    expect(toSearch(toggle(query, 'codec', 'HEVC'))).toBe('?verdict=OK&codec=HEVC')
    expect(change(query, { q: 'a' }).page).toBe(1)
  })
  it('includes or excludes a value, never both', () => {
    const excluded = toggle(parseQuery('?tag=vo&page=2'), 'tag', 'vo', 'excluded')
    expect(toSearch(excluded)).toBe('?not.tag=vo')
    expect(toSearch(parseQuery('?not.tag=vo'))).toBe('?not.tag=vo')
    expect(toSearch(toggle(excluded, 'tag', 'vo'))).toBe('?tag=vo')
    expect(toSearch(toggle(excluded, 'tag', 'vo', 'excluded'))).toBe('')
  })
  it('keeps ranges, including zero and negative limits', () => {
    const search = '?sizeMin=0&sizeMax=2.5&scoreMax=-10'
    expect(toSearch(parseQuery(search))).toBe(search)
    expect(toSearch(parseQuery('?yearMin=abc&yearMax='))).toBe('')
  })
  it('escapes links', () => expect(libraryLink('profile', 'A & B')).toBe('/bibliotheque?profile=A+%26+B'))
})

describe('labels', () => {
  it('names languages in French, from a code or from Radarr', () => {
    expect(languageLabel('fra')).toBe('français')
    expect(languageLabel('French')).toBe('français')
    expect(languageLabel('Klingon!')).toBe('Klingon!')
  })
  it('names dynamic ranges', () => {
    expect(dynamicRangeLabel('DV HDR10Plus')).toBe('Dolby Vision + HDR10+')
    expect(dynamicRangeLabel('SDR')).toBe('SDR')
    expect(dynamicRangeLabel('')).toBe('')
  })
})

describe('format', () => {
  it('sizes', () => {
    expect(plain(formatSize(8_400_000_000))).toBe('8,4 Go')
    expect(plain(formatSize(999_990_000))).toBe('1 Go')
    expect(plain(formatSize(0))).toBe('0 o')
    expect(formatSize(null)).toBe('taille inconnue')
  })
  it('durations', () => {
    expect(formatDuration(6723)).toBe('1 h 52')
    expect(formatDuration(7199)).toBe('2 h 00')
    expect(formatDuration(0)).toBe('inconnue')
  })
  it('bitrates', () => {
    expect(plain(formatBitrate(4_600_000))).toBe('4,6 Mb/s')
    expect(plain(formatBitrate(640_000))).toBe('640 kb/s')
    expect(formatBitrate(0)).toBe('inconnu')
  })
  it('changes', () => {
    expect(plain(formatChange(100, 140))).toBe('+40 %')
    expect(plain(formatChange(100, 50))).toBe('−50 %')
    expect(formatChange(null, 50)).toBeNull()
  })
  it('plurals', () => {
    expect(plural(0, 'film')).toBe('0 film')
    expect(plural(2, 'film')).toBe('2 films')
  })
})
