import { createDeliverable, createPortalClient, uid } from '../support/factories'
import { expect, test } from '../support/fixtures'

/** Un PDF minimal : le serveur lit le type dans le contenu, pas dans le nom. */
function pdf(name: string, text: string): { name: string; mimeType: string; buffer: Buffer } {
  return { name, mimeType: 'application/pdf', buffer: Buffer.from(`%PDF-1.4\n% ${text}\n%%EOF\n`) }
}

test.describe('Exemplaire signé hors plateforme', () => {
  test("l'agence dépose un devis déjà signé, le client le voit à côté de l'original", async ({ page, pageAs, api }) => {
    const { project, account } = await createPortalClient(api)
    const title = `Devis signé ${uid()}`

    // Le client a renvoye le devis signe par e-mail : l'admin depose
    // l'original et l'exemplaire d'un coup.
    await page.goto(`/pm/projets/${project.id}/documents`)
    await page.getByRole('button', { name: 'Déposer un document' }).click()
    const dialog = page.getByRole('dialog', { name: 'Déposer un document' })
    await dialog.getByLabel('Titre').fill(title)
    await dialog.getByLabel('Fichier PDF').setInputFiles(pdf('devis.pdf', title))
    await dialog.getByRole('checkbox', { name: /Le client l’a déjà signé/ }).check()
    await dialog.getByLabel('Exemplaire signé (PDF)').setInputFiles(pdf('devis-signe.pdf', `${title} signé`))
    await dialog.getByRole('button', { name: 'Publier comme accepté' }).click()
    await expect(page.getByText(`« ${title} » publié et accepté, avec son exemplaire signé`)).toBeVisible()

    // Accepte sans accuse du portail : la ligne dit d'ou vient la decision.
    const row = page.getByRole('row', { name: new RegExp(title) })
    await expect(row.getByText('Accepté', { exact: true })).toBeVisible()
    await expect(row.getByText(/Signé le .*, exemplaire déposé/)).toBeVisible()

    // Le client voit l'original et l'exemplaire signe, sans rien a accepter.
    const portal = await pageAs(account.state)
    await portal.goto(`/client/projets/${project.id}#documents`)
    await portal.getByRole('link', { name: new RegExp(title) }).click()
    await expect(portal.getByRole('heading', { level: 1, name: title })).toBeVisible()
    await expect(portal.getByRole('link', { name: 'Télécharger le PDF' })).toBeVisible()
    const signed = portal.getByRole('region', { name: 'Exemplaire signé' })
    await expect(signed.getByText(/Signé le .*, reçu par e-mail/)).toBeVisible()
    await expect(signed.getByRole('link', { name: 'Télécharger l’exemplaire signé' })).toBeVisible()
    await expect(portal.getByText('L’agence a reçu cette version signée', { exact: false })).toBeVisible()
    await expect(portal.getByRole('button', { name: 'Accepter le document' })).toHaveCount(0)
  })

  test('un PV signé hors plateforme est émis et clos, et valide son livrable', async ({ page, pageAs, api }) => {
    const { project, account } = await createPortalClient(api)
    const deliverable = await createDeliverable(api, project.id)

    // L'agence redige le PV et l'emet avec l'exemplaire signe que le client
    // lui a renvoye : sans reserves, rien ne part par e-mail.
    await page.goto(`/pm/projets/${project.id}/documents`)
    await page.getByRole('button', { name: 'Rédiger un PV' }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Procès-verbal de recette' })).toBeVisible()
    await page.getByRole('button', { name: 'Émettre avec l’exemplaire signé' }).click()
    const dialog = page.getByRole('dialog', { name: 'Émettre le PV avec l’exemplaire signé' })
    await dialog.getByLabel('Exemplaire signé (PDF)').setInputFiles(pdf('pv-signe.pdf', 'PV signé'))
    await expect(dialog.getByRole('radio', { name: 'Accepté sans réserves' })).toBeChecked()
    await dialog.getByRole('button', { name: 'Émettre et déposer' }).click()
    await expect(page.getByText('PV émis avec son exemplaire signé')).toBeVisible()
    await expect(page.getByText('Clos', { exact: true })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Accepté sans réserves d’après l’exemplaire signé hors plateforme' })).toBeVisible()

    // La cloture valide le livrable, comme une reponse sur le portail.
    await page.goto(`/pm/projets/${project.id}/livrables`)
    await expect(page.getByText('PV n° 1', { exact: true })).toBeVisible()

    // Le client voit l'issue et l'exemplaire, sans formulaire de reponse.
    const portal = await pageAs(account.state)
    await portal.goto(`/client/projets/${project.id}#documents`)
    await portal.getByRole('link', { name: /Procès-verbal de recette n° 1/ }).click()
    await expect(portal.getByText('Accepté sans réserves, d’après l’exemplaire signé que vous avez renvoyé.')).toBeVisible()
    await expect(portal.getByRole('region', { name: 'Exemplaire signé' })).toBeVisible()
    await expect(portal.getByRole('button', { name: 'Envoyer ma réponse' })).toHaveCount(0)
    await portal.goto(`/client/livrables/${deliverable.id}`)
    await expect(portal.getByText(/Validée le .*avec le procès-verbal de recette n° 1/)).toBeVisible()
  })
})
