import type { SignedCopyChannel } from '@/types/api'

/**
 * Libelles des exemplaires signes hors plateforme.
 *
 * L'exemplaire n'est pas un accuse du client : il dit seulement quand la
 * piece a ete signee et comment l'agence l'a recue.
 */
export const SIGNED_CHANNEL: Record<SignedCopyChannel, string> = {
  email: 'E-mail',
  courrier: 'Courrier',
  signature_electronique: 'Signature électronique (outil tiers)',
  autre: 'Autre',
}

export const SIGNED_CHANNEL_ORDER: SignedCopyChannel[] = ['email', 'courrier', 'signature_electronique', 'autre']

const RECEIVED: Record<SignedCopyChannel, string> = {
  email: 'reçu par e-mail',
  courrier: 'reçu par courrier',
  signature_electronique: 'par signature électronique hors de Piilot',
  autre: 'reçu hors de Piilot',
}

const DAY = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric' })

/** « 3 mars 2026 » pour « 2026-03-03 », lu comme une date locale. */
export function signedDay(signedOn: string): string {
  const [year, month, day] = signedOn.split('-').map((part) => Number.parseInt(part, 10))
  if (year === undefined || month === undefined || day === undefined || [year, month, day].some(Number.isNaN)) {
    return signedOn
  }
  return DAY.format(new Date(year, month - 1, day))
}

/** « Signé le 3 mars 2026, reçu par e-mail ». */
export function signedMention(signedOn: string, channel: SignedCopyChannel): string {
  return `Signé le ${signedDay(signedOn)}, ${RECEIVED[channel]}`
}

/** La date du jour, AAAA-MM-JJ, dans le fuseau du navigateur : la borne haute du champ. */
export function todayISO(now: Date = new Date()): string {
  const month = String(now.getMonth() + 1).padStart(2, '0')
  const day = String(now.getDate()).padStart(2, '0')
  return `${now.getFullYear()}-${month}-${day}`
}

/** Une date-heure de l'API, ramenee a AAAA-MM-JJ local : la borne basse du champ. */
export function dayOf(iso: string): string {
  return todayISO(new Date(iso))
}
