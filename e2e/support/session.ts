import { randomInt } from 'node:crypto'

import { request, type APIRequestContext } from '@playwright/test'

import { BASE_URL } from './env'

/** Session d'un compte : ses cookies, tels qu'un contexte de navigateur les rejoue. */
export type SessionState = Awaited<ReturnType<APIRequestContext['storageState']>>

/**
 * Ouvre une session par l'API, sans passer par l'ecran de connexion.
 *
 * Seul le parcours de connexion teste cet ecran : les autres partent
 * connectes, pour qu'un parcours casse ne designe qu'une seule chose.
 */
export function login(email: string, password: string): Promise<SessionState> {
  return withRequest(async (ctx) => {
    const res = await ctx.post('/api/v1/auth/login', { data: { email, password } })
    if (!res.ok()) {
      throw new Error(`connexion de ${email} refusée : HTTP ${res.status()} ${await res.text()}`)
    }
    return ctx.storageState()
  })
}

/** Active un compte invite. Le compte en ressort connecte, comme dans l'interface. */
export function acceptInvitation(
  token: string,
  body: { firstname: string; lastname: string; password: string },
): Promise<SessionState> {
  return withRequest(async (ctx) => {
    const res = await ctx.post(`/api/v1/auth/invitations/${encodeURIComponent(token)}/accept`, {
      data: body,
      headers: { 'X-Forwarded-For': privateAddress() },
    })
    if (!res.ok()) {
      throw new Error(`activation de l'invitation refusée : HTTP ${res.status()} ${await res.text()}`)
    }
    return ctx.storageState()
  })
}

/** Jeton d'acces d'une session, pour un client HTTP qui n'a pas de magasin de cookies. */
export function accessToken(state: SessionState): string {
  const cookie = state.cookies.find((c) => c.name === 'piilot_access')
  if (!cookie) throw new Error('session sans cookie piilot_access')
  return cookie.value
}

/**
 * Adresse d'appelant fictive, une par activation.
 *
 * Le serveur borne les essais de jeton de lien a vingt par IP et par quart
 * d'heure, sans remise a zero sur un succes : une parade au balayage de
 * jetons, qu'une agence n'atteint jamais. Ici, toutes les activations partent
 * de la meme adresse (la passerelle Docker) : sans adresse distincte, la
 * cinquieme execution sur une meme pile buterait sur un 429. Le serveur croit
 * X-Forwarded-For parce que l'appel vient d'un reseau prive, comme derriere la
 * passerelle de Piilot.
 */
function privateAddress(): string {
  return `10.${randomInt(256)}.${randomInt(256)}.${randomInt(1, 255)}`
}

async function withRequest<T>(fn: (ctx: APIRequestContext) => Promise<T>): Promise<T> {
  const ctx = await request.newContext({ baseURL: BASE_URL })
  try {
    return await fn(ctx)
  } finally {
    await ctx.dispose()
  }
}
