import type { Attempt, HistoryStatus, Outcome, Redownload, ScanProgress, Severity, Verdict } from './api'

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
