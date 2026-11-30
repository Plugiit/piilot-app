import type { StatusPill } from '@/features/projects/format'
import type { AmendmentStatus } from '@/types/api'

/** Etats d'un avenant. Teintes reprises des PV et des documents. */
export const AMENDMENT_STATUS: Record<AmendmentStatus, { label: string; color: string; pill: StatusPill }> = {
  brouillon: { label: 'Brouillon', color: '#8a8c91', pill: { bg: '#f3f4f4', border: '#e3e4e6', text: '#8a8c91' } },
  en_attente: { label: 'En attente du client', color: '#d99a00', pill: { bg: '#fff1d4', border: '#ffe8b7', text: '#9a6a00' } },
  accepte: { label: 'Accepté', color: '#16a34a', pill: { bg: '#dcf7ea', border: '#afe3ca', text: '#006f1f' } },
  refuse: { label: 'Refusé', color: '#e5484d', pill: { bg: '#ffe8ec', border: '#ffd0d8', text: '#a30f2c' } },
  retire: { label: 'Retiré', color: '#c4c4c4', pill: { bg: '#f3f4f4', border: '#e8e8e9', text: '#73757c' } },
}

/** Les memes etats, dans les mots du client. */
export const PORTAL_AMENDMENT_STATUS: Record<AmendmentStatus, { label: string; color: string; pill: StatusPill }> = {
  ...AMENDMENT_STATUS,
  en_attente: { ...AMENDMENT_STATUS.en_attente, label: 'À valider' },
}

const EUROS = new Intl.NumberFormat('fr-FR', { style: 'currency', currency: 'EUR' })

/** « 1 250,00 € HT », insecable ; un tiret quand le montant n'est pas visible. */
export function formatAmount(cents: number | null | undefined): string {
  return cents === null || cents === undefined ? '—' : `${EUROS.format(cents / 100)}\u00a0HT`
}

/** « 12,5 h », insecable. */
export function formatHours(hours: number): string {
  return `${hours.toLocaleString('fr-FR', { maximumFractionDigits: 2 })}\u00a0h`
}

/** « avenant n° 2 », ou « avenant » pour un brouillon. */
export function amendmentLabel(numero: number | null): string {
  return numero === null ? 'Avenant' : `Avenant n° ${numero}`
}

/** « 1 250,50 » en 125050 centimes ; vide en null ; illisible en NaN. */
export function parseEuros(raw: string): number | null {
  const clean = raw.replace(/[\s€]/g, '').replace(',', '.')
  if (clean === '') return null
  return /^\d+(\.\d{1,2})?$/.test(clean) ? Math.round(Number(clean) * 100) : Number.NaN
}

/** « 12,5 » en 12.5 ; vide en 0, que le serveur lit comme « pas d'heures ». */
export function parseDecimal(raw: string): number {
  const clean = raw.replace(/\s/g, '').replace(',', '.')
  if (clean === '') return 0
  return /^\d+(\.\d+)?$/.test(clean) ? Number(clean) : Number.NaN
}

/** Centimes en saisie : 125050 en « 1250,50 ». */
export function centsInput(cents: number | null): string {
  return cents === null ? '' : (cents / 100).toFixed(2).replace('.', ',')
}
