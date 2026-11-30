import type { Page } from '@playwright/test'

import { createDeliverable, createPortalClient, uid } from '../support/factories'
import { expect, test } from '../support/fixtures'

test.describe('Livrable', () => {
  test("le client valide un livrable déposé par l'équipe", async ({ page, pageAs, api }) => {
    const { project, account } = await createPortalClient(api)
    const title = `Maquette de la page d’accueil ${uid()}`

    // L'equipe depose le livrable depuis le projet.
    await page.goto(`/pm/projets/${project.id}/livrables`)
    await page.getByRole('button', { name: 'Déposer un livrable' }).click()
    const dialog = page.getByRole('dialog', { name: 'Déposer un livrable' })
    await dialog.getByLabel('Titre').fill(title)
    await dialog.getByLabel('Lien').fill('https://preprod.example.test/accueil')
    await dialog.getByRole('button', { name: 'Déposer', exact: true }).click()
    await expect(page.getByText(`« ${title} » déposé`)).toBeVisible()

    // Le client le trouve a valider sur son projet, et le valide.
    const portal = await pageAs(account.state)
    await portal.goto(`/client/projets/${project.id}`)
    await portal.getByRole('link', { name: new RegExp(title) }).click()
    await expect(portal.getByRole('heading', { level: 1, name: title })).toBeVisible()
    await portal.getByRole('button', { name: 'Valider cette version' }).click()
    await expect(portal.getByText('Merci, la version est validée. L’équipe est prévenue.')).toBeVisible()

    // L'equipe le voit valide.
    await page.reload()
    await expect(deliverableStatus(page, title)).toHaveText('Validé et archivé')
  })

  test('le client demande des retours sur un livrable', async ({ page, pageAs, api }) => {
    const { project, account } = await createPortalClient(api)
    const deliverable = await createDeliverable(api, project.id)

    const portal = await pageAs(account.state)
    await portal.goto(`/client/livrables/${deliverable.id}`)
    await portal.getByRole('button', { name: 'Demander des retours' }).click()
    await portal.getByLabel('Qu’est-ce qui doit changer ?').fill('Le logo est trop petit en en-tête.')
    await portal.getByRole('button', { name: 'Envoyer mes retours' }).click()
    await expect(portal.getByText('Merci, vos retours sont envoyés à l’équipe.')).toBeVisible()

    await page.goto(`/pm/projets/${project.id}/livrables`)
    await expect(deliverableStatus(page, deliverable.title)).toHaveText('Retours')
  })
})

/**
 * Statut d'un livrable dans le tableau de l'equipe. Le tableau est en flex,
 * sans role de ligne : on part du menu de la ligne, nomme d'apres le livrable.
 */
function deliverableStatus(page: Page, title: string) {
  const row = page.locator('div.items-stretch').filter({
    has: page.getByRole('button', { name: `Actions sur ${title}` }),
  })
  return row.getByText(/^(Brouillon|En attente|Retours|Validé)$/)
}
