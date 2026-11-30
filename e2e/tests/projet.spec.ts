import { createClient, createProject, uid } from '../support/factories'
import { expect, test } from '../support/fixtures'

test.describe('Projet', () => {
  test("l'équipe crée un projet, et son client dans la foulée", async ({ page, api }) => {
    const id = uid()
    const projectName = `Refonte ${id}`
    const clientName = `Client ${id}`
    // Un autre projet, que la recherche doit ecarter : sur une pile neuve, la
    // premiere page tient tous les projets, recherche ou non.
    const other = await createProject(api, (await createClient(api)).id)

    await page.goto('/pm/projets')
    await page.getByRole('button', { name: 'Nouveau projet' }).first().click()

    const dialog = page.getByRole('dialog', { name: 'Nouveau projet' })
    await dialog.getByLabel('Nom du projet').fill(projectName)
    await dialog.getByRole('combobox', { name: 'Client' }).click()
    await page.getByPlaceholder('Rechercher un client').fill(clientName)
    await page.getByRole('option', { name: `Créer le client « ${clientName} »` }).click()
    await dialog.getByRole('button', { name: 'Créer le projet' }).click()

    await expect(page.getByText(`« ${projectName} » créé`)).toBeVisible()
    await expect(page).toHaveURL(/\/pm\/projets\/[0-9a-f-]{36}\/taches/)
    await expect(page.getByRole('heading', { level: 1, name: projectName })).toBeVisible()

    // Il figure dans la liste, et la recherche le retrouve, lui seul.
    await page.goto('/pm/projets')
    await expect(page.getByRole('link', { name: other.name })).toBeVisible()
    await page.getByLabel('Rechercher un projet').fill(id)
    await expect(page.getByRole('link', { name: projectName })).toBeVisible()
    await expect(page.getByRole('link', { name: other.name })).toBeHidden()
  })

  test("le passage en livré attend le PV de recette, sauf dérogation motivée", async ({ page, api }) => {
    const client = await createClient(api)
    const project = await createProject(api, client.id)
    const reason = `Projet livré avant Piilot, PV papier signé ${uid()}`

    await page.goto(`/pm/projets/${project.id}`)
    await expect(page.getByRole('heading', { level: 1, name: project.name })).toBeVisible()

    await page.getByRole('button', { name: 'Actions du projet' }).click()
    await page.getByRole('menuitem', { name: 'Changer le statut' }).click()
    await page.getByRole('menuitem', { name: 'Livré' }).click()

    // Le passage est refusé : la liste dit ce qui manque.
    const dialog = page.getByRole('dialog', { name: 'Il manque des pièces pour « Livré »' })
    await expect(dialog.getByText('Le dernier procès-verbal de recette, clos')).toBeVisible()
    await expect(dialog.getByText('Le devis, accepté par le client')).toBeVisible()

    // L'administrateur passe outre, avec un motif.
    const override = dialog.getByRole('button', { name: 'Passer outre' })
    await expect(override).toBeDisabled()
    await dialog.getByLabel('Passer outre, avec un motif').fill(reason)
    await override.click()
    await expect(page.getByText('Statut : Livré')).toBeVisible()

    // La dérogation reste sur la fiche du projet.
    await page.goto(`/pm/projets/${project.id}/documents`)
    await expect(page.getByText(`« ${reason} »`)).toBeVisible()
  })
})
