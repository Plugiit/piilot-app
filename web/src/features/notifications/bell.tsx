import { Notification03Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { TASK_STATUS } from '@/features/projects/format'
import { TICKET_STATUS } from '@/features/tickets/format'
import { Avatars } from '@/features/projects/ui'
import {
  notificationFeedQuery,
  useMarkAllNotificationsRead,
  useMarkNotificationRead,
} from '@/features/notifications/api'
import { cn } from '@/lib/utils'
import type { AppNotification, TaskStatus, TicketStatus } from '@/types/api'

const WHEN = new Intl.RelativeTimeFormat('fr-FR', { numeric: 'auto' })

function projectOf(payload: Record<string, unknown>): string {
  return typeof payload.project_name === 'string' ? payload.project_name : 'un projet'
}

/** L'alerte des rapports mensuels : ce qui attend un admin, en une phrase. */
function reportAttentionText(payload: Record<string, unknown>): string {
  const count = (key: string) => (typeof payload[key] === 'number' ? payload[key] : 0)
  const parts: string[] = []
  if (payload.smtp_missing === true) parts.push('l’envoi d’e-mails n’est pas configuré')
  if (count('missing') > 0) parts.push(`${count('missing')} sans rapport`)
  if (count('unsent') > 0) parts.push(`${count('unsent')} à envoyer`)
  if (count('overdue') > 0) parts.push(`${count('overdue')} en retard`)
  if (count('undelivered') > 0) parts.push(`${count('undelivered')} non remis`)
  return `Rapports mensuels à traiter : ${parts.join(', ')}`
}

/** Duree ecoulee, en mots. */
function since(iso: string): string {
  const seconds = Math.round((Date.parse(iso) - Date.now()) / 1000)
  const minutes = Math.round(seconds / 60)

  if (minutes > -1) return "à l'instant"
  if (minutes > -60) return WHEN.format(minutes, 'minute')

  const hours = Math.round(minutes / 60)
  if (hours > -24) return WHEN.format(hours, 'hour')

  return WHEN.format(Math.round(hours / 24), 'day')
}

function ticketStatusLabel(value: unknown): string {
  return typeof value === 'string' && value in TICKET_STATUS
    ? TICKET_STATUS[value as TicketStatus].label.toLowerCase()
    : '—'
}

function statusLabel(value: unknown): string {
  return typeof value === 'string' && value in TASK_STATUS
    ? TASK_STATUS[value as TaskStatus].label
    : '—'
}

/**
 * La phrase d'une notification.
 *
 * Ecrite ici et non par le serveur : celui-ci dit ce qui s'est passe et avec
 * quoi, l'ecran le raconte dans sa langue. Meme partage que le journal d'une
 * tache, et il permet de changer une tournure sans migration.
 */
function sentence(item: AppNotification): ReactNode {
  const who = item.actor === null ? 'Quelqu’un' : item.actor.firstname
  const title = typeof item.payload.title === 'string' ? item.payload.title : 'une tâche'
  const ticket = typeof item.payload.numero === 'number' ? `#${item.payload.numero}` : 'un ticket'

  switch (item.kind) {
    case 'task_assigned':
      return `${who} vous a assigné « ${title} »`
    case 'task_unassigned':
      return `${who} vous a retiré de « ${title} »`
    case 'task_created':
      return `${who} a créé « ${title} »`
    case 'task_status_changed':
      return `${who} a passé « ${title} » en ${statusLabel(item.payload.to)}`
    case 'task_due_changed':
      return `${who} a changé l’échéance de « ${title} »`
    case 'task_commented':
      return `${who} a commenté « ${title} »`
    case 'project_created':
      return `${who} a créé le projet « ${title} »`
    case 'ticket_created':
      return `${who} a ouvert le ticket ${ticket} « ${title} »`
    case 'ticket_assigned':
      return `${who} vous a confié le ticket ${ticket} « ${title} »`
    case 'ticket_replied':
      return item.payload.internal === true
        ? `${who} a ajouté une note interne au ticket ${ticket}`
        : `${who} a répondu au ticket ${ticket} « ${title} »`
    case 'ticket_status_changed':
      return `${who} a passé le ticket ${ticket} en ${ticketStatusLabel(item.payload.to)}`
    case 'deliverable_validated':
      return typeof item.payload.report_numero === 'number'
        ? `« ${title} » est validé par le PV de recette n° ${item.payload.report_numero}`
        : `${who} a validé « ${title} »`
    case 'deliverable_feedback':
      return `${who} a renvoyé des retours sur « ${title} »`
    case 'document_accepted':
      // 1.7.2 : depose par un admin, l'exemplaire signe n'est pas un geste du
      // client sur le portail ; la notification ne doit pas le faire croire.
      return item.payload.signed_copy === true
        ? `« ${title} » est accepté : ${who} a déposé l’exemplaire signé hors plateforme`
        : `${who} a accepté « ${title} »`
    case 'acceptance_decided':
      if (item.payload.signed_copy === true) {
        return `Le PV « ${title} » est ${
          item.payload.outcome === 'sans_reserves'
            ? 'accepté sans réserves'
            : item.payload.outcome === 'avec_reserves'
              ? 'accepté avec réserves'
              : 'refusé'
        } : ${who} a déposé l’exemplaire signé hors plateforme`
      }
      return `${who} a ${
        item.payload.outcome === 'sans_reserves'
          ? 'accepté sans réserves'
          : item.payload.outcome === 'avec_reserves'
            ? 'accepté avec réserves'
            : 'refusé'
      } le PV « ${title} »`
    case 'amendment_decided':
      return item.payload.signed_copy === true
        ? `L’avenant « ${title} » est accepté : ${who} a déposé l’exemplaire signé hors plateforme`
        : `${who} a ${item.payload.decision === 'accepte' ? 'accepté' : 'refusé'} l’avenant « ${title} »`
    case 'acceptance_tacit':
      return `Le PV « ${title} » est réputé accepté, faute de réponse après relances`
    case 'acceptance_closed':
      return `Toutes les réserves du PV « ${title} » sont levées : il est clos`
    case 'update_available':
      return `Piilot ${typeof item.payload.version === 'string' ? item.payload.version : ''} est disponible : installez-la depuis la carte au bas du menu`
    case 'inbound_email_held':
      return `E-mail à trier de ${typeof item.payload.from === 'string' ? item.payload.from : 'un expéditeur inconnu'} : « ${typeof item.payload.subject === 'string' && item.payload.subject !== '' ? item.payload.subject : 'sans objet'} »`
    case 'report_attention':
      return reportAttentionText(item.payload)
    case 'site_update_failed':
      return `La mise à jour de ${projectOf(item.payload)} (${item.payload.environment === 'prod' ? 'production' : 'préproduction'}) a échoué${typeof item.payload.message === 'string' && item.payload.message !== '' ? ` : ${item.payload.message}` : ''}`
    case 'site_backup_stale':
      return item.payload.failed === true
        ? `La dernière sauvegarde de ${projectOf(item.payload)} a échoué`
        : `Aucune sauvegarde récente pour ${projectOf(item.payload)}`
    case 'domain_expiring':
      return typeof item.payload.days_left === 'number' && item.payload.days_left <= 0
        ? `Le domaine ${typeof item.payload.domain === 'string' ? item.payload.domain : ''} de ${projectOf(item.payload)} a expiré`
        : `Le domaine ${typeof item.payload.domain === 'string' ? item.payload.domain : ''} de ${projectOf(item.payload)} expire dans ${typeof item.payload.days_left === 'number' ? item.payload.days_left : 'quelques'} jours`
    case 'domain_check_failed':
      return `L’échéance du domaine ${typeof item.payload.domain === 'string' ? item.payload.domain : ''} de ${projectOf(item.payload)} ne se relève plus`
    case 'site_incident_opened': {
      const site = typeof item.payload.site_name === 'string' ? item.payload.site_name : 'un site'
      const reason = typeof item.payload.message === 'string' && item.payload.message !== '' ? ` : ${item.payload.message}` : ''
      return item.payload.ended_at === null || item.payload.ended_at === undefined
        ? `Le site ${site} de ${projectOf(item.payload)} est hors ligne${reason}`
        : `Le site ${site} de ${projectOf(item.payload)} a été hors ligne${reason}`
    }
    case 'backup_stale':
      return item.payload.last_success_at === null
        ? 'Aucune sauvegarde n’a encore réussi sur cette instance'
        : `Aucune sauvegarde réussie depuis ${typeof item.payload.last_success_at === 'string' ? since(item.payload.last_success_at) : 'longtemps'}`
  }
}

/**
 * Cloche des notifications.
 *
 * Le compteur porte sur les non-lues, pas sur le total : ce qu'on veut savoir
 * d'un coup d'oeil, c'est ce qui reste a regarder.
 */
export function NotificationBell() {
  const { data: feed } = useQuery(notificationFeedQuery)
  const markAll = useMarkAllNotificationsRead()
  const markOne = useMarkNotificationRead()

  const items = feed?.items ?? []
  const unread = feed?.unread ?? 0

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={unread === 0 ? 'Notifications' : `Notifications, ${unread} non lues`}
        className="border-surface-sunken relative flex cursor-pointer items-center justify-center rounded-[12px] border bg-white p-2.5 outline-none transition-colors hover:bg-[#f8f8f8]"
      >
        <HugeiconsIcon
          icon={Notification03Icon}
          size={20}
          strokeWidth={1.6}
          className="text-[#111]"
        />

        {/* Le point de la maquette, pose sur l'angle du glyphe et cercle de
            blanc pour se detacher du trait de la cloche. Il ne s'allume que
            s'il y a quelque chose a lire : le compte exact se lit dans le
            panneau, la cloche dit seulement qu'il faut l'ouvrir. */}
        {unread > 0 && (
          <span
            aria-hidden
            className="absolute top-[9px] right-[10px] size-1.5 rounded-full bg-brand ring-2 ring-white"
          />
        )}
      </DropdownMenuTrigger>

      <DropdownMenuContent align="end" side="bottom" className="w-[360px] p-0">
        <header className="flex items-center justify-between gap-2 border-b border-[#e8e8e9] px-3 py-2.5">
          <span className="text-[14px] font-medium text-[#1b1b1b]">Notifications</span>

          {unread > 0 && (
            <button
              type="button"
              onClick={() => markAll.mutate()}
              className="cursor-pointer text-[12px] text-brand transition-opacity hover:opacity-80"
            >
              Tout marquer comme lu
            </button>
          )}
        </header>

        <div className="flex max-h-[420px] flex-col overflow-y-auto">
          {items.length === 0 && (
            <p className="px-3 py-8 text-center text-[13px] text-[#73757c]">
              Rien pour l’instant.
            </p>
          )}

          {items.map((item) => (
            <NotificationRow
              key={item.id}
              item={item}
              onOpen={() => {
                if (item.read_at === null) markOne.mutate(item.id)
              }}
            />
          ))}
        </div>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function NotificationRow({ item, onOpen }: { item: AppNotification; onOpen: () => void }) {
  const unread = item.read_at === null

  const body = (
    <>
      {item.actor === null ? (
        <span aria-hidden className="size-7 shrink-0 rounded-full bg-[#e8e8e9]" />
      ) : (
        <Avatars people={[item.actor]} max={1} size={28} />
      )}

      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="text-[13px] leading-[1.45] break-words text-[#1b1b1b]">
          {sentence(item)}
        </span>
        <span className="text-[11px] text-[#a2a3a7]">{since(item.created_at)}</span>
      </span>

      {unread && <span aria-hidden className="mt-1.5 size-2 shrink-0 rounded-full bg-brand" />}
    </>
  )

  const className = cn(
    'flex w-full items-start gap-2.5 border-b border-[#f3f4f4] px-3 py-2.5 text-left transition-colors last:border-b-0',
    unread ? 'bg-[#fff8f4] hover:bg-[#fff2ea]' : 'hover:bg-[#f8f8f8]',
  )

  // Le ticket mene a sa fiche, le livrable a la liste de son projet, la tache
  // au tiroir de son projet.
  // Un avenant tranche mene a son ecran, avant le ticket d'ou il part.
  if (item.kind === 'amendment_decided' && item.project_id !== null) {
    const amendmentId = typeof item.payload.amendment_id === 'string' ? item.payload.amendment_id : undefined
    if (amendmentId !== undefined) {
      return (
        <Link
          to="/pm/projets/$id/avenants/$amendmentId"
          params={{ id: item.project_id, amendmentId }}
          onClick={onOpen}
          className={className}
        >
          {body}
        </Link>
      )
    }
  }

  if (item.ticket_id !== null) {
    return (
      <Link to="/pm/tickets/$id" params={{ id: item.ticket_id }} onClick={onOpen} className={className}>
        {body}
      </Link>
    )
  }

  // Un e-mail a trier mene a la liste a trier.
  if (item.kind === 'inbound_email_held') {
    return (
      <Link to="/pm/tickets/a-trier" search={{ page: 1 }} onClick={onOpen} className={className}>
        {body}
      </Link>
    )
  }

  // L'alerte des rapports mene au mois qu'elle concerne.
  if (item.kind === 'report_attention') {
    const month = typeof item.payload.month === 'string' ? item.payload.month : undefined
    return (
      <Link to="/pm/rapports" search={month !== undefined ? { mois: month } : {}} onClick={onOpen} className={className}>
        {body}
      </Link>
    )
  }

  // L'alerte des sauvegardes mene a leur ecran.
  if (item.kind === 'backup_stale') {
    return (
      <Link to="/parametres/sauvegardes" onClick={onOpen} className={className}>
        {body}
      </Link>
    )
  }

  // Une notification qui ne designe plus rien reste lisible : son projet a pu
  // etre supprime entre-temps, et un lien mort vaut moins qu'un texte simple.
  if (item.project_id === null) {
    return (
      <button type="button" onClick={onOpen} className={cn(className, 'cursor-pointer')}>
        {body}
      </button>
    )
  }

  // Un incident mene a l'onglet Disponibilite du projet, ou ses sites et leurs
  // pannes se lisent.
  if (item.kind === 'site_incident_opened') {
    return (
      <Link to="/pm/projets/$id/parametres/disponibilite" params={{ id: item.project_id }} onClick={onOpen} className={className}>
        {body}
      </Link>
    )
  }

  // Un PV mene a son ecran, dans le projet.
  if (item.kind === 'acceptance_decided' || item.kind === 'acceptance_tacit' || item.kind === 'acceptance_closed') {
    const reportId = typeof item.payload.report_id === 'string' ? item.payload.report_id : undefined
    if (reportId !== undefined) {
      return (
        <Link
          to="/pm/projets/$id/recettes/$reportId"
          params={{ id: item.project_id, reportId }}
          onClick={onOpen}
          className={className}
        >
          {body}
        </Link>
      )
    }
  }

  // Un document accepte mene a son panneau, dans l'onglet Documents du projet.
  if (item.kind === 'document_accepted') {
    const documentId = typeof item.payload.document_id === 'string' ? item.payload.document_id : undefined
    return (
      <Link
        to="/pm/projets/$id/documents"
        params={{ id: item.project_id }}
        search={{ page: 1, document: documentId }}
        onClick={onOpen}
        className={className}
      >
        {body}
      </Link>
    )
  }

  // Mises a jour, sauvegardes et domaines : la carte du projet qui les regle.
  if (item.kind === 'site_update_failed' || item.kind === 'site_backup_stale' || item.kind === 'domain_expiring' || item.kind === 'domain_check_failed') {
    return (
      <Link to="/pm/projets/$id/parametres/maintenance" params={{ id: item.project_id }} onClick={onOpen} className={className}>
        {body}
      </Link>
    )
  }

  if (item.deliverable_id !== null) {
    return (
      <Link
        to="/pm/livrables"
        search={{ page: 1, projet: item.project_id }}
        onClick={onOpen}
        className={className}
      >
        {body}
      </Link>
    )
  }

  return (
    <Link
      to="/pm/projets/$id/taches"
      params={{ id: item.project_id }}
      search={{ vue: 'kanban', tache: item.task_id ?? undefined }}
      onClick={onOpen}
      className={className}
    >
      {body}
    </Link>
  )
}
