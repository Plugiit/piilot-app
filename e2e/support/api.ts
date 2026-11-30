import createClient, { type Client } from 'openapi-fetch'

import type { paths } from '../../web/src/types/api-generated'
import { BASE_URL } from './env'
import { accessToken, type SessionState } from './session'

export type Api = Client<paths>

/**
 * Client de l'API, type par le contrat que sert l'application : le fichier
 * genere qu'utilise le front. Une route renommee ou un champ devenu
 * obligatoire casse la verification de types des fabriques, pas un parcours au
 * milieu de son execution.
 *
 * Le jeton part en en-tete : le fetch de Node n'a pas de magasin de cookies.
 * Il ne se rafraichit pas pendant une execution, la pile e2e lui donne deux
 * heures (ACCESS_TOKEN_TTL).
 */
export function apiAs(state: SessionState): Api {
  return createClient<paths>({
    baseUrl: BASE_URL,
    headers: { Cookie: `piilot_access=${accessToken(state)}` },
  })
}

/**
 * Rend le corps d'un appel reussi, ou echoue avec le statut et l'erreur de
 * l'API : une fabrique qui echoue doit dire pourquoi, pas laisser un parcours
 * buter plus loin sur une donnee absente.
 */
export async function ok<T>(
  call: Promise<{ data?: T; error?: unknown; response: Response }>,
  what: string,
): Promise<T> {
  const { data, error, response } = await call
  if (!response.ok) {
    throw new Error(`${what} : HTTP ${response.status} ${JSON.stringify(error ?? null)}`)
  }
  return data as T
}
