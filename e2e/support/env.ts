import path from 'node:path'

/**
 * Reglages des parcours, tous surchargeables par l'environnement.
 *
 * Les valeurs par defaut sont celles de docker-compose.e2e.yml et de la cible
 * `make e2e-up` : des valeurs de test, sans rien de secret. Changer l'une,
 * c'est changer l'autre.
 */

/**
 * Origine de l'application testee : API et front sur la meme. Elle suit
 * E2E_PORT, le port de la pile, pour que `make e2e E2E_PORT=8091` vise la
 * bonne.
 */
export const BASE_URL = process.env.E2E_BASE_URL ?? `http://localhost:${process.env.E2E_PORT ?? '8090'}`

/** Compte admin amorce par `seed` dans le conteneur. */
export const ADMIN = {
  email: process.env.E2E_ADMIN_EMAIL ?? 'admin@e2e.example.test',
  password: process.env.E2E_ADMIN_PASSWORD ?? 'mot-de-passe-e2e-factice',
}

/** E-mail entrant : adresse de support et secret du webhook (INBOUND_* du serveur). */
export const INBOUND_ADDRESS = process.env.E2E_INBOUND_ADDRESS ?? 'support@agence.example.test'
export const INBOUND_WEBHOOK_SECRET = process.env.E2E_INBOUND_WEBHOOK_SECRET ?? 'secret-webhook-e2e-factice'

/** Session admin, ecrite une fois par global-setup.ts et partagee par tous les parcours. */
export const ADMIN_STATE = path.join(__dirname, '..', '.auth', 'admin.json')

/**
 * Options de tout contexte de navigateur, celui de la config comme ceux
 * qu'ouvre un parcours pour un second compte : un contexte cree a la main
 * n'herite pas de `use`.
 */
export const CONTEXT_OPTIONS = {
  baseURL: BASE_URL,
  locale: 'fr-FR',
  timezoneId: 'Europe/Paris',
} as const
