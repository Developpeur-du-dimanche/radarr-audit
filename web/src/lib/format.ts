const integer = new Intl.NumberFormat('fr-FR')
const decimal = new Intl.NumberFormat('fr-FR', { maximumFractionDigits: 1 })
const day = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'medium' })
const moment = new Intl.DateTimeFormat('fr-FR', { dateStyle: 'medium', timeStyle: 'short' })

export const formatNumber = (n: number) => integer.format(n)
export const formatDate = (iso: string) => day.format(new Date(iso))
export const formatDateTime = (iso: string) => moment.format(new Date(iso))

export function formatSize(bytes: number | null): string {
  if (bytes === null) return 'taille inconnue'
  const units = ['o', 'Ko', 'Mo', 'Go', 'To']
  let value = bytes
  let unit = 0
  while (value >= 999.95 && unit < units.length - 1) {
    value /= 1000
    unit++
  }
  return `${decimal.format(value)} ${units[unit]}`
}

export function formatDuration(seconds: number): string {
  if (seconds <= 0) return 'inconnue'
  const minutes = Math.round(seconds / 60)
  return `${Math.floor(minutes / 60)} h ${String(minutes % 60).padStart(2, '0')}`
}

/** Bits per second. Radarr gives 0 when it does not know. */
export function formatBitrate(bps: number): string {
  if (bps <= 0) return 'inconnu'
  return bps >= 1_000_000 ? `${decimal.format(bps / 1_000_000)} Mb/s` : `${integer.format(Math.round(bps / 1000))} kb/s`
}

/** "+40 %", or null when there is nothing to compare. */
export function formatChange(before: number | null, after: number | null): string | null {
  if (!before || !after) return null
  const percent = Math.round((after / before - 1) * 100)
  return `${percent > 0 ? '+' : percent < 0 ? '−' : ''}${integer.format(Math.abs(percent))} %`
}

export function formatAge(hours: number): string {
  if (hours < 1) return 'moins d’une heure'
  if (hours < 48) return plural(Math.floor(hours), 'heure')
  const days = Math.floor(hours / 24)
  return days < 730 ? plural(days, 'jour') : plural(Math.floor(days / 365), 'an')
}

export const plural = (n: number, one: string, many = `${one}s`) => `${formatNumber(n)} ${n > 1 ? many : one}`
