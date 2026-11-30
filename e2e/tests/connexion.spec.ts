import type { Page } from '@playwright/test'

import { ADMIN, BASE_URL } from '../support/env'
import { createClient, createClientAccount, uid } from '../support/factories'
import { breadcrumb, expect, test } from '../support/fixtures'

// L'ecran de connexion se teste sans session.
test.use({ storageState: { cookies: [], origins: [] } })

test.describe('Connexion', () => {
  test('un admin arrive sur le tableau de bord', async ({ page }) => {
    await page.goto('/login')
    await page.getByLabel('Adresse e-mail').fill(ADMIN.email)
    await passwordField(page).fill(ADMIN.password)
    await page.getByRole('button', { name: 'Se connecter' }).click()

    await expect(page).toHaveURL(/\/pm$/)
    await expect(breadcrumb(page).getByText('Tableau de bord')).toBeVisible()
  })

  test('un client arrive sur son portail, puis se déconnecte', async ({ page, api, playwright }) => {
    const client = await createClient(api)
    const account = await createClientAccount(api, client.id)

    await page.goto('/login')
    await page.getByLabel('Adresse e-mail').fill(account.email)
    await passwordField(page).fill(account.password)
    await page.getByRole('button', { name: 'Se connecter' }).click()

    await expect(page).toHaveURL(/\/client$/)
    await expect(page.getByRole('heading', { level: 1, name: `Bonjour ${account.firstname}` })).toBeVisible()

    const refresh = (await page.context().cookies()).find((c) => c.name === 'piilot_refresh')
    expect(refresh).toBeDefined()

    await page.getByRole('button', { name: 'Mon compte' }).click()
    await page.getByRole('menuitem', { name: 'Déconnexion' }).click()
    await expect(page).toHaveURL(/\/login/)

    // Le navigateur a perdu sa session : le portail renvoie a la connexion.
    await page.goto('/client')
    await expect(page).toHaveURL(/\/login/)

    // Et le serveur l'a revoquee : le jeton de rafraichissement ne sert plus.
    const replay = await playwright.request.newContext({ baseURL: BASE_URL })
    const res = await replay.post('/api/v1/auth/refresh', {
      headers: { Cookie: `piilot_refresh=${refresh?.value}` },
    })
    expect(res.status()).toBe(401)
    await replay.dispose()
  })

  test('un mot de passe faux est refusé', async ({ page }) => {
    await page.goto('/login')
    // Une adresse sans compte : le message est le meme, et aucun compte reel
    // ne voit son compteur de tentatives monter.
    await page.getByLabel('Adresse e-mail').fill(`inconnu.${uid()}@example.test`)
    await passwordField(page).fill('pas-le-bon-mot-de-passe')
    await page.getByRole('button', { name: 'Se connecter' }).click()

    await expect(page.getByText('Identifiants incorrects')).toBeVisible()
    await expect(page).toHaveURL(/\/login/)
  })
})

/**
 * Champ du mot de passe, par son texte indicatif : son libelle n'y est pas
 * relie (FormControl pose l'id sur le conteneur du champ, pas sur le champ),
 * donc getByLabel ne le trouve pas. A remplacer par getByLabel une fois
 * corrige.
 */
function passwordField(page: Page) {
  return page.getByPlaceholder('Entrez votre mot de passe')
}
