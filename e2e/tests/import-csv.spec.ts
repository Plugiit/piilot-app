import { uid } from '../support/factories'
import { breadcrumb, expect, test } from '../support/fixtures'

test.describe('Import CSV', () => {
  test("l'admin importe des clients depuis un fichier", async ({ page }) => {
    const id = uid()
    const names = [`Atelier Import ${id}`, `Studio Import ${id}`]
    const csv = ['Nom;Type;Ville', `${names[0]};professionnel;Lille`, `${names[1]};professionnel;Nantes`, ''].join('\n')

    await page.goto('/parametres/import')
    await expect(breadcrumb(page).getByText('Import et export')).toBeVisible()

    await page.getByLabel('Le fichier contient').click()
    await page.getByRole('option', { name: 'Clients' }).click()
    await page.getByLabel('Fichier CSV').setInputFiles({
      name: `clients-${id}.csv`,
      mimeType: 'text/csv',
      buffer: Buffer.from(csv, 'utf8'),
    })
    await page.getByRole('button', { name: 'Déposer et continuer' }).click()

    // Apercu, puis correspondance des colonnes, preremplie depuis les en-tetes.
    await expect(page).toHaveURL(/\/parametres\/import\/[0-9a-f-]{36}/)
    await page.getByRole('button', { name: 'Choisir les colonnes' }).click()
    await page.getByRole('button', { name: 'Continuer', exact: true }).click()

    // Simulation obligatoire avant l'import : rien n'est encore ecrit.
    await page.getByRole('button', { name: 'Lancer la simulation' }).click()
    await expect(page.getByRole('button', { name: 'Créées · 2' })).toBeVisible({ timeout: 30_000 })
    await page.getByRole('button', { name: 'Continuer vers l’import' }).click()

    await page.getByRole('button', { name: 'Lancer l’import' }).click()
    await expect(page.getByText('Rapport de l’import')).toBeVisible({ timeout: 30_000 })
    await expect(page.getByRole('button', { name: 'Créées · 2' })).toBeVisible()

    // Les clients sont dans le CRM.
    await page.goto('/crm/clients')
    await page.getByLabel('Rechercher un client ou un contact').fill(`Import ${id}`)
    for (const name of names) {
      await expect(page.getByText(name).first()).toBeVisible()
    }
  })
})
