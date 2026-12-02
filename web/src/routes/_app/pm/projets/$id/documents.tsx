import { Download04Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { z } from 'zod'

import { Button, buttonVariants } from '@/components/ui/button'
import { AcceptanceReportList } from '@/features/acceptance/report-list'
import { AMENDMENT_STATUS, amendmentLabel, formatAmount } from '@/features/amendments/format'
import { evidenceUrl, projectDocumentsQuery } from '@/features/documents/api'
import { DocumentPanel } from '@/features/documents/document-panel'
import { DOCUMENT_KIND, DOCUMENT_STATUS, EXPECTS_LABEL } from '@/features/documents/format'
import { StageSummary } from '@/features/projects/stage'
import { StatusPill } from '@/features/projects/ui'
import { signedDay } from '@/features/signed-copies/format'
import { formatDateTime } from '@/features/tickets/format'
import { HttpError } from '@/lib/api'
import { can, sessionQuery } from '@/lib/auth'
import type { AmendmentSummary, ProjectDocumentItem } from '@/types/api'

/**
 * Les documents du projet : devis, cahier des charges, DPA… Ce qui a ete
 * depose, publie, et ce que le client en a dit.
 *
 * Le panneau d'un document s'ouvre par `?document=` : il se partage par son
 * lien, et le bouton Retour le referme.
 */
const searchSchema = z.object({
  page: z.number().int().min(1).catch(1),
  document: z.string().uuid().optional().catch(undefined),
})

const PAGE_SIZE = 25

export const Route = createFileRoute('/_app/pm/projets/$id/documents')({
  validateSearch: searchSchema,
  loaderDeps: ({ search }) => ({ page: search.page }),
  loader: ({ context, params, deps }) =>
    context.queryClient.query({ ...projectDocumentsQuery(params.id, deps.page), staleTime: 'static' }),
  component: ProjectDocumentsPage,
})

function ProjectDocumentsPage() {
  const { id } = Route.useParams()
  const { page, document } = Route.useSearch()
  const navigate = Route.useNavigate()
  const { data: session } = useQuery(sessionQuery)
  const { data, isError, error } = useQuery(projectDocumentsQuery(id, page))

  if (isError) {
    return (
      <p role="alert" className="text-destructive m-4 rounded-[12px] border p-4 text-[13px]">
        {error instanceof HttpError ? error.message : 'Chargement impossible'}
      </p>
    )
  }

  const items = data?.items ?? []
  const total = data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))
  const open = (documentId: string | undefined) =>
    void navigate({ search: (prev) => ({ ...prev, document: documentId }) })

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 pt-4">
        <p className="text-muted-foreground text-[13px]">
          {data?.is_internal === true
            ? 'Projet interne : aucun client à prévenir.'
            : data !== undefined && data.client_actions_pending > 0
              ? `${data.client_actions_pending} réponse${data.client_actions_pending > 1 ? 's attendues' : ' attendue'} du client.`
              : 'Rien n’attend le client.'}
        </p>
        {can(session, 'documents.manage') && total > 0 && (
          <a href={evidenceUrl(id)} className={buttonVariants({ variant: 'outline', size: 'sm' })}>
            <HugeiconsIcon icon={Download04Icon} size={16} strokeWidth={1.8} />
            Dossier de preuve
          </a>
        )}
      </div>

      {items.length === 0 ? (
        <p className="text-muted-foreground m-4 rounded-[12px] border border-dashed p-6 text-[14px]">
          Aucun document sur ce projet. Déposez le devis ou le cahier des charges depuis « Déposer un document ».
        </p>
      ) : (
        <div className="overflow-x-auto p-4">
          <table className="w-full min-w-[640px] border-separate border-spacing-0 text-left text-[14px]">
            <thead>
              <tr className="text-muted-foreground text-[12px]">
                <th scope="col" className="border-b px-3 py-2 font-medium">Document</th>
                <th scope="col" className="border-b px-3 py-2 font-medium">Statut</th>
                <th scope="col" className="border-b px-3 py-2 font-medium">Version</th>
                <th scope="col" className="border-b px-3 py-2 font-medium">Client</th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => (
                <DocumentRow key={item.id} item={item} onOpen={() => open(item.id)} />
              ))}
            </tbody>
          </table>
        </div>
      )}

      {totalPages > 1 && (
        <div className="flex flex-wrap items-center justify-between gap-2 px-4 pb-4">
          <p className="text-muted-foreground text-[12px]">
            {total} documents · page {page} sur {totalPages}
          </p>
          <div className="flex gap-2">
            <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => void navigate({ search: (prev) => ({ ...prev, page: page - 1 }) })}>
              Précédent
            </Button>
            <Button variant="outline" size="sm" disabled={page >= totalPages} onClick={() => void navigate({ search: (prev) => ({ ...prev, page: page + 1 }) })}>
              Suivant
            </Button>
          </div>
        </div>
      )}

      {data !== undefined && <StageSummary projectId={id} stage={data.stage} />}

      {data !== undefined && (
        <AcceptanceReportList
          projectId={id}
          reports={data.acceptance_reports}
          canWrite={can(session, 'documents.write')}
          internal={data.is_internal}
        />
      )}

      {data !== undefined && <AmendmentList projectId={id} amendments={data.amendments} />}

      <DocumentPanel
        documentId={document}
        onClose={() => open(undefined)}
        canWrite={can(session, 'documents.write')}
        canManage={can(session, 'documents.manage')}
      />
    </div>
  )
}

