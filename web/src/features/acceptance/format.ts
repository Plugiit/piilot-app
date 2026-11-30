import type { StatusPill } from '@/features/projects/format'
import type { AcceptanceOutcome, AcceptanceStatus, AcceptanceTerms } from '@/types/api'

/**
 * Libelles des PV de recette. L'API renvoie des cles stables ; la traduction
 * vit ici, comme pour les documents et les livrables.
 */
export const ACCEPTANCE_STATUS: Record<AcceptanceStatus, { label: string; color: string; pill: StatusPill }> = {
  brouillon: { label: 'Brouillon', color: '#8a8c91', pill: { bg: '#f3f4f4', border: '#e3e4e6', text: '#8a8c91' } },
  en_attente: { label: 'En attente du client', color: '#d99a00', pill: { bg: '#fff1d4', border: '#ffe8b7', text: '#9a6a00' } },
  reserves: { label: 'Réserves ouvertes', color: '#ff782b', pill: { bg: '#fff2ea', border: '#ffd9c2', text: '#b84a0c' } },
  clos: { label: 'Clos', color: '#16a34a', pill: { bg: '#dcf7ea', border: '#afe3ca', text: '#006f1f' } },
  refuse: { label: 'Refusé', color: '#e5484d', pill: { bg: '#ffe8ec', border: '#ffd0d8', text: '#a30f2c' } },
}

export const ACCEPTANCE_OUTCOME: Record<AcceptanceOutcome, string> = {
  sans_reserves: 'Accepté sans réserves',
  avec_reserves: 'Accepté avec réserves',
  refus: 'Refusé',
  tacite: 'Réputé accepté',
}

/** Les conditions, en une phrase : « relances à J+5 et J+10, recette tacite à J+15, garantie de 3 mois ». */
export function termsSentence(terms: AcceptanceTerms): string {
  const days = terms.reminder_days.map((d: number) => `J+${d}`)
  const reminders =
    days.length === 1 ? `relance à ${days[0]}` : `relances à ${days.slice(0, -1).join(', ')} et ${days[days.length - 1]}`
  const warranty = terms.warranty_months === 0 ? 'sans garantie' : `garantie de ${terms.warranty_months} mois`

  return `${reminders}, recette tacite à J+${terms.tacit_after_days}, ${warranty}`
}

/** « PV n° 2 », ou « PV » pour un brouillon. */
export function reportLabel(numero: number | null): string {
  return numero === null ? 'PV' : `PV n° ${numero}`
}

/** Une reserve levee : corrigee par son ticket, ou sans suite. */
export const LIFTED_LABEL: Record<'corrigee' | 'sans_suite', string> = {
  corrigee: 'Corrigée',
  sans_suite: 'Levée sans suite',
}

/** Etiquette de garantie d'une anomalie. */
export const WARRANTY_LABEL: Record<'sous_garantie' | 'facturable', { label: string; pill: StatusPill; color: string }> = {
  sous_garantie: { label: 'Sous garantie', color: '#16a34a', pill: { bg: '#dcf7ea', border: '#afe3ca', text: '#006f1f' } },
  facturable: { label: 'Facturable', color: '#8a8c91', pill: { bg: '#f3f4f4', border: '#e3e4e6', text: '#4b4b4f' } },
}

/** Les memes etats, dans les mots du client. */
export const PORTAL_ACCEPTANCE_STATUS: Record<AcceptanceStatus, { label: string; color: string; pill: StatusPill }> = {
  ...ACCEPTANCE_STATUS,
  en_attente: { ...ACCEPTANCE_STATUS.en_attente, label: 'À valider' },
  reserves: { ...ACCEPTANCE_STATUS.reserves, label: 'Réserves en cours' },
}
