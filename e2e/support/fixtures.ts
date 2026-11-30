import fs from 'node:fs'

import { test as base, devices, expect, type BrowserContext, type Page } from '@playwright/test'

import { apiAs, type Api } from './api'
import { ADMIN_STATE, BASE_URL, CONTEXT_OPTIONS } from './env'
import type { SessionState } from './session'

/**
 * Coupe tout appel vers une autre origine que l'application.
 *
 * Le front interroge des services publics pendant la saisie (annuaire des
 * entreprises, base d'adresses) : un parcours ne doit dependre ni de leur
 * disponibilite ni du reseau du poste, et aucune donnee de test ne doit
 * partir au-dehors.
 */
async function isolate(context: BrowserContext): Promise<void> {
  const origin = new URL(BASE_URL).origin
  await context.route(
    (url) => url.origin !== origin,
    (route) => route.abort('blockedbyclient'),
  )
}

type TestFixtures = {
  /**
   * Ouvre une page sous un autre compte, dans son propre contexte : la page
   * par defaut reste celle de l'admin, et un parcours suit les deux cotes,
   * l'agence et son client.
   */
  pageAs: (state: SessionState) => Promise<Page>
}

type WorkerFixtures = {
  /** API connectee en admin, pour preparer les donnees d'un parcours. */
  api: Api
}

export const test = base.extend<TestFixtures, WorkerFixtures>({
  context: async ({ context }, use) => {
    await isolate(context)
    await use(context)
  },

  pageAs: async ({ browser }, use) => {
    const contexts: BrowserContext[] = []
    await use(async (state) => {
      const context = await browser.newContext({
        ...devices['Desktop Chrome'],
        ...CONTEXT_OPTIONS,
        storageState: state,
      })
      contexts.push(context)
      await isolate(context)
      return context.newPage()
    })
    await Promise.all(contexts.map((c) => c.close()))
  },

  api: [
    // Playwright exige la destructuration, meme vide.
    async ({}, use) => {
      const state = JSON.parse(fs.readFileSync(ADMIN_STATE, 'utf8')) as SessionState
      await use(apiAs(state))
    },
    { scope: 'worker' },
  ],
})

export { expect }

/** Fil d'Ariane du back-office, ou s'affiche le titre de chaque ecran. */
export function breadcrumb(page: Page) {
  return page.getByRole('navigation', { name: 'breadcrumb' })
}
