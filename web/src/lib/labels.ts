import type { ActionState, Attempt, Batch, HistoryStatus, Outcome, Redownload, ScanProgress, Severity, Verdict } from './api'

// Each state has an icon and a text: colour is never the only cue.
export type Tone = 'critical' | 'warning' | 'good' | 'neutral'

export interface Label {
  text: string
  icon: string
  tone: Tone
}

export const verdicts: Record<Verdict, Label & { help: string }> = {
  REDOWNLOAD: { text: 'À retélécharger', icon: '✕', tone: 'critical', help: 'Au moins un défaut critique' },
  CANDIDATE: { text: 'À améliorer', icon: '!', tone: 'warning', help: 'Pourrait être retéléchargé' },
  UNKNOWN: { text: 'Indéterminé', icon: '?', tone: 'neutral', help: 'Données insuffisantes pour conclure' },
  OK: { text: 'Bon tel quel', icon: '✓', tone: 'good', help: 'Aucun défaut notable' },
  MISSING: { text: 'Sans fichier', icon: '–', tone: 'neutral', help: 'Hors audit' },
}

export const severities: Record<Severity, Label> = {
  critical: { text: 'Critique', icon: '✕', tone: 'critical' },
  warning: { text: 'Avertissement', icon: '!', tone: 'warning' },
  info: { text: 'Information', icon: 'i', tone: 'neutral' },
  off: { text: 'Désactivée', icon: '–', tone: 'neutral' },
}

export const histories: Record<HistoryStatus, { text: string; help: string }> = {
  REDOWNLOADED: { text: 'Retéléchargé', help: 'Au moins deux imports connus' },
  NEVER: { text: 'Jamais retéléchargé', help: 'Un seul import connu' },
  UNKNOWN: { text: 'Origine inconnue', help: "Aucun import dans l'historique de Radarr" },
}

export const outcomes: Record<Outcome, Label> = {
  IMPROVED: { text: 'Amélioré', icon: '↑', tone: 'good' },
  EQUIVALENT: { text: 'Équivalent', icon: '=', tone: 'neutral' },
  DEGRADED: { text: 'Dégradé', icon: '↓', tone: 'critical' },
  UNKNOWN: { text: 'Gain inconnu', icon: '?', tone: 'neutral' },
}

export const bases: Record<Redownload['basis'], string> = {
  '': '',
  quality: 'd’après la qualité',
  revision: 'd’après la révision (proper ou repack)',
  custom_format_score: 'd’après le score à l’époque',
}

export const attemptStatuses: Record<Attempt['status'], Label> = {
  FAILED: { text: 'Échoué', icon: '✕', tone: 'critical' },
  IGNORED: { text: 'Ignoré', icon: '–', tone: 'neutral' },
  NO_IMPORT: { text: 'Sans import', icon: '?', tone: 'neutral' },
}

export const actionStates: Record<ActionState, Label & { help: string }> = {
  SENDING: { text: 'Envoi à Radarr', icon: '…', tone: 'neutral', help: '' },
  SEARCHING: { text: 'Radarr cherche', icon: '…', tone: 'neutral', help: 'Radarr interroge les indexeurs et décide seul.' },
  WAITING: { text: 'En attente', icon: '…', tone: 'neutral', help: 'Demande envoyée, pas encore visible dans la file de Radarr.' },
  DOWNLOADING: { text: 'En téléchargement', icon: '↓', tone: 'neutral', help: '' },
  IMPORTING: { text: 'Import en cours', icon: '…', tone: 'neutral', help: '' },
  IMPORT_BLOCKED: { text: 'Import bloqué', icon: '!', tone: 'warning', help: 'À résoudre dans Radarr, page Activité, File d’attente. Le fichier actuel est intact.' },
  FAILED_PENDING: { text: 'Échec signalé', icon: '!', tone: 'warning', help: 'Radarr traite l’échec.' },
  IMPORTED: { text: 'Importé', icon: '✓', tone: 'good', help: '' },
  FAILED: { text: 'Échoué', icon: '✕', tone: 'critical', help: 'Le fichier actuel est intact.' },
  IGNORED: { text: 'Retiré de la file', icon: '–', tone: 'neutral', help: 'Le fichier actuel est intact.' },
  NOTHING: { text: 'Rien téléchargé', icon: '–', tone: 'neutral', help: 'C’est normal si le film respecte déjà son profil.' },
  LOST: { text: 'Suivi perdu', icon: '?', tone: 'warning', help: '' },
}

/** Shortens the rejection that lists every custom format, already shown apart. */
export function rejectionLabel(reason: string): string {
  const score = /have score (-?\d+) below Movie's profile minimum (-?\d+)/i.exec(reason)
  return score ? `score ${score[1]}, sous le minimum du profil (${score[2]})` : reason
}

export const batchStatuses: Record<Batch['items'][number]['status'], Label> = {
  PENDING: { text: 'À venir', icon: '…', tone: 'neutral' },
  RUNNING: { text: 'Recherche', icon: '…', tone: 'neutral' },
  DONE: { text: 'Recherché', icon: '✓', tone: 'good' },
  REFUSED: { text: 'Ignoré', icon: '!', tone: 'warning' },
  CANCELLED: { text: 'Annulé', icon: '–', tone: 'neutral' },
}

export const actionKinds = { grab: 'Release choisie', auto_search: 'Recherche automatique' }

const events: Record<string, string> = {
  grabbed: 'Envoyé au client de téléchargement',
  downloadFolderImported: 'Importé',
  downloadFailed: 'Téléchargement échoué',
  downloadIgnored: 'Téléchargement ignoré',
  movieFileDeleted: 'Fichier supprimé',
  movieFileRenamed: 'Fichier renommé',
  movieFolderImported: 'Dossier importé',
}
export const eventLabel = (type: string) => events[type] ?? type

const reasons: Record<string, string> = {
  Upgrade: 'remplacé par une meilleure version',
  Manual: 'suppression manuelle',
  MissingFromDisk: 'fichier absent du disque',
  ManualOverride: 'remplacé lors d’un import manuel',
}
export const reasonLabel = (reason: string) => reasons[reason] ?? reason

export const phases: Record<ScanProgress['phase'], string> = {
  connecting: 'Connexion à Radarr',
  history: 'Lecture de l’historique',
  movies: 'Lecture des films',
  files: 'Lecture des fichiers',
  saving: 'Enregistrement',
}

const french = new Intl.DisplayNames('fr', { type: 'language', fallback: 'none' })
const english = new Intl.DisplayNames('en', { type: 'language' })
// Radarr names original languages in English.
const byEnglishName = new Map(
  ('ar bg bn bs ca cs da de el en es et fa fi fr he hi hr hu id is it ja ka kn ko lt lv mk ml mr nl no pl pt ro ru sk sl ' +
    'sq sr sv ta te th tl tr uk ur vi zh').split(' ').map((code) => [english.of(code), code]),
)

/** Accepts an ISO code or an English name, and returns it unchanged if unknown. */
export function languageLabel(value: string): string {
  const code = byEnglishName.get(value) ?? value
  try {
    return french.of(code) ?? value
  } catch {
    return value // not a valid code
  }
}

/** Radarr writes "DV HDR10Plus", for instance. */
export const dynamicRangeLabel = (value: string) =>
  value.replace('DV ', 'Dolby Vision + ').replace(/^DV$/, 'Dolby Vision').replace('HDR10Plus', 'HDR10+')