/**
 * Les avenants du projet. Ils naissent d'un ticket d'evolution, pas d'ici :
 * la liste renvoie a leur ecran et a leur ticket.
 */
function AmendmentList({ projectId, amendments }: { projectId: string; amendments: AmendmentSummary[] }) {
  return (
    <section aria-labelledby="amendments-title" className="flex flex-col gap-3 px-4 pb-4">
      <div className="flex flex-col gap-0.5">
        <h2 id="amendments-title" className="text-[15px] font-medium">
          Avenants
        </h2>
        <p className="text-muted-foreground text-[13px]">
          Une évolution hors périmètre se chiffre depuis son ticket ; le client l’accepte ou la refuse depuis son espace.
        </p>
      </div>

      {amendments.length === 0 ? (
        <p className="text-muted-foreground rounded-[12px] border border-dashed p-4 text-[14px]">Aucun avenant sur ce projet.</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-[12px] border">
          {amendments.map((a) => {
            const status = AMENDMENT_STATUS[a.status]
            return (
              <li key={a.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
                <Link
                  to="/pm/projets/$id/avenants/$amendmentId"
                  params={{ id: projectId, amendmentId: a.id }}
                  className="focus-visible:ring-ring flex min-w-0 flex-col rounded focus-visible:ring-2 focus-visible:outline-none"
                >
                  <span className="truncate text-[14px] font-medium hover:underline">
                    {amendmentLabel(a.numero)} · {a.title}
                  </span>
                  <span className="text-muted-foreground text-[12px]">
                    {a.ticket !== null && `Ticket #${a.ticket.numero} · `}
                    {a.issued_at === null ? `Brouillon créé le ${formatDateTime(a.created_at)}` : `Émis le ${formatDateTime(a.issued_at)}`}
                    {a.amount_cents !== null && ` · ${formatAmount(a.amount_cents)}`}
                    {a.applied_at !== null && ' · reporté sur le projet'}
                  </span>
                </Link>
                <StatusPill label={status.label} color={status.color} pill={status.pill} />
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

function DocumentRow({ item, onOpen }: { item: ProjectDocumentItem; onOpen: () => void }) {
  const status = DOCUMENT_STATUS[item.status]

  return (
    <tr className="hover:bg-muted/50">
      <td className="border-b px-3 py-2.5">
        <button
          type="button"
          onClick={onOpen}
          className="focus-visible:ring-ring flex min-w-0 flex-col items-start rounded text-left focus-visible:ring-2 focus-visible:outline-none"
        >
          <span className="truncate font-medium hover:underline">{item.title}</span>
          <span className="text-muted-foreground text-[12px]">
            {DOCUMENT_KIND[item.kind]} · {EXPECTS_LABEL[item.expects]}
          </span>
        </button>
      </td>
      <td className="border-b px-3 py-2.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <StatusPill label={status.label} color={status.color} pill={status.pill} />
          {item.has_draft && item.current !== null && (
            <span className="text-muted-foreground text-[12px]">· brouillon en attente</span>
          )}
        </div>
      </td>
      <td className="text-muted-foreground border-b px-3 py-2.5 text-[13px]">
        {item.current === null ? '—' : `v${item.current.numero} · ${formatDateTime(item.current.published_at)}`}
      </td>
      <td className="text-muted-foreground border-b px-3 py-2.5 text-[13px]">
        {item.current === null
          ? '—'
          : item.current.accepted_at !== null
            ? item.current.accepted_by === '' && item.current.signed_on !== null
              ? `Signé le ${signedDay(item.current.signed_on)}, exemplaire déposé`
              : `Accepté par ${item.current.accepted_by} le ${formatDateTime(item.current.accepted_at)}${
                  item.current.signed_on !== null ? ' · exemplaire signé' : ''
                }`
            : item.current.first_read_at !== null
              ? `Lu le ${formatDateTime(item.current.first_read_at)}`
              : 'Pas encore ouvert'}
      </td>
    </tr>
  )
}
