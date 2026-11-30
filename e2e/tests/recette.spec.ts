import { createDeliverable, createPortalClient } from '../support/factories'
import { expect, test } from '../support/fixtures'

test.describe('PV de recette', () => {
  test('le client accepte avec une réserve, le PV se clôt quand son ticket est terminé', async ({ page, pageAs, api }) => {
    const { project, account } = await createPortalClient(api)
    const deliverable = await createDeliverable(api, project.id)
    const reservation = 'Le pied de page déborde sur mobile.'

    // L'agence redige le PV depuis l'onglet Documents : le livrable est
    // retenu d'office, l'emission se confirme.
    await page.goto(`/pm/projets/${project.id}/documents`)
    await page.getByRole('button', { name: 'Rédiger un PV' }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Procès-verbal de recette' })).toBeVisible()
    await expect(page.getByRole('checkbox', { name: new RegExp(deliverable.title) })).toBeChecked()
    await page.getByRole('button', { name: 'Émettre le PV' }).click()
    await page.getByRole('button', { name: 'Confirmer l’émission' }).click()
    await expect(page.getByText('PV émis : le client est prévenu')).toBeVisible()
    await expect(page.getByText('En attente du client', { exact: true })).toBeVisible()
    const reportUrl = page.url()

    // Le client le trouve sur son projet et l'accepte avec une reserve.
    const portal = await pageAs(account.state)
    await portal.goto(`/client/projets/${project.id}#documents`)
    await portal.getByRole('link', { name: /Procès-verbal de recette n° 1/ }).click()
    await expect(portal.getByRole('heading', { level: 1, name: 'Procès-verbal de recette' })).toBeVisible()
    await portal.getByRole('radio', { name: 'J’accepte la livraison avec des réserves' }).check()
    await portal.getByLabel('Description 1').fill(reservation)
    const send = portal.getByRole('button', { name: 'Envoyer ma réponse' })
    await expect(send).toBeDisabled()
    await portal.getByRole('checkbox', { name: /J'accepte la livraison décrite/ }).check()
    await send.click()
    await expect(portal.getByText('Le procès-verbal sera clos quand toutes vos réserves seront levées.')).toBeVisible()
    await expect(portal.getByRole('link', { name: /Demande n° \d+/ })).toBeVisible()

    // L'agence voit la reserve et son ticket, et le termine.
    await page.goto(reportUrl)
    await expect(page.getByText('Réserves ouvertes', { exact: true })).toBeVisible()
    await expect(page.getByText(reservation)).toBeVisible()
    await page.getByRole('link', { name: /Ticket #\d+/ }).click()
    await page.getByRole('button', { name: 'Répondre' }).click()
    await page.getByRole('tab', { name: 'Réponse au client' }).click()
    await page.getByLabel('Votre entrée').fill('Corrigé, le pied de page tient sur mobile.')
    await page.getByRole('combobox', { name: 'Statut' }).click()
    await page.getByRole('option', { name: 'Terminé' }).click()
    await page.getByRole('button', { name: 'Envoyer', exact: true }).click()
    await expect(page.getByText('Réponse inscrite au registre')).toBeVisible()

    // La derniere reserve levee, le PV est clos et la garantie ouverte.
    await page.goto(reportUrl)
    await expect(page.getByText('Clos', { exact: true })).toBeVisible()
    await expect(page.getByText(/Corrigée le/)).toBeVisible()
    await expect(page.getByText(/Garantie jusqu’au/)).toBeVisible()

    // La cloture valide le livrable recette, avec le PV pour origine.
    await page.goto(`/pm/projets/${project.id}/livrables`)
    await expect(page.getByText('PV n° 1', { exact: true })).toBeVisible()
    await portal.goto(`/client/livrables/${deliverable.id}`)
    await expect(portal.getByText(/Validée le .*avec le procès-verbal de recette n° 1/)).toBeVisible()
  })
})
