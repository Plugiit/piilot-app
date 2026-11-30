import { createPortalClient, createTicket } from '../support/factories'
import { expect, test } from '../support/fixtures'

test.describe('Avenant', () => {
  test('une évolution se chiffre, le client l’accepte, l’agence la reporte sur le projet', async ({ page, pageAs, api }) => {
    const { project, account } = await createPortalClient(api)
    const ticket = await createTicket(api, project.id, 'evolution')
    const title = ticket.subject

    // L'agence redige l'avenant depuis son ticket. Ouvert par l'equipe, il
    // reste interne : rien n'en est repris, le perimetre s'ecrit pour le
    // client. Le chiffrage se saisit a la francaise.
    await page.goto(`/pm/tickets/${ticket.id}`)
    await page.getByRole('button', { name: 'Rédiger un avenant' }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Nouvel avenant', exact: true })).toBeVisible()
    await page.getByLabel('Titre', { exact: true }).fill(title)
    await page.getByLabel('Périmètre').fill('Une page qui liste les offres, avec un formulaire de candidature.')
    await page.getByLabel('Montant HT (€)').fill('1 250')
    await page.getByLabel('Heures vendues en plus').fill('12,5')
    await page.getByLabel('Délai en plus (jours)').fill('10')
    await page.getByRole('button', { name: 'Enregistrer le brouillon' }).click()
    await expect(page.getByText('Brouillon enregistré')).toBeVisible()
    await expect(page.getByRole('heading', { level: 1, name: title, exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Émettre l’avenant' }).click()
    await page.getByRole('button', { name: 'Confirmer l’émission' }).click()
    await expect(page.getByText('Avenant émis : le client est prévenu')).toBeVisible()
    await expect(page.getByText('En attente du client', { exact: true })).toBeVisible()
    const amendmentUrl = page.url()

    // Le client le voit a son accueil, puis l'accepte depuis son projet. La
    // phrase qu'il coche porte le montant.
    const portal = await pageAs(account.state)
    await portal.goto('/client')
    await expect(portal.getByRole('link', { name: new RegExp(`Avenant n° 1 : ${title}`) })).toBeVisible()
    await portal.goto(`/client/projets/${project.id}#documents`)
    await portal.getByRole('link', { name: /Avenant n° 1/ }).click()
    await expect(portal.getByRole('heading', { level: 1, name: title, exact: true })).toBeVisible()
    await portal.getByRole('radio', { name: 'J’accepte l’avenant' }).check()
    const send = portal.getByRole('button', { name: 'Envoyer ma réponse' })
    await expect(send).toBeDisabled()
    await portal.getByRole('checkbox', { name: /J'accepte l'avenant n° 1 .* d'un montant de 1\s250,00\s€ HT/ }).check()
    await send.click()
    await expect(portal.getByText(/Accepté par vous le/)).toBeVisible()

    // L'agence voit la reponse et reporte l'avenant sur le projet, une fois.
    await page.goto(amendmentUrl)
    await expect(page.getByRole('heading', { name: /Accepté par/ })).toBeVisible()
    await expect(page.getByText(/Heures vendues : .* → 12,5\sh/)).toBeVisible()
    await page.getByRole('button', { name: 'Reporter sur le projet' }).click()
    await expect(page.getByText('Avenant reporté sur le projet')).toBeVisible()
    await expect(page.getByText(/Reporté le/)).toBeVisible()
    await expect(page.getByRole('button', { name: 'Reporter sur le projet' })).toHaveCount(0)

    // Le ticket garde la trace de son avenant.
    await page.goto(`/pm/tickets/${ticket.id}`)
    await expect(page.getByRole('link', { name: /Avenant n° 1/ })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Rédiger un avenant' })).toBeVisible()
  })
})
