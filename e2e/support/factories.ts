import { randomUUID } from 'node:crypto'

import { ok, type Api } from './api'
import { BASE_URL, INBOUND_ADDRESS, INBOUND_WEBHOOK_SECRET } from './env'
import { acceptInvitation, type SessionState } from './session'

/**
 * Fabriques des donnees de test. Toutes passent par l'API, comme un
 * utilisateur : une donnee n'existe que si l'application l'a acceptee, et
 * aucune requete SQL ne double le schema.
 *
 * Noms et adresses sont fictifs, en example.test (RFC 2606), avec un suffixe
 * unique : les parcours tournent en parallele, et une pile laissee debout
 * garde les donnees des executions precedentes.
 */

export function uid(): string {
  return randomUUID().slice(0, 8)
}

export type Person = { firstname: string; lastname: string; email: string }

export type ClientFixture = { id: string; name: string; contact: Person }

/**
 * Client particulier, dont la personne devient le contact principal.
 * Particulier plutot que professionnel : pas de SIRET a inventer.
 */
export async function createClient(api: Api): Promise<ClientFixture> {
  const id = uid()
  const contact: Person = {
    firstname: 'Camille',
    lastname: `Essai-${id}`,
    email: `camille.${id}@example.test`,
  }
  const client = await ok(
    api.POST('/api/v1/admin/crm/clients', { body: { kind: 'particulier', person: contact } }),
    'création du client',
  )
  return { id: client.id, name: client.name, contact }
}

export type ProjectFixture = { id: string; name: string }

/**
 * Projet en production : un projet en cours, celui que voient le portail et
 * l'e-mail entrant. Il y entre sans devis ni cahier des charges acceptes, par
 * une derogation motivee, comme un projet historique.
 */
export async function createProject(api: Api, clientId: string): Promise<ProjectFixture> {
  const project = await ok(
    api.POST('/api/v1/admin/projects', {
      body: {
        name: `Projet ${uid()}`,
        client_id: clientId,
        status: 'production',
        stage_override_reason: 'Fixture e2e : projet en cours, pièces hors Piilot',
      },
    }),
    'création du projet',
  )
  return { id: project.id, name: project.name }
}

export type AccountFixture = Person & { password: string; state: SessionState }

/**
 * Compte du portail rattache a un client, invite puis active comme le ferait
 * le client lui-meme. Il en ressort connecte.
 */
export async function createClientAccount(api: Api, clientId: string): Promise<AccountFixture> {
  const id = uid()
  const person: Person = {
    firstname: 'Dominique',
    lastname: `Portail-${id}`,
    email: `dominique.${id}@example.test`,
  }
  const password = `portail-${id}-e2e`

  const invitation = await ok(
    api.POST('/api/v1/admin/accounts/invitations', {
      body: { ...person, role: 'client', client_id: clientId },
    }),
    "invitation sur le portail",
  )
  // Le lien est {PUBLIC_BASE_URL}/invitation/{jeton}.
  const token = new URL(invitation.link).pathname.split('/').pop() ?? ''
  const state = await acceptInvitation(token, { firstname: person.firstname, lastname: person.lastname, password })

  return { ...person, password, state }
}

export type PortalFixture = { client: ClientFixture; project: ProjectFixture; account: AccountFixture }

/** Le point de depart des parcours du portail : un client, son projet en cours et son compte. */
export async function createPortalClient(api: Api): Promise<PortalFixture> {
  const client = await createClient(api)
  const project = await createProject(api, client.id)
  const account = await createClientAccount(api, client.id)
  return { client, project, account }
}

/** Livrable soumis au client, en v1. */
export async function createDeliverable(api: Api, projectId: string): Promise<{ id: string; title: string }> {
  const deliverable = await ok(
    api.POST('/api/v1/admin/projects/{id}/deliverables', {
      params: { path: { id: projectId } },
      body: { title: `Maquette ${uid()}`, url: 'https://preprod.example.test/accueil' },
    }),
    'dépôt du livrable',
  )
  return { id: deliverable.id, title: deliverable.title }
}

/** Ticket ouvert par l'agence sur un projet ; une evolution peut porter un avenant. */
export async function createTicket(
  api: Api,
  projectId: string,
  tracker: 'anomalie' | 'evolution' | 'assistance',
): Promise<{ id: string; subject: string }> {
  const ticket = await ok(
    api.POST('/api/v1/admin/tickets', {
      body: {
        project_id: projectId,
        subject: `Page Carrieres ${uid()}`,
        description: 'Une page qui liste les offres, avec un formulaire de candidature.',
        tracker,
        priority: 'normal',
      },
    }),
    'création du ticket',
  )
  return { id: ticket.id, subject: ticket.subject }
}

/**
 * Depose un e-mail brut sur le webhook d'entree, comme le ferait un
 * fournisseur. L'e-mail est range par une tache de fond, pas pendant l'appel.
 *
 * Le sujet reste en ASCII : un en-tete accentue s'encode (RFC 2047), et ce
 * n'est pas ce que le parcours teste.
 */
export async function sendInboundEmail(mail: { from: string; subject: string; body: string }): Promise<void> {
  const raw = [
    `From: ${mail.from}`,
    `To: ${INBOUND_ADDRESS}`,
    `Subject: ${mail.subject}`,
    // Unique : le meme Message-Id n'est range qu'une fois.
    `Message-ID: <${randomUUID()}@e2e.example.test>`,
    `Date: ${new Date().toUTCString()}`,
    'MIME-Version: 1.0',
    'Content-Type: text/plain; charset=utf-8',
    'Content-Transfer-Encoding: 8bit',
    '',
    mail.body,
    '',
  ].join('\r\n')

  const url = `${BASE_URL}/api/v1/hooks/mail/raw?token=${encodeURIComponent(INBOUND_WEBHOOK_SECRET)}`
  const res = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'message/rfc822' }, body: raw })
  if (!res.ok) {
    throw new Error(`dépôt de l'e-mail entrant : HTTP ${res.status} ${await res.text()}`)
  }
}
