import { defineConfig, devices } from '@playwright/test'

import { ADMIN_STATE, CONTEXT_OPTIONS } from './support/env'

/**
 * Parcours de bout en bout, contre l'image de production : API et front
 * servis par le meme binaire, sur une vraie base (docker-compose.e2e.yml).
 */
export default defineConfig({
  testDir: './tests',

  // Chaque parcours cree ses propres donnees, sous des noms uniques : ils
  // tournent en parallele sans se marcher dessus.
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  // Aucune nouvelle tentative : un parcours qui ne passe qu'au second essai
  // est un parcours casse ou une course a corriger, pas un bruit a taire.
  retries: 0,

  timeout: 60_000,
  expect: { timeout: 10_000 },

  reporter: process.env.CI
    ? [['github'], ['list'], ['html', { open: 'never' }]]
    : [['list'], ['html', { open: 'never' }]],

  globalSetup: './global-setup.ts',

  use: {
    ...CONTEXT_OPTIONS,
    // Admin par defaut : la plupart des parcours partent du back-office.
    // Celui de la connexion repart d'une session vide.
    storageState: ADMIN_STATE,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },

  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
