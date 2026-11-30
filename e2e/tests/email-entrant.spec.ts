import { createClient, createProject, sendInboundEmail, uid } from '../support/factories'
import { expect, test } from '../support/fixtures'

/**
 * L'e-mail est d'abord depose en base, puis range par une tache de fond qui
 * tourne toutes les dix secondes. Les ecrans ne se mettent pas a jour seuls :
 * on recharge jusqu'a voir le resultat.
 */
const RANGEMENT = { timeout: 45_000, intervals: [2_000] }

test.describe('E-mail entrant', () => {
  test("l'e-mail d'un contact connu devient un ticket sur son projet", async ({ page, api }) => {
    const client = await createClient(api)
    const project = await createProject(api, client.id)
    const subject = `Site indisponible depuis ce matin ${uid()}`

    await sendInboundEmail({
      from: `${client.contact.firstname} ${client.contact.lastname} <${client.contact.email}>`,
      subject,
      body: 'Bonjour, la page d’accueil affiche une erreur depuis 9 h. Merci de regarder.',
    })

    await page.goto(`/pm/projets/${project.id}/tickets`)
    await expect(async () => {
      await page.reload()
      await expect(page.getByRole('link', { name: subject })).toBeVisible({ timeout: 1_000 })
    }).toPass(RANGEMENT)

    await page.getByRole('link', { name: subject }).click()
    await expect(page.getByRole('heading', { level: 1, name: new RegExp(subject) })).toBeVisible()
    await expect(page.getByText(/par e-mail/).first()).toBeVisible()
  })

  test("l'e-mail d'un expéditeur inconnu attend dans « À trier »", async ({ page }) => {
    const subject = `Demande de devis ${uid()}`

    await sendInboundEmail({
      from: `Inconnu <inconnu.${uid()}@example.test>`,
      subject,
      body: 'Bonjour, pourriez-vous me faire une proposition ?',
    })

    await page.goto('/pm/tickets/a-trier')
    await expect(async () => {
      await page.reload()
      await expect(page.getByText(subject)).toBeVisible({ timeout: 1_000 })
    }).toPass(RANGEMENT)
  })
})
