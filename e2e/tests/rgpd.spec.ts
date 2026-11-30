import { createClient, createClientAccount } from '../support/factories'
import { expect, test } from '../support/fixtures'
import { login } from '../support/session'

test.describe('RGPD', () => {
  test("l'admin exporte les données d'un client et télécharge l'archive", async ({ page, api }) => {
    // L'archive est construite par une tache de fond qui passe chaque minute.
    test.setTimeout(150_000)
    const client = await createClient(api)

    await page.goto(`/crm/clients/${client.id}`)
    await page.getByRole('button', { name: 'Exporter les données' }).click()
    await expect(page.getByText('Export demandé.', { exact: false })).toBeVisible()

    await page.goto('/parametres/rgpd?tab=exports')
    const row = page.getByRole('row').filter({ hasText: client.name })
    // La liste se rafraichit seule tant qu'un export est en cours.
    await expect(row.getByText('Prêt')).toBeVisible({ timeout: 120_000 })

    const download = page.waitForEvent('download')
    await row.getByRole('link', { name: 'Télécharger' }).click()
    expect((await download).suggestedFilename()).toMatch(/^piilot-rgpd-client-[0-9a-f]{8}\.zip$/)
  })

  test("l'admin planifie l'effacement d'un client, puis l'annule", async ({ page, api }) => {
    const client = await createClient(api)
    const account = await createClientAccount(api, client.id)

    await page.goto(`/crm/clients/${client.id}`)
    await page.getByRole('button', { name: 'Supprimer définitivement' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByText(`Supprimer définitivement ${client.name} ?`)).toBeVisible()
    await dialog.getByLabel(`Pour confirmer, retapez ${client.name}`).fill(client.name)
    await dialog.getByRole('button', { name: 'Planifier la suppression' }).click()

    await expect(page.getByText(/^Suppression planifiée le /)).toBeVisible()
    const banner = page.getByRole('status').filter({ hasText: 'Suppression prévue le' })
    await expect(banner).toBeVisible()

    // Le compte du portail est coupe des la demande, sans attendre l'effacement.
    await expect(login(account.email, account.password)).rejects.toThrow(/HTTP 403/)

    await banner.getByRole('button', { name: 'Annuler' }).click()
    await expect(page.getByText('Suppression annulée')).toBeVisible()
    await expect(banner).toBeHidden()

    // L'annulation lui rend l'acces.
    await expect(login(account.email, account.password)).resolves.toBeDefined()
  })
})
