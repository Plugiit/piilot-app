import fs from 'node:fs/promises'
import path from 'node:path'

import { ADMIN, ADMIN_STATE, BASE_URL } from './support/env'
import { login } from './support/session'

/**
 * Avant les parcours : la pile doit repondre, puis la session admin s'ouvre
 * une fois pour toute l'execution. Chaque parcours la reprend, sans repasser
 * par l'ecran de connexion.
 */
export default async function globalSetup(): Promise<void> {
  await waitUntilReady()
  const state = await login(ADMIN.email, ADMIN.password)
  await fs.mkdir(path.dirname(ADMIN_STATE), { recursive: true })
  await fs.writeFile(ADMIN_STATE, JSON.stringify(state, null, 2))
}

async function waitUntilReady(): Promise<void> {
  const deadline = Date.now() + 60_000
  let last = ''
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`${BASE_URL}/health/ready`)
      if (res.ok) return
      last = `HTTP ${res.status}`
    } catch (err) {
      last = String(err)
    }
    await new Promise((resolve) => setTimeout(resolve, 1000))
  }
  throw new Error(`l'application ne répond pas sur ${BASE_URL}/health/ready (${last}) : démarrer la pile avec make e2e-up`)
}
