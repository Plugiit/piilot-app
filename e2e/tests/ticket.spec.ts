import { createPortalClient, uid } from '../support/factories'
import { expect, test } from '../support/fixtures'

test.describe('Ticket', () => {
  test("une demande du client reçoit la réponse de l'équipe", async ({ page, pageAs, api }) => {
    const { project, account } = await createPortalClient(api)
    const subject = `Le formulaire de contact ne part pas ${uid()}`
    const answer = `Corrigé en préproduction, à vérifier de votre côté ${uid()}`

    // Le client depose sa demande sur le portail.
    const portal = await pageAs(account.state)
    await portal.goto('/client/tickets')
    await portal.getByRole('link', { name: 'Nouvelle demande' }).click()
    await expect(portal.getByRole('heading', { level: 1, name: 'Nouvelle demande' })).toBeVisible()
    // Un seul projet : il est preselectionne.
    await expect(portal.getByRole('combobox')).toHaveText(project.name)
    await portal.getByRole('radio', { name: /Un problème/ }).click()
    // Champs pris par leur texte indicatif : les libelles du formulaire sont
    // des <span> non relies aux champs, getByLabel ne les trouve pas. Celui de
    // la description depend du type de demande choisi juste au-dessus.
    await portal.getByPlaceholder('Le formulaire de contact ne s’envoie pas').fill(subject)
    await portal.getByPlaceholder(/^Sur quelle page/).fill('Le bouton Envoyer reste sans effet sur la page Contact.')
    await portal.getByRole('button', { name: 'Envoyer la demande' }).click()

    await expect(portal.getByText(/Demande #\d+ envoyée/)).toBeVisible()
    await expect(portal).toHaveURL(/\/client\/tickets\/[0-9a-f-]{36}$/)
    const ticketUrl = portal.url()

    // L'equipe la retrouve sur le projet, repond et la passe en cours.
    await page.goto(`/pm/projets/${project.id}/tickets`)
    await page.getByRole('link', { name: subject }).click()
    await expect(page.getByRole('heading', { level: 1, name: new RegExp(subject) })).toBeVisible()

    await page.getByRole('button', { name: 'Répondre' }).click()
    await page.getByRole('tab', { name: 'Réponse au client' }).click()
    await page.getByLabel('Votre entrée').fill(answer)
    await page.getByRole('combobox', { name: 'Statut' }).click()
    await page.getByRole('option', { name: 'En cours' }).click()
    await page.getByRole('button', { name: 'Envoyer', exact: true }).click()
    await expect(page.getByText('Réponse inscrite au registre')).toBeVisible()

    // Le client voit la reponse et le nouveau statut.
    await portal.goto(ticketUrl)
    await expect(portal.getByText(answer)).toBeVisible()
    await expect(portal.getByText('En cours de traitement').first()).toBeVisible()
  })
})
