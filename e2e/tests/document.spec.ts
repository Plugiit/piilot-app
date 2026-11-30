import { createPortalClient, uid } from '../support/factories'
import { expect, test } from '../support/fixtures'

/** Un PDF minimal : le serveur lit le type dans le contenu, pas dans le nom. */
function pdf(text: string): { name: string; mimeType: string; buffer: Buffer } {
  return { name: 'devis.pdf', mimeType: 'application/pdf', buffer: Buffer.from(`%PDF-1.4\n% ${text}\n%%EOF\n`) }
}

test.describe('Documents', () => {
  test("le client accepte le devis publié par l'agence", async ({ page, pageAs, api }) => {
    const { project, account } = await createPortalClient(api)
    const title = `Devis ${uid()}`

    // L'agence depose le devis en brouillon depuis l'onglet Documents.
    await page.goto(`/pm/projets/${project.id}/documents`)
    await page.getByRole('button', { name: 'Déposer un document' }).click()
    const dialog = page.getByRole('dialog', { name: 'Déposer un document' })
    await dialog.getByLabel('Titre').fill(title)
    await dialog.getByLabel('Fichier PDF').setInputFiles(pdf(title))
    await dialog.getByRole('button', { name: 'Déposer en brouillon' }).click()
    await expect(page.getByText(`« ${title} » déposé en brouillon`)).toBeVisible()

    // Puis le publie depuis son panneau : la publication se confirme.
    await page.getByRole('button', { name: new RegExp(title) }).click()
    await page.getByRole('button', { name: 'Publier le brouillon' }).click()
    await page.getByRole('button', { name: 'Confirmer la publication' }).click()
    await expect(page.getByText('Version publiée : le client est prévenu')).toBeVisible()

    // Le client le trouve sur son projet et l'accepte, case cochee.
    const portal = await pageAs(account.state)
    await portal.goto(`/client/projets/${project.id}#documents`)
    await portal.getByRole('link', { name: new RegExp(title) }).click()
    await expect(portal.getByRole('heading', { level: 1, name: title })).toBeVisible()
    const accept = portal.getByRole('button', { name: 'Accepter le document' })
    await expect(accept).toBeDisabled()
    await portal.getByRole('checkbox', { name: /J'accepte le document/ }).check()
    await accept.click()
    await expect(portal.getByText('Vous avez accepté cette version.', { exact: false })).toBeVisible()

    // L'agence voit qui l'a accepte.
    await page.goto(`/pm/projets/${project.id}/documents`)
    const row = page.getByRole('row', { name: new RegExp(title) })
    await expect(row.getByText('Accepté', { exact: true })).toBeVisible()
    await expect(row.getByText(`Accepté par ${account.firstname} ${account.lastname}`, { exact: false })).toBeVisible()
  })
})
